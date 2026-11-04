package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type testBatchComposer struct {
	store     *Store
	work      DubbingWork
	pin, root string
	calls     int
}

func (c *testBatchComposer) Compose(ctx context.Context, _ audioComposeManifest, _ []directTakeCheckpoint) (string, inputFingerprint, error) {
	c.calls++
	key := "compose-test-" + string(rune('a'+c.calls-1))
	remote := "remote-" + string(rune('a'+c.calls-1))
	path := filepath.Join(c.root, key, "voice.flac")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", inputFingerprint{}, err
	}
	if err := os.WriteFile(path, []byte(key), 0600); err != nil {
		return "", inputFingerprint{}, err
	}
	fp, err := fingerprint(path, 16<<20)
	if err != nil {
		return "", fp, err
	}
	_, err = c.store.DB.Exec(ctx, `INSERT INTO dubbing_composed_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_version,generation,manifest_sha256,remote_id,output_sha256,output_size,acknowledged) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true) ON CONFLICT DO NOTHING`, key, c.work.ID, c.work.Owner, c.work.ProjectID, c.pin, c.work.Version, c.work.Generation, strings.Repeat("f", 64), remote, fp.SHA256, fp.Size)
	return path, fp, err
}

func TestComposeAudioBatchesFencedAndContinuous(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, pins := pinFixture(t)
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
	cp := u.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	cp.AudioMS = 1000
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin, AudioMS: 1000}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	composer := &testBatchComposer{store: s, work: w, pin: pin, root: cache}
	takePath := filepath.Join(t.TempDir(), "take.wav")
	if err = os.WriteFile(takePath, []byte("synthetic take"), 0600); err != nil {
		t.Fatal(err)
	}
	takeFP, err := fingerprint(takePath, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	takes := make([]directTakeCheckpoint, 4)
	places := make([]directPlacement, 4)
	for i := range takes {
		takes[i].AudioPath = takePath
		takes[i].Audio = DubbingCheckpoint{ArtifactSHA256: takeFP.SHA256, AudioMS: 1000}
		places[i] = directPlacement{VoiceStart: int64(i) * 2000, End: int64(i)*2000 + 1500}
	}
	sha, plan, paths, err := s.composeAudioBatches(ctx, w, pin, cache, takes, places, 8000, composer)
	if err != nil || !validSHA(sha) || len(paths) != 2 || plan.OutputSamples != 8000*48 {
		t.Fatal("batch assembly", err)
	}
	composer.calls = 0
	replayed, replayPlan, replayPaths, err := s.composeAudioBatches(ctx, w, pin, cache, takes, places, 8000, composer)
	if err != nil || replayed != sha || replayPlan.OutputSamples != plan.OutputSamples || len(replayPaths) != len(paths) {
		t.Fatal("batch replay", err)
	}
	// A changed input definition cannot overwrite the earlier durable plan.
	composer.calls = 0
	changed := append([]directTakeCheckpoint(nil), takes...)
	changed[0].Audio.ArtifactSHA256 = strings.Repeat("b", 64)
	if _, _, _, err = s.composeAudioBatches(ctx, w, pin, cache, changed, places, 8000, composer); err == nil {
		t.Fatal("changed plan accepted")
	}
	composer.calls = 0
	if _, _, _, err = s.composeAudioBatches(ctx, w, pin, cache, takes, places, 130000, composer); err == nil || composer.calls != 0 {
		t.Fatal("unqualified silence submitted to broker")
	}
	// A project version change fences the job before any further composition.
	if _, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil }); err != nil {
		t.Fatal(err)
	}
	composer.calls = 0
	if _, _, _, err = s.composeAudioBatches(ctx, w, pin, cache, takes, places, 8000, composer); err == nil || composer.calls != 0 {
		t.Fatal("stale job not fenced")
	}
}
