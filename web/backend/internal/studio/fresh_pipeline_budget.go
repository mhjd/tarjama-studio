package studio

// Qualification-only network guard. The production providers, prompts and
// parsers are unchanged; every actual HTTP round (including tool continuations)
// consumes a reservation BEFORE sending. No request/response text is logged.
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
)

const freshTextCalls = 48
const freshGroqCalls = 12
const freshRequestBytes = 256 << 10
const freshTotalTextBytes = 8 << 20
const freshASRSeconds = 7200

type freshAudioSecondsKey struct{}
type freshBudget struct {
	mu           sync.Mutex
	TextCalls    int               `json:"openrouter_http_calls"`
	GroqCalls    int               `json:"groq_http_calls"`
	TextBytes    int64             `json:"openrouter_request_bytes"`
	AudioSeconds float64           `json:"groq_audio_seconds"`
	Failed       bool              `json:"limit_reached"`
	Next         http.RoundTripper `json:"-"`
	Save         func() error      `json:"-"`
}

func (b *freshBudget) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != "POST" || r.URL.Scheme != "https" || r.URL.User != nil || r.URL.RawQuery != "" {
		return nil, errors.New("fresh_provider_endpoint")
	}
	b.mu.Lock()
	if b.Failed {
		b.mu.Unlock()
		return nil, errors.New("fresh_provider_budget")
	}
	switch r.URL.Host + r.URL.Path {
	case "openrouter.ai/api/v1/chat/completions":
		if r.ContentLength <= 0 || r.ContentLength > freshRequestBytes || r.GetBody == nil {
			b.Failed = true
			break
		}
		body, e := r.GetBody()
		if e != nil {
			b.Failed = true
			break
		}
		raw, e := io.ReadAll(io.LimitReader(body, freshRequestBytes+1))
		body.Close()
		var data struct {
			Model     string `json:"model"`
			MaxTokens int    `json:"max_tokens"`
		}
		if e != nil || len(raw) > freshRequestBytes || json.Unmarshal(raw, &data) != nil || data.Model != TextModel || data.MaxTokens <= 0 || data.MaxTokens > TextMaxOutputTokens || b.TextCalls >= freshTextCalls || b.TextBytes+int64(len(raw)) > freshTotalTextBytes {
			b.Failed = true
			break
		}
		b.TextCalls++
		b.TextBytes += int64(len(raw))
	case "api.groq.com/openai/v1/audio/transcriptions":
		seconds, ok := r.Context().Value(freshAudioSecondsKey{}).(float64)
		if !ok || seconds <= 0 || seconds > 600 || r.ContentLength <= 0 || r.ContentLength > 24<<20 || b.GroqCalls >= freshGroqCalls || b.AudioSeconds+seconds > freshASRSeconds {
			b.Failed = true
			break
		}
		b.GroqCalls++
		b.AudioSeconds += seconds
	default:
		b.Failed = true
	}
	denied := b.Failed
	// Save must not acquire this mutex. It durably records reservations, including
	// uncertain/lost HTTP responses, so an accidental restart never grants credit.
	var e error
	if b.Save != nil {
		e = b.Save()
	}
	b.mu.Unlock()
	if denied || e != nil {
		return nil, errors.New("fresh_provider_budget")
	}
	return b.Next.RoundTrip(r)
}
func (b *freshBudget) snapshot() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return map[string]any{"openrouter_http_calls": b.TextCalls, "groq_http_calls": b.GroqCalls, "openrouter_request_bytes": b.TextBytes, "groq_audio_seconds": b.AudioSeconds, "limit_reached": b.Failed}
}

type freshProviders struct {
	Native       *HTTPProviders
	AudioSeconds map[string]float64
}

func (p *freshProviders) Text(ctx context.Context, key, kind string, s, contextSegments []Segment) (TextResult, error) {
	return p.Native.Text(ctx, key, kind, s, contextSegments)
}
func (p *freshProviders) Audio(ctx context.Context, key, path string) (ASRResponse, json.RawMessage, error) {
	seconds := p.AudioSeconds[path]
	if seconds <= 0 || seconds > 600 {
		return ASRResponse{}, nil, errors.New("fresh_audio_duration_unverified")
	}
	return p.Native.Audio(context.WithValue(ctx, freshAudioSecondsKey{}, seconds), key, path)
}

type freshMedia struct {
	Native    Media
	Durations map[string]float64
}

func (m *freshMedia) ForJob(j Job, unit int) Media {
	native := m.Native
	if scoped, ok := native.(interface{ ForJob(Job, int) Media }); ok {
		native = scoped.ForJob(j, unit)
	}
	return &freshMedia{Native: native, Durations: m.Durations}
}
func (m *freshMedia) Process(ctx context.Context, r MediaRequest, in, out string) (MediaInfo, error) {
	info, e := m.Native.Process(ctx, r, in, out)
	if e == nil && r.Operation == "audio" {
		if info.ChunkDuration <= 0 || info.ChunkDuration > 600 {
			return MediaInfo{}, errors.New("fresh_audio_duration_unverified")
		}
		m.Durations[out] = info.ChunkDuration
	}
	return info, e
}
