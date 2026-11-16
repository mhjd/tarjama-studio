package studio

import (
	"encoding/json"
	"strings"
)

type downloadHTTPEvent struct {
	Event    string `json:"event"`
	Host     string `json:"host,omitempty"`
	Target   string `json:"target,omitempty"`
	Class    string `json:"class,omitempty"`
	Code     int    `json:"code,omitempty"`
	Client   string `json:"client,omitempty"`
	Status   string `json:"status,omitempty"`
	Category string `json:"category,omitempty"`
	Stage    string `json:"stage,omitempty"`
	Source   string `json:"source,omitempty"`
}

type downloadHTTPTrace struct {
	Network         []downloadHTTPEvent    `json:"network,omitempty"`
	Redirects       []downloadHTTPEvent    `json:"redirects,omitempty"`
	Players         []downloadHTTPEvent    `json:"players,omitempty"`
	Refusals        []downloadHTTPEvent    `json:"refusals,omitempty"`
	Protocol        *downloadProtocolFacts `json:"protocol,omitempty"`
	AudioAttempts   []downloadAudioAttempt `json:"audio_attempts,omitempty"`
	AudioMediaBytes *int64                 `json:"audio_media_bytes,omitempty"`
	VideoAttempts   []downloadAudioAttempt `json:"video_attempts,omitempty"`
	VideoMediaBytes *int64                 `json:"video_media_bytes,omitempty"`
}

