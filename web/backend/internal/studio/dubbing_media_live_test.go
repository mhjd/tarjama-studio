package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in local test: optional earlier clips exercise assembly of distinct
// units, but are not contiguous and do not qualify long-video continuity.
func TestBrokerDubbingMediaLive(t *testing.T) {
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
	fixture := os.Getenv("TARJAMA_RENDER_FIXTURE")
	if fixture == "" {
		t.Fatal("fixture absente")
	}
	files := map[string][]byte{}
	for _, name := range []string{"source.mp4", "audio.wav", "alignment.json", "manifest.json"} {
		b, e := os.ReadFile(filepath.Join(fixture, name))
		if e != nil {
			t.Fatal("fixture inaccessible")
		}
		files[name] = b
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	work := DubbingWork{ID: id(), Owner: "synthetic", ProjectID: "synthetic", Voice: "4482", Quality: "low", Recipe: "qualification-v1", Version: 1, Generation: 1, Phase: "render", Ordinal: 0, Paragraphs: make([]DubbingParagraph, 3)}
	exec := &BrokerDubbingMediaExecutor{Client: client, Root: root, Poll: time.Second, LoadInputs: func(context.Context, DubbingWork) (map[string][]byte, error) { return files, nil }}
	rendered, err := exec.Prepare(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := exec.Prepare(ctx, work)
	if err != nil || resumed.Checkpoint().ArtifactSHA256 != rendered.Checkpoint().ArtifactSHA256 {
		t.Fatal("reprise résultat rendu impossible", err)
	}
	key, err := dubbingOperationKey(work)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, key, "result.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if err = rendered.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
	units := [][]byte{data, data, data}
	if other := os.Getenv("TARJAMA_OTHER_RENDERED"); other != "" {
		for i, name := range []string{"main.mp4", "salutations.mp4"} {
			b, err := os.ReadFile(filepath.Join(other, name))
			if err != nil {
				t.Fatal("autre unité indisponible")
			}
			units[i+1] = b
		}
	}
	entries := make([]any, 0, len(units))
	files = map[string][]byte{}
	for i, unit := range units {
		sum := sha256.Sum256(unit)
		entries = append(entries, map[string]any{"size": len(unit), "sha256": hex.EncodeToString(sum[:])})
		files[fmt.Sprintf("unit-%04d.mp4", i)] = unit
	}
	manifest, err := json.Marshal(map[string]any{"version": 1, "units": entries})
	if err != nil {
		t.Fatal(err)
	}
	files["manifest.json"] = manifest
	work.Phase = "assemble"
	work.Ordinal = 3
	assembled, err := exec.Prepare(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	if !validSHA(assembled.Checkpoint().ArtifactSHA256) {
		t.Fatal("empreinte assemblage absente")
	}
	if err = assembled.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
}
