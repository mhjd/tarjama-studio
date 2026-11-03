package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShortDubbingSourceInputsAreVersionFenced(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	storage := t.TempDir()
	cache := t.TempDir()
	media := "source-" + p.ID + ".mp4"
	if err := os.WriteFile(filepath.Join(storage, media), []byte("private-video"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Media = media
		q.Duration = 4000
		q.Segments = []Segment{{ID: "segment", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour."}}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); err != nil {
			return err
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	storeUnit := func(w DubbingWork, name string, data []byte, audioMS, sourceMS int64) {
		key, err := dubbingOperationKey(w)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(cache, key)
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		fp := dubbingInputFingerprints(map[string][]byte{name: data})[name]
		cp := DubbingCheckpoint{ArtifactSHA256: fp.SHA256, AudioMS: audioMS, SourceMS: sourceMS}
		if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	for _, phase := range []string{"synthesize", "align"} {
		w, err := s.ClaimDubbing(ctx)
		if err != nil || w.Phase != phase {
			t.Fatal(w, err)
		}
		if phase == "synthesize" {
			storeUnit(w, "audio.wav", []byte("audio"), 1000, 4000)
		} else {
			storeUnit(w, "alignment.json", []byte(`{"words":[]}`), 1000, 4000)
		}
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil || w.Phase != "extract" {
		t.Fatal(w, err)
	}
	loader := ShortDubbingInputs{Store: s, Storage: storage, Cache: cache}
	inputs, err := loader.Load(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Start  int64          `json:"start_ms"`
		End    int64          `json:"end_ms"`
		Source map[string]any `json:"source"`
	}
	if json.Unmarshal(inputs["manifest.json"], &manifest) != nil || manifest.Start != 0 || manifest.End != 4000 || manifest.Source["sha256"] == nil {
		t.Fatal("manifest invalide")
	}
	bad := w
	bad.Paragraphs = append([]DubbingParagraph(nil), w.Paragraphs...)
	bad.Paragraphs[0].Start = 1
	if _, err = loader.Load(ctx, bad); err == nil {
		t.Fatal("plage manquante acceptée")
	}
	storeUnit(w, "result.mp4", []byte("extracted"), 0, 4000)
	w, err = s.ClaimDubbing(ctx)
	if err != nil || w.Phase != "render" {
		t.Fatal(w, err)
	}
	renderInputs, err := loader.Load(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	var renderManifest struct {
		Inputs   map[string]map[string]any `json:"inputs"`
		Segments []map[string]any          `json:"segments"`
	}
	if json.Unmarshal(renderInputs["manifest.json"], &renderManifest) != nil || renderManifest.Inputs["audio.wav"]["sha256"] == nil || len(renderManifest.Segments) != 1 {
		t.Fatal("manifeste rendu invalide")
	}
	storeUnit(w, "result.mp4", []byte("rendered"), 0, 4000)
	w, err = s.ClaimDubbing(ctx)
	if err != nil || w.Phase != "assemble" {
		t.Fatal(w, err)
	}
	assembled, err := loader.Load(ctx, w)
	if err != nil || string(assembled["unit-0000.mp4"]) != "rendered" {
		t.Fatal("entrée assemblage invalide", err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = loader.Load(ctx, w); !errors.Is(err, ErrConflict) {
		t.Fatal("version périmée acceptée", err)
	}
}

func TestShortDubbingPlanDoesNotDiscardGaps(t *testing.T) {
	valid := []DubbingParagraph{{Start: 0, End: 4000}, {Start: 4000, End: 9000}, {Start: 9000, End: 13000}}
	if !validShortDubbingPlan(valid, 13000) {
		t.Fatal("plan contigu refusé")
	}
	gap := append([]DubbingParagraph(nil), valid...)
	gap[1].Start++
	if validShortDubbingPlan(gap, 13000) {
		t.Fatal("silence supprimé")
	}
	if validShortDubbingPlan(valid, 13001) {
		t.Fatal("fin omise")
	}
	if validShortDubbingPlan(append(valid, DubbingParagraph{Start: 13000, End: 14000}), 14000) {
		t.Fatal("limite d’unités ignorée")
	}
}

func TestDubbingQualificationRejectsUnsupportedBeforeEnqueue(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	token, csrf := sessionFor(t, s, owner)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Duration = 4000
		q.Segments = []Segment{{ID: "segment", Start: 100, End: 4000, Arabic: "نص", French: "Bonjour."}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + p.ID + "/exports"
	for _, quality := range []string{"high", "low"} {
		code, _ := call(t, server, token, csrf, "POST", path, map[string]any{"version": p.Version, "track": "fr", "quality": quality, "dub": true})
		if code != 400 {
			t.Fatal("demande non admissible acceptée", quality, code)
		}
	}
	jobs, err := s.Jobs(ctx, owner, p.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatal("travail inattendu créé", err)
	}
}
