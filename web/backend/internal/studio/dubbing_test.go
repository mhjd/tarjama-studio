package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"testing"
	"time"
)

func TestDubbingVocalParagraphsKeepSentencesIDsAndLongPauses(t *testing.T) {
	segments := []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "M. Dupont explique", Version: 1}, {ID: "b", Start: 1000, End: 2500, Arabic: "نص", French: "ce résultat.", Version: 1}, {ID: "c", Start: 4500, End: 6000, Arabic: "نص", French: "Puis il continue.", Version: 1}}
	p, e := dubbingParagraphs(segments)
	if e != nil || len(p) != 2 || strings.Join(p[0].IDs, ",") != "a,b" || p[1].Start != 4500 {
		t.Fatal(p, e)
	}
	segments[2].French = strings.Repeat("mot ", 1100)
	if _, e = dubbingParagraphs(segments); e == nil {
		t.Fatal("unsafe unbroken take accepted")
	}
}
func TestDubbingVoicesStayPrivateAndRequireQualification(t *testing.T) {
	s := testStore(t)
	a, p := fixture(t, s)
	b, _ := fixture(t, s)
	_, server := testAPI(t, s)
	at, ac := sessionFor(t, s, a)
	bt, bc := sessionFor(t, s, b)
	code, body := call(t, server, at, ac, "GET", "/api/voice", nil)
	var settings struct {
		ID        string  `json:"voice_id"`
		Voices    []Voice `json:"voices"`
		Available bool    `json:"available"`
	}
	json.Unmarshal(body, &settings)
	if code != 200 || settings.ID != "4482" || len(settings.Voices) != 3 || settings.Available {
		t.Fatal(code, string(body))
	}
	code, _ = call(t, server, at, ac, "PUT", "/api/voice", map[string]string{"voice_id": "1770"})
	if code != 200 {
		t.Fatal(code)
	}
	id, _ := s.voice(context.Background(), b)
	if id != "4482" {
		t.Fatal("voice preference leaked")
	}
	code, _ = call(t, server, bt, ac, "PUT", "/api/voice", map[string]string{"voice_id": "6318"})
	if code != 403 {
		t.Fatal("CSRF bypass", code)
	}
	code, _ = call(t, server, bt, bc, "PUT", "/api/voice", map[string]string{"voice_id": "remote-url"})
	if code != 400 {
		t.Fatal("arbitrary voice accepted")
	}
	code, _ = call(t, server, at, ac, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": p.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 400 {
		t.Fatal("unqualified generation accepted", code)
	}
}

func TestDubbingQueueResumesShortUnitsAndDiscardsStaleResults(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.TranslationSource = 1
		q.ConfirmedReview = q.Version
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		var original string
		if e := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); e != nil {
			return e
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimDubbing(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("dub started before original ready", err)
	}
	jobs, _ := s.Jobs(ctx, owner, p.ID)
	if _, err = s.DB.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil || work.Phase != "synthesize" {
		t.Fatal(work, err)
	}
	if _, err = s.ClaimDubbing(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("concurrent heavy jobs", err)
	}
	checkpoint := DubbingCheckpoint{ArtifactSHA256: strings.Repeat("a", 64), AudioMS: 1000, TextChars: 8, SourceMS: 4000}
	if err = s.RecordDubbingUnit(ctx, work, checkpoint, time.Second); err != nil {
		t.Fatal(err)
	}
	resumed, err := s.ClaimDubbing(ctx)
	if err != nil || resumed.Phase != "align" {
		t.Fatal("completed take repeated", resumed, err)
	}
	previous := resumed
	previous.Phase = "synthesize"
	loaded, err := s.LoadDubbingCheckpoint(ctx, previous)
	if err != nil || loaded.ArtifactSHA256 != checkpoint.ArtifactSHA256 {
		t.Fatal("valid checkpoint unavailable", err)
	}
	foreign := previous
	foreign.Owner = "foreign"
	if _, err = s.LoadDubbingCheckpoint(ctx, foreign); err == nil {
		t.Fatal("foreign checkpoint exposed")
	}
	if _, err = s.DB.Exec(ctx, "UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1", resumed.ID); err != nil {
		t.Fatal(err)
	}
	replacement, err := s.ClaimDubbing(ctx)
	if err != nil || replacement.Lease == resumed.Lease || replacement.Phase != "align" {
		t.Fatal(replacement, err)
	}
	if _, err = s.LoadDubbingCheckpoint(ctx, previous); err == nil {
		t.Fatal("stale lease read checkpoint")
	}
	if err = s.RecordDubbingUnit(ctx, resumed, checkpoint, time.Second); !errors.Is(err, ErrConflict) {
		t.Fatal("stale lease published", err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, replacement.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, replacement, checkpoint, time.Second); !errors.Is(err, ErrConflict) {
		t.Fatal("cancelled result published", err)
	}
	after, _ := s.Jobs(ctx, owner, p.ID)
	if after[0].State != "succeeded" {
		t.Fatal("original disappeared", after)
	}
}
func TestDubbingQueueRejectsChangedProject(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		var original string
		tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original)
		if _, e := tx.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); e != nil {
			return e
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.Mutate(ctx, owner, p.ID, func(p *Project, _ pgx.Tx) error { p.Version++; return nil })
	if s.HeartbeatDubbing(ctx, work) {
		t.Fatal("stale project heartbeat accepted")
	}
	if err = s.RecordDubbingUnit(ctx, work, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("b", 64)}, time.Second); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
}

