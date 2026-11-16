package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type freshRoundTrip func(*http.Request) (*http.Response, error)

func (fn freshRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestFreshProviderBudgetCountsBeforeNetwork(t *testing.T) {
	sent, saved := 0, 0
	b := &freshBudget{Next: freshRoundTrip(func(*http.Request) (*http.Response, error) { sent++; return nil, errors.New("lost response") })}
	b.Save = func() error {
		saved++
		if saved != sent+1 {
			t.Fatal("reservation after network")
		}
		return nil
	}
	for i := 0; i < freshTextCalls; i++ {
		r, _ := http.NewRequest("POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader([]byte(`{"model":"openai/gpt-6-luna","max_tokens":32768}`)))
		_, _ = b.RoundTrip(r)
	}
	r, _ := http.NewRequest("POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader([]byte(`{"model":"openai/gpt-6-luna","max_tokens":32768}`)))
	if _, e := b.RoundTrip(r); e == nil {
		t.Fatal("budget accepted")
	}
	if sent != 48 || b.TextCalls != 48 || !b.Failed {
		t.Fatal(sent, b.snapshot())
	}
}
func TestFreshProviderBudgetFailClosed(t *testing.T) {
	for _, tc := range []struct{ name, url, body string }{
		{"wrong host", "https://example.com/api", "{}"}, {"wrong model", "https://openrouter.ai/api/v1/chat/completions", `{"model":"other","max_tokens":1}`}, {"token excess", "https://openrouter.ai/api/v1/chat/completions", `{"model":"openai/gpt-6-luna","max_tokens":32769}`}, {"unknown audio duration", "https://api.groq.com/openai/v1/audio/transcriptions", "audio"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &freshBudget{Next: freshRoundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("network"); return nil, nil })}
			r, _ := http.NewRequest("POST", tc.url, strings.NewReader(tc.body))
			if _, e := b.RoundTrip(r); e == nil {
				t.Fatal("accepted")
			}
		})
	}
	b := &freshBudget{Next: freshRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	for i := 0; i < 12; i++ {
		r, _ := http.NewRequestWithContext(context.WithValue(context.Background(), freshAudioSecondsKey{}, float64(600)), "POST", "https://api.groq.com/openai/v1/audio/transcriptions", strings.NewReader("audio"))
		if _, e := b.RoundTrip(r); e != nil {
			t.Fatal(e)
		}
	}
	r, _ := http.NewRequestWithContext(context.WithValue(context.Background(), freshAudioSecondsKey{}, float64(1)), "POST", "https://api.groq.com/openai/v1/audio/transcriptions", strings.NewReader("audio"))
	if _, e := b.RoundTrip(r); e == nil {
		t.Fatal("13th ASR")
	}
}
func TestFreshPrivateDiagnosticsAreUsefulAndRedacted(t *testing.T) {
	dir := t.TempDir()
	pub, e := os.Create(filepath.Join(dir, "events"))
	if e != nil {
		t.Fatal(e)
	}
	defer pub.Close()
	priv, e := os.Create(filepath.Join(dir, "native"))
	if e != nil {
		t.Fatal(e)
	}
	defer priv.Close()
	w := freshPrivateLog{Public: pub, Private: priv, Redact: freshRedactor(Config{GroqKey: "secret-groq-value"}, DubbingRuntimeCandidate{})}
	_, e = w.Write([]byte("native HTTP503 remote=abcdef exit_code=1 cause=memory_below_threshold secret-groq-value Bearer abc123\n"))
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(priv.Name())
	if !bytes.Contains(raw, []byte("HTTP503")) || !bytes.Contains(raw, []byte("exit_code=1")) || bytes.Contains(raw, []byte("secret-groq-value")) || bytes.Contains(raw, []byte("abc123")) {
		t.Fatal(string(raw))
	}
	raw, _ = os.ReadFile(pub.Name())
	if bytes.Contains(raw, []byte("HTTP503")) || bytes.Contains(raw, []byte("secret")) {
		t.Fatal("public disclosure")
	}
}
func TestFreshMetricsAndExternalReceipt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "metrics.json")
	m := freshMetrics{UTC: time.Now().UTC(), Root: 20 * freshGiB, Annex: 30 * freshGiB, Memory: 12 * freshGiB}
	if e := freshAtomic(p, m); e != nil {
		t.Fatal(e)
	}
	if _, e := freshReadMetrics(p); e != nil {
		t.Fatal(e)
	}
	m.DiskPressure = true
	freshAtomic(p, m)
	if _, e := freshReadMetrics(p); e == nil {
		t.Fatal("DiskPressure accepted")
	}
	m.DiskPressure = false
	m.UTC = time.Now().Add(-time.Minute)
	freshAtomic(p, m)
	if _, e := freshReadMetrics(p); e == nil {
		t.Fatal("stale metrics")
	}
	a := freshArtifact{Size: 100, SHA: strings.Repeat("a", 64), Duration: 3600000, Width: 1920, Height: 1080}
	r := freshReport{RunID: id(), Status: "ready_for_external_verification", Artifacts: map[string]freshArtifact{"original_subtitled": a, "french_dubbed": a}}
	v := freshVerification{Version: 1, RunID: r.RunID, Status: "passed", Artifacts: map[string]freshArtifact{"original_subtitled": a, "french_dubbed": a}}
	if freshVerifyReceipt(r, v) == nil {
		t.Fatal("no decode accepted")
	}
	a.Decoded = true
	v.Artifacts["original_subtitled"] = a
	v.Artifacts["french_dubbed"] = a
	if e := freshVerifyReceipt(r, v); e != nil {
		t.Fatal(e)
	}
	a.SHA = strings.Repeat("b", 64)
	v.Artifacts["french_dubbed"] = a
	if freshVerifyReceipt(r, v) == nil {
		t.Fatal("wrong artifact")
	}
}
func TestFreshEntryRejectsProduction(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	if FreshPipelineQualificationCommand(context.Background(), []string{"run", "--config-file", "/none"}) == nil {
		t.Fatal("production accepted")
	}
}

