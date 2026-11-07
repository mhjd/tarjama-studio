package studio

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStreamDubbingPartsTarDeterministicAndBounded(t *testing.T) {
	if maxDubbingPartsTar != 1<<30 {
		t.Fatal("TAR limit does not match the qualified broker")
	}
	root := t.TempDir()
	files := map[string]string{}
	plan := variableAudioManifest{Version: 2, SampleRate: 48000, OutputSamples: 120000}
	for _, x := range []struct{ name, content string }{{"part-0000.flac", "first synthetic"}, {"part-0002.flac", "second synthetic"}} {
		p := filepath.Join(root, x.name)
		if err := os.WriteFile(p, []byte(x.content), 0600); err != nil {
			t.Fatal(err)
		}
		files[x.name] = p
		fp, err := fingerprint(p, 16<<20)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Parts) == 1 {
			plan.Parts = append(plan.Parts, variableAudioPart{Kind: "silence", Samples: 24000})
		}
		plan.Parts = append(plan.Parts, variableAudioPart{Kind: "audio", Name: x.name, Size: fp.Size, SHA256: fp.SHA256, Samples: 48000})
	}
	first, err := streamDubbingPartsTar(context.Background(), io.Discard, plan, files)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	second, err := streamDubbingPartsTar(context.Background(), &output, plan, files)
	if err != nil || first != second || int64(output.Len()) != first.Size {
		t.Fatal("nondeterministic tar", err)
	}
	sum := sha256.Sum256(output.Bytes())
	if hex.EncodeToString(sum[:]) != first.SHA256 {
		t.Fatal("archive hash")
	}
	if !bytes.Equal(output.Bytes()[257:265], []byte("ustar\x0000")) {
		t.Fatal("non-USTAR header")
	}
	r := tar.NewReader(bytes.NewReader(output.Bytes()))
	for _, name := range []string{"part-0000.flac", "part-0002.flac"} {
		h, e := r.Next()
		if e != nil || h.Name != name || h.Typeflag != tar.TypeReg {
			t.Fatal("member", e)
		}
	}
	if _, err = r.Next(); err != io.EOF {
		t.Fatal("unexpected tar member", err)
	}
	if err = os.WriteFile(files["part-0000.flac"], []byte("tamper same len"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = streamDubbingPartsTar(context.Background(), io.Discard, plan, files); err == nil {
		t.Fatal("tampered part accepted")
	}
	if err = os.Remove(files["part-0002.flac"]); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(files["part-0000.flac"], files["part-0002.flac"]); err != nil {
		t.Fatal(err)
	}
	if _, err = streamDubbingPartsTar(context.Background(), io.Discard, plan, files); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestUploadDubbingPartsTarStreamsAndStopsOnRefusal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "part")
	if err := os.WriteFile(path, []byte("synthetic audio bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprint(path, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	plan := variableAudioManifest{Version: 2, SampleRate: 48000, OutputSamples: 48000, Parts: []variableAudioPart{{Kind: "audio", Name: "part-0000.flac", Size: fp.Size, SHA256: fp.SHA256, Samples: 48000}}}
	files := map[string]string{"part-0000.flac": path}
	want, err := streamDubbingPartsTar(context.Background(), io.Discard, plan, files)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/jobs/job/inputs/parts.tar" || r.Header.Get("X-Content-SHA256") != want.SHA256 || r.ContentLength != want.Size {
			t.Error("unexpected request")
		}
		data, e := io.ReadAll(r.Body)
		if e != nil {
			t.Error(e)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want.SHA256 {
			t.Error("archive hash")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	if err = client.uploadDubbingPartsTar(context.Background(), "job", plan, files, want); err != nil {
		t.Fatal(err)
	}
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer refuse.Close()
	client.URL = refuse.URL
	client.HTTP = refuse.Client()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err = client.uploadDubbingPartsTar(ctx, "job", plan, files, want); err == nil {
		t.Fatal("refusal ignored")
	}
}

// Optional private interoperability fixture. The test writes to the specified
// qualification directory only; it is never invoked by production.
func TestEmitDubbingTarInterop(t *testing.T) {
	root := os.Getenv("TARJAMA_TAR_INTEROP_DIR")
	if root == "" {
		t.Skip("fixture explicite requise")
	}
	ref := filepath.Join(root, "reference.flac")
	fp, err := fingerprint(ref, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	plan := variableAudioManifest{Version: 2, SampleRate: 48000, OutputSamples: 72000, Parts: []variableAudioPart{{Kind: "audio", Name: "part-0000.flac", Size: fp.Size, SHA256: fp.SHA256, Samples: 48000}, {Kind: "silence", Samples: 24000}}}
	input := filepath.Join(root, "inputs")
	if err = os.Mkdir(input, 0700); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(input, "manifest.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(input, "parts.tar"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := streamDubbingPartsTar(context.Background(), f, plan, map[string]string{"part-0000.flac": ref})
	closeErr := f.Close()
	if writeErr != nil {
		t.Fatal(writeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}