func TestDubbingEstimateAbstainsWithoutFullPipelineMeasurements(t *testing.T) {
	h := []dubbingObservation{}
	for range 3 {
		h = append(h, dubbingObservation{Phase: "synthesize", ElapsedMS: 7000, AudioMS: 1000, TextChars: 10})
	}
	if estimateDubbingSeconds(100, 10000, h) != nil {
		t.Fatal("TTS-only observation treated as complete render estimate")
	}
	for range 3 {
		h = append(h, dubbingObservation{Phase: "align", ElapsedMS: 100, AudioMS: 1000}, dubbingObservation{Phase: "render", ElapsedMS: 200, SourceMS: 1000}, dubbingObservation{Phase: "assemble", ElapsedMS: 100, SourceMS: 1000})
	}
	seconds := estimateDubbingSeconds(100, 10000, h)
	if seconds == nil || *seconds != 120 {
		t.Fatal(seconds)
	}
	if estimateDubbingSeconds(-1, 1000, h) != nil {
		t.Fatal("invalid work estimated")
	}
}

func TestDubbingWindowRecipePreservesLegacyPhaseOrder(t *testing.T) {
	for _, tc := range []struct{ name, recipe, next string }{{"legacy", legacyDubbingRecipe, "render"}, {"window", dubbingRecipe, "extract"}} {
		t.Run(tc.name, func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			owner, p := fixture(t, s)
			_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
				for i := range q.Segments {
					q.Segments[i].French = "Bonjour."
				}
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
				if err := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); err != nil {
					return err
				}
				_, err := tx.Exec(ctx, "UPDATE dubbing_jobs SET recipe=$2 WHERE project_id=$1", q.ID, tc.recipe)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			cp := DubbingCheckpoint{ArtifactSHA256: strings.Repeat("a", 64)}
			for _, phase := range []string{"synthesize", "align"} {
				work, err := s.ClaimDubbing(ctx)
				if err != nil || work.Phase != phase {
					t.Fatalf("%s: %+v %v", phase, work, err)
				}
				if err = s.RecordDubbingUnit(ctx, work, cp, time.Second); err != nil {
					t.Fatal(err)
				}
			}
			work, err := s.ClaimDubbing(ctx)
			if err != nil || work.Phase != tc.next {
				t.Fatalf("next: %+v %v", work, err)
			}
			if tc.next == "extract" {
				wrong := work
				wrong.Phase = "render"
				if err = s.RecordDubbingUnit(ctx, wrong, cp, time.Second); !errors.Is(err, ErrConflict) {
					t.Fatal("checkpoint hors ordre accepté", err)
				}
				if err = s.RecordDubbingUnit(ctx, work, cp, time.Second); err != nil {
					t.Fatal(err)
				}
				work, err = s.ClaimDubbing(ctx)
				if err != nil || work.Phase != "render" {
					t.Fatalf("after extract: %+v %v", work, err)
				}
			}
		})
	}
}

func TestDubbingQualificationCannotEnableProduction(t *testing.T) {
	s := testStore(t)
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.Mode = "production"
	a.Config.DubbingQualification = true
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "GET", "/api/voice", nil)
	var settings struct {
		Available bool `json:"available"`
	}
	if code != 200 || json.Unmarshal(body, &settings) != nil || settings.Available {
		t.Fatal("doublage exposé", code)
	}
	code, _ = call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": p.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 400 {
		t.Fatal("activation non autorisée", code)
	}
}
