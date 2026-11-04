package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectCheckpointsRejectTampering(t *testing.T) {
	s, owner, p, _, pins := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	renderer := &pinFixtureRenderer{}
	u, err := (PinnedDubbingExecutor{Pins: pins, Renderer: renderer}).Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	pin := renderer.key
	t.Cleanup(func() {
		_ = pins.RequestRetirement(context.Background(), pin)
		_, _ = pins.Advance(context.Background(), pin)
	})
	root := t.TempDir()
	audio := []byte("synthetic audio")
	put := func(work DubbingWork, name string, data []byte) {
		t.Helper()
		key, e := dubbingOperationKey(work)
		if e != nil {
			t.Fatal(e)
		}
		dir := filepath.Join(root, key)
		if e = os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	digest := func(b []byte) string { x := sha256.Sum256(b); return hex.EncodeToString(x[:]) }
	put(w, "audio.wav", audio)
	cp := u.Checkpoint()
	cp.ArtifactSHA256 = digest(audio)
	cp.AudioMS = 1000
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Use the exact checkpoint text as one timed token sequence.
	text := w.Paragraphs[w.Ordinal].Text
	tokens := dubbingTokens(text)
	if len(tokens) == 0 {
		t.Fatal("empty text")
	}
	quoted, _ := json.Marshal(text)
	alignment := []byte(`{"words":[{"word":` + string(quoted) + `,"start":0,"end":0.9}]}`)
	put(w, "alignment.json", alignment)
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: digest(alignment), SourcePinID: pin, AudioMS: 1000}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	takes, err := s.loadDirectTakeCheckpoints(ctx, w, pin, root)
	if err != nil || len(takes) != 1 {
		t.Fatal("checkpoint loading", err)
	}
	batch := audioBatch{StartMS: 0, EndMS: 2000}
	plan := strings.Repeat("a", 64)
	lotData := []byte("0123456789")
	output := inputFingerprint{Size: int64(len(lotData)), SHA256: digest(lotData)}
	for i := 0; i < 2; i++ {
		if err = s.saveAudioBatchCheckpoint(ctx, w, pin, plan, 0, batch, "remote-1", output); err != nil {
			t.Fatal("batch replay", err)
		}
	}
	if err = s.saveAudioBatchCheckpoint(ctx, w, pin, plan, 1, audioBatch{StartMS: 2001, EndMS: 3000}, "remote-2", output); err == nil {
		t.Fatal("batch gap accepted")
	}
	if err = s.saveAudioBatchCheckpoint(ctx, w, pin, strings.Repeat("c", 64), 1, audioBatch{StartMS: 2000, EndMS: 3000}, "remote-2", output); err == nil {
		t.Fatal("different plan accepted")
	}
	if err = s.saveAudioBatchCheckpoint(ctx, w, pin, plan, 1, audioBatch{StartMS: 2000, EndMS: 3000}, "remote-2", output); err != nil {
		t.Fatal("next batch", err)
	}
	cache := t.TempDir()
	for _, x := range []struct{ key, remote string }{{"compose-a", "remote-1"}, {"compose-b", "remote-2"}} {
		dir := filepath.Join(cache, x.key)
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "voice.flac"), lotData, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_composed_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_version,generation,manifest_sha256,remote_id,output_sha256,output_size,acknowledged) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true)`, x.key, w.ID, w.Owner, w.ProjectID, pin, w.Version, w.Generation, strings.Repeat("f", 64), x.remote, output.SHA256, output.Size)
		if err != nil {
			t.Fatal(err)
		}
	}
	final, paths, err := s.loadFinalAudioPlan(ctx, w, pin, plan, cache, 3000)
	if err != nil || len(paths) != 2 || final.OutputSamples != 144000 {
		t.Fatal("final audio plan", err)
	}
	if err = os.WriteFile(paths[1], []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.loadFinalAudioPlan(ctx, w, pin, plan, cache, 3000); err == nil {
		t.Fatal("tampered batch accepted")
	}
	if err = os.WriteFile(takes[0].AudioPath, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.loadDirectTakeCheckpoints(ctx, w, pin, root); err == nil {
		t.Fatal("tampered audio accepted")
	}
}