type downloadAudioAttempt struct {
	Attempt  int    `json:"attempt"`
	FormatID string `json:"format_id,omitempty"`
	Codec    string `json:"codec,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Status   string `json:"status,omitempty"`
}

// Pointers distinguish an observed false from an unavailable fact. No token,
// challenge, URL, signature, header, or variable identifier is accepted here.
type downloadProtocolFacts struct {
	BindingExpected   string `json:"binding_expected,omitempty"`
	BindingUsed       string `json:"binding_used,omitempty"`
	BindingMatches    *bool  `json:"binding_matches,omitempty"`
	TokenObtained     *bool  `json:"token_obtained,omitempty"`
	TokenApplied      *bool  `json:"token_applied,omitempty"`
	TokenExpiryFuture *bool  `json:"token_expiry_future,omitempty"`
	URLExpiryFuture   *bool  `json:"url_expiry_future,omitempty"`
	JSNSolved         *bool  `json:"js_n_solved,omitempty"`
	JSSigSolved       *bool  `json:"js_sig_solved,omitempty"`
}

// Revalidate the observer output: no arbitrary field from tool stdout/stderr
// can become a diagnostic, even if it imitates our trace prefix.
func safeDownloadHTTPTrace(raw string) downloadHTTPTrace {
	allowed := func(s string, values ...string) string {
		for _, value := range values {
			if s == value {
				return s
			}
		}
		return ""
	}
	host := func(s string) string {
		return allowed(s, "www.google.com", "google.com", "www.youtube.com", "youtube.com", "youtubei.googleapis.com", "googlevideo.com", "ytimg.com", "other_host")
	}
	filter := func(events []downloadHTTPEvent, limit int) []downloadHTTPEvent {
		if len(events) > limit {
			events = events[len(events)-limit:]
		}
		var safe []downloadHTTPEvent
		for _, e := range events {
			e.Event = allowed(e.Event, "request", "response", "redirect", "connect", "player", "transport_error")
			if e.Event == "" {
				continue
			}
			e.Host, e.Target = host(e.Host), host(e.Target)
			e.Class = allowed(e.Class, "anti_bot", "consent", "player_api", "webpage", "media", "player_js", "other")
			e.Client = allowed(e.Client, "web", "mweb", "tv", "tv_embedded", "web_embedded", "android", "android_vr", "ios", "web_safari", "tv_simply", "other")
			e.Status = allowed(e.Status, "OK", "ERROR", "LOGIN_REQUIRED", "UNPLAYABLE", "LIVE_STREAM_OFFLINE", "other")
			e.Category = allowed(e.Category, "youtube_bot_check", "proxy_error", "tls_error", "transport_error", "other")
			e.Stage = allowed(e.Stage, "wrapper_setup", "downloader", "extraction", "provider_availability", "provider_invocation", "download", "completed", "unknown")
			e.Source = allowed(e.Source, "yt_dlp", "http_client")
			if e.Code < 100 || e.Code > 599 {
				e.Code = 0
			}
			switch e.Event {
			case "request":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Class: e.Class, Stage: e.Stage, Source: e.Source}
			case "response", "connect", "transport_error":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Code: e.Code, Class: e.Class, Stage: e.Stage, Source: e.Source, Category: e.Category}
			case "redirect":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Target: e.Target, Class: e.Class, Code: e.Code, Stage: e.Stage, Source: e.Source}
			case "player":
				e = downloadHTTPEvent{Event: e.Event, Client: e.Client, Status: e.Status, Category: e.Category}
			}
			safe = append(safe, e)
		}
		return safe
	}
	var trace downloadHTTPTrace
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, "TARJAMA_HTTP_TRACE=") {
			continue
		}
		var candidate downloadHTTPTrace
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "TARJAMA_HTTP_TRACE=")), &candidate) == nil {
			if p := candidate.Protocol; p != nil {
				p.BindingExpected = allowed(p.BindingExpected, "video_id", "visitor_data", "visitor_id", "datasync_id", "unknown")
				p.BindingUsed = allowed(p.BindingUsed, "video_id", "visitor_data", "visitor_id", "datasync_id", "unknown")
			}
			var attempts []downloadAudioAttempt
			for i, a := range candidate.AudioAttempts {
				if i >= 2 {
					break
				}
				if a.Attempt != i+1 {
					continue
				}
				validID := len(a.FormatID) >= 1 && len(a.FormatID) <= 6
				for _, digit := range a.FormatID {
					validID = validID && digit >= '0' && digit <= '9'
				}
				if !validID {
					a.FormatID = allowed(a.FormatID, "other")
				}
				a.Codec = allowed(a.Codec, "aac", "opus", "vorbis", "mp3", "flac", "other")
				a.Kind = allowed(a.Kind, "audio_only", "combined")
				a.Status = allowed(a.Status, "started", "success", "failed", "http_403", "byte_limit", "timeout")
				attempts = append(attempts, a)
			}
			if n := candidate.AudioMediaBytes; n != nil && (*n < 0 || *n > 1073741824) {
				candidate.AudioMediaBytes = nil
			}
			var videoAttempts []downloadAudioAttempt
			for i, a := range candidate.VideoAttempts {
				if i >= 2 {
					break
				}
				if a.Attempt != i+1 {
					continue
				}
				validID := len(a.FormatID) >= 1 && len(a.FormatID) <= 6
				for _, digit := range a.FormatID {
					validID = validID && digit >= '0' && digit <= '9'
				}
				if !validID {
					a.FormatID = allowed(a.FormatID, "other")
				}
				a.Codec = allowed(a.Codec, "av1", "h264", "vp9", "other")
				a.Kind = allowed(a.Kind, "video_only", "combined")
				a.Status = allowed(a.Status, "started", "success", "failed", "http_403", "byte_limit", "timeout")
				videoAttempts = append(videoAttempts, a)
			}
			if n := candidate.VideoMediaBytes; n != nil && (*n < 0 || *n > 1073741824) {
				candidate.VideoMediaBytes = nil
			}
			trace = downloadHTTPTrace{Network: filter(candidate.Network, 6), Redirects: filter(candidate.Redirects, 2), Players: filter(candidate.Players, 2), Refusals: filter(candidate.Refusals, 2), Protocol: candidate.Protocol, AudioAttempts: attempts, AudioMediaBytes: candidate.AudioMediaBytes, VideoAttempts: videoAttempts, VideoMediaBytes: candidate.VideoMediaBytes}
		}
	}
	return trace
}
