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
}

type downloadHTTPTrace struct {
	Network   []downloadHTTPEvent `json:"network,omitempty"`
	Redirects []downloadHTTPEvent `json:"redirects,omitempty"`
	Players   []downloadHTTPEvent `json:"players,omitempty"`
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
			e.Event = allowed(e.Event, "request", "response", "redirect", "connect", "player")
			if e.Event == "" {
				continue
			}
			e.Host, e.Target = host(e.Host), host(e.Target)
			e.Class = allowed(e.Class, "anti_bot", "consent", "player_api", "webpage", "other")
			e.Client = allowed(e.Client, "web", "mweb", "tv", "tv_embedded", "web_embedded", "android", "android_vr", "ios", "web_safari", "other")
			e.Status = allowed(e.Status, "OK", "ERROR", "LOGIN_REQUIRED", "UNPLAYABLE", "LIVE_STREAM_OFFLINE", "other")
			e.Category = allowed(e.Category, "youtube_bot_check", "other")
			if e.Code < 100 || e.Code > 599 {
				e.Code = 0
			}
			switch e.Event {
			case "request":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Class: e.Class}
			case "response", "connect":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Code: e.Code}
			case "redirect":
				e = downloadHTTPEvent{Event: e.Event, Host: e.Host, Target: e.Target, Class: e.Class, Code: e.Code}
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
			trace = downloadHTTPTrace{filter(candidate.Network, 8), filter(candidate.Redirects, 4), filter(candidate.Players, 3)}
		}
	}
	return trace
}
