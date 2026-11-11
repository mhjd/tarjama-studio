package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContextFailureCategoriesBoundToStructuredReceipt(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		split bool
		bad   bool
	}{
		{`{"event":"qwen_engine_failed","category":"context_exhausted","context_tokens":1536,"frame_limit":768,"prompt_positions":1012,"safety_positions":32}`, true, false},
		{`{"event":"qwen_engine_failed","category":"generation_limit","context_tokens":1536,"frame_limit":768,"frames":768}`, true, false},
		{`{"event":"qwen_engine_failed","category":"generation_limit","reason":"audio_duration_guard"}`, true, false},
		{`{"event":"qwen_runner_failed","category":"unknown","exception_type":"ValueError"}`, false, false},
		{`{"event":"qwen_engine_failed","category":"generation_status_unavailable"}`, false, false},
		{`{"event":"qwen_engine_failed","category":"engine_failed"}`, false, false},
		{`{"event":"qwen_engine_failed","category":"context_exhausted","context_tokens":768}`, false, true},
		{`{"event":"qwen_engine_failed","category":"context_exhausted"} stderr`, false, true},
		{`{"event":"qwen_engine_failed","category":"context_exhausted","category":"unknown"}`, false, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/jobs/failed/diagnostics" {
				t.Error("unexpected mutation")
			}
			w.Write([]byte(tc.raw))
		}))
		client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
		stop, err := readContextFailure(context.Background(), client, "failed")
		server.Close()
		if (err != nil) != tc.bad || (stop != nil) != tc.split {
			t.Fatal("wrong failure handling", tc.raw, stop, err)
		}
	}
}
func TestContextGuardedCompletionDoesNotInventEOS(t *testing.T) {
	text := "Bonjour."
	tree, err := newDubbingContextTree("dub-"+contextHash("parent"), text, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err = tree.completeGuarded(text, "", "remote", contextHash("audio"), 100, "wrong"); err == nil {
		t.Fatal("unqualified runner accepted")
	}
	if err = tree.completeGuarded(text, "", "remote", contextHash("audio"), 100, qualifiedContextRunnerSHA); err != nil {
		t.Fatal(err)
	}
	if tree.Nodes[0].Frames != 0 || tree.Nodes[0].FinishReason != "runner_guard_passed" || tree.validate(text) != nil {
		t.Fatal("invented completion metadata")
	}
}
func TestAdaptiveRuntimeRejectsProduction(t *testing.T) {
	t.Setenv("TARJAMA_DUBBING_WORKER_EXPLICIT", "1")
	t.Setenv("TARJAMA_DUBBING_CONTEXT_SPLIT", "1")
	t.Setenv("APP_MODE", "production")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("production adaptive context accepted")
	}
}
