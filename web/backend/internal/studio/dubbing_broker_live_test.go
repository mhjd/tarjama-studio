package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in local qualification only; never runs as part of ordinary CI.
func TestBrokerDubbingLive(t *testing.T) {
	if os.Getenv("TARJAMA_LOCAL_TTS_TEST") != "1" {
		t.Skip("qualification locale explicite requise")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("jeton de test inaccessible")
	}
	client, err := NewIsolatedMTLSClient("https://127.0.0.1:40004", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "private")
	w := DubbingWork{ID: id(), Owner: "synthetic", ProjectID: "synthetic", Voice: "4482", Quality: "low", Recipe: "qualification-v1", Version: 1, Generation: 1, Phase: "synthesize", Paragraphs: []DubbingParagraph{{Start: 0, End: 5000, Text: "Bonjour, ceci est un essai en français."}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	exec := &BrokerDubbingExecutor{Client: client, Root: root, Poll: time.Second}
	take, err := exec.Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	cp := take.Checkpoint()
	resumed, err := exec.Prepare(ctx, w)
	if err != nil || resumed.Checkpoint().ArtifactSHA256 != cp.ArtifactSHA256 {
		t.Fatal("reprise de la synthèse non acquittée impossible", err)
	}
	if !validSHA(cp.ArtifactSHA256) {
		t.Fatal("empreinte absente")
	}
	if err = take.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
	exec.LoadCheckpoint = func(_ context.Context, _ DubbingWork) (DubbingCheckpoint, error) { return cp, nil }
	w.Phase = "align"
	alignment, err := exec.Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if !validSHA(alignment.Checkpoint().ArtifactSHA256) {
		t.Fatal("empreinte alignement absente")
	}
	if err = alignment.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
}
