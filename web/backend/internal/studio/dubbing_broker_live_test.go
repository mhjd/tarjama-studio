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
	client, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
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

func TestDubbingBrokerCancelLive(t *testing.T) {
	if os.Getenv("TARJAMA_LOCAL_TTS_TEST") != "1" {
		t.Skip("qualification locale explicite requise")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("jeton inaccessible")
	}
	client, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	def := operationRequest{Key: "cancel-qualification-" + id(), Profile: "tarjama-tts-qwen-v1", Params: map[string]string{"voice_id": "4482"}}
	first, err := client.create(ctx, def)
	if err != nil {
		t.Fatal(err)
	}
	same, err := client.create(ctx, def)
	if err != nil || first.ID != same.ID {
		t.Fatal("idempotence non respectée", err)
	}
	if err = client.action(ctx, first.ID, "cancel"); err != nil {
		t.Fatal(err)
	}
	for {
		status, err := client.status(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == "cancelled" {
			break
		}
		if status.State == "failed" || status.State == "expired" || status.State == "succeeded" {
			t.Fatal("état inattendu", status.State)
		}
		select {
		case <-ctx.Done():
			t.Fatal("annulation non confirmée")
		case <-time.After(200 * time.Millisecond):
		}
	}
	if err = client.action(ctx, first.ID, "ack"); err != nil {
		t.Fatal(err)
	}
}