type freshTestMedia struct{}

func (freshTestMedia) Process(_ context.Context, r MediaRequest, in, out string) (MediaInfo, error) {
	raw := []byte(strings.Repeat("synthetic qualification bytes ", 8000))
	if e := os.WriteFile(out, raw, 0600); e != nil {
		return MediaInfo{}, e
	}
	return MediaInfo{Duration: 3612829, Width: 640, Height: 360, ChunkDuration: r.Duration, ProducedSize: int64(len(raw)), ProducedSHA256: shaHex(raw)}, nil
}

type freshTestProviders struct{}

func (freshTestProviders) Audio(context.Context, string, string) (ASRResponse, json.RawMessage, error) {
	return ASRResponse{Segments: []ASRSegment{{Start: 0, End: 1, Text: "السلام عليكم"}}}, json.RawMessage(`{}`), nil
}
func (freshTestProviders) Text(_ context.Context, key, kind string, s, ctx []Segment) (TextResult, error) {
	var out TextResult
	var entries []map[string]string
	for _, segment := range s {
		text := segment.Arabic
		if kind == "translate" {
			text = "Bonjour."
		}
		entries = append(entries, map[string]string{"id": segment.ID, "text": text})
	}
	raw, _ := json.Marshal(map[string]any{"segments": entries})
	json.Unmarshal(raw, &out)
	return out, nil
}
func TestFreshNativeAPIAndOrdinaryWorkerUntilDubbingGate(t *testing.T) {
	s := testStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := Config{Mode: "test", Storage: t.TempDir(), GroqKey: "synthetic-groq", OpenRouterKey: "synthetic-openrouter", DubbingQualification: true, DubbingDirectCandidate: true}
	auth, _ := NewAuth(ctx, s, c)
	owner, e := s.User(ctx, "urn:qualification:fresh", id())
	if e != nil {
		t.Fatal(e)
	}
	api := &API{Store: s, Config: c, Auth: auth}
	server := httptest.NewServer(api.Routes())
	defer server.Close()
	auth.Config.Origin = server.URL
	writer := &freshCookieWriter{HeaderMap: make(http.Header)}
	req, _ := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
	if e = auth.session(writer, req, owner); e != nil {
		t.Fatal(e)
	}
	cookies := (&http.Response{Header: writer.Header()}).Cookies()
	journal := t.TempDir()
	events, _ := os.Create(filepath.Join(journal, "events"))
	defer events.Close()
	metrics := filepath.Join(t.TempDir(), "metrics.json")
	writeMetrics := func() {
		_ = freshAtomic(metrics, freshMetrics{UTC: time.Now().UTC(), Root: 20 * freshGiB, Annex: 30 * freshGiB, Memory: 16 * freshGiB})
	}
	writeMetrics()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				writeMetrics()
			}
		}
	}()
	f := &freshCampaign{C: freshConfig{RunID: id(), Journal: journal, MetricsFile: metrics, WaitSeconds: 30, RegularReserve: 5 * freshGiB, VoiceReserve: 2 * freshGiB, AssemblyReserve: 3 * freshGiB}, Config: c, S: s, Owner: owner, HTTP: server.Client(), Origin: server.URL, Cookie: cookies[0].Value, Events: events, Budget: &freshBudget{}, lastProgress: time.Now(), Report: freshReport{Artifacts: map[string]freshArtifact{}}}
	var session struct {
		CSRF string `json:"csrf"`
	}
	if e = f.api(ctx, "GET", "/api/session", nil, &session); e != nil {
		t.Fatal(e)
	}
	f.CSRF = session.CSRF
	worker := &Worker{Store: s, Config: c, Media: freshTestMedia{}, Providers: freshTestProviders{}}
	e = f.run(ctx, worker)
	if e == nil || f.Report.Phase != "dubbing" {
		t.Fatal("must stop at actual broker configuration gate, never claim whole pipeline", f.Report.Phase, e)
	}
	p, jobs, e := f.project(ctx)
	if e != nil || p.Stage != "ready" || p.URL != freshURL {
		t.Fatal(p.Stage, e)
	}
	for _, j := range jobs {
		if j.State != "succeeded" {
			t.Fatal(j.Kind, j.State)
		}
	}
	if len(jobs) != 5 || f.Report.RangeChecks == 0 || f.Report.Artifacts["original_subtitled"].Decoded {
		t.Fatal("missing real API transitions or fabricated decoding")
	}
	var version string
	if e = s.DB.QueryRow(ctx, `SELECT prompt_version FROM job_chunks c JOIN jobs j ON j.id=c.job_id WHERE j.kind='translate' LIMIT 1`).Scan(&version); e != nil || version != "translation-v7-short-respect-marks" {
		t.Fatal(version, e)
	}
}
