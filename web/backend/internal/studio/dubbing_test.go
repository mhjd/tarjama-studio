package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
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
	work := dubbingRemaining{SynthesisChars: 100, AlignmentChars: 100, RenderMS: 10000, AssemblyMS: 10000}
	if estimate, scope := estimateDubbingSeconds(work, h); estimate == nil || *estimate != 120 || scope != "synthesis" {
		t.Fatal("TTS-only observation must be labelled", estimate, scope)
	}
	for range 3 {
		h = append(h, dubbingObservation{Phase: "align", ElapsedMS: 100, AudioMS: 1000}, dubbingObservation{Phase: "render", ElapsedMS: 200, SourceMS: 1000}, dubbingObservation{Phase: "assemble", ElapsedMS: 100, SourceMS: 1000})
	}
	seconds, scope := estimateDubbingSeconds(work, h)
	if seconds == nil || *seconds != 120 || scope != "" {
		t.Fatal(seconds)
	}
	if estimate, _ := estimateDubbingSeconds(dubbingRemaining{SynthesisChars: -1}, h); estimate != nil {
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

func TestDirectDubbingQualificationQueuesAfterOriginal(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	a.Config.DubbingDirectCandidate = true
	media := id() + ".mp4"
	if err := os.WriteFile(filepath.Join(a.Config.Storage, media), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.Duration = 84000
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "high", "dub": true})
	if code != 200 {
		t.Fatal(code, string(body))
	}
	var recipe, original, state, quality, kind string
	if err = s.DB.QueryRow(ctx, `SELECT d.recipe,d.original_job,j.state,d.quality,j.kind FROM dubbing_jobs d JOIN jobs j ON j.id=d.original_job WHERE d.project_id=$1`, p.ID).Scan(&recipe, &original, &state, &quality, &kind); err != nil || recipe != directDubbingRecipe || state != "queued" || quality != "high" || kind != "export_fr_high" {
		t.Fatal("incorrect queued work", recipe, state, err)
	}
	if _, err = s.ClaimDubbing(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("dub started before original", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); err != nil {
		t.Fatal(err)
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil || w.Recipe != directDubbingRecipe || w.Phase != "synthesize" {
		t.Fatal("direct job unavailable", err)
	}
}

func TestDubbingRecipeConflictDoesNotReuseDifferentJob(t *testing.T) {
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
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if e := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); e != nil {
			return e
		}
		if e := enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe); !errors.Is(e, ErrConflict) {
			return errors.New("different recipe reused")
		}
		var recipe string
		if e := tx.QueryRow(ctx, `SELECT recipe FROM dubbing_jobs WHERE project_id=$1`, q.ID).Scan(&recipe); e != nil {
			return e
		}
		if recipe != dubbingRecipe {
			return errors.New("recipe overwritten")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestExplicitProductionReleaseQueuesDirectRecipe(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.Mode = "production"
	a.Config.DubbingReleaseEnabled = true
	media := id() + ".mp4"
	if err := os.WriteFile(filepath.Join(a.Config.Storage, media), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.Duration = 84000
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatal(code, string(body))
	}
	var recipe string
	if err = s.DB.QueryRow(ctx, `SELECT recipe FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&recipe); err != nil || recipe != directDubbingRecipe {
		t.Fatal("direct recipe not queued", err)
	}
}

func TestDubbingDurationLimitIsExplicitAndDoesNotQueue(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.Mode, a.Config.DubbingReleaseEnabled = "production", true
	media := id() + ".mp4"
	if err := os.WriteFile(filepath.Join(a.Config.Storage, media), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage, q.ConfirmedReview, q.Media, q.Duration = "ready", q.Version, media, maxDubbingSourceMS+1
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 400 || !strings.Contains(string(body), "2 heures maximum") {
		t.Fatal(code, string(body))
	}
	jobs, err := s.Jobs(ctx, owner, p.ID)
	if err != nil || len(jobs) != 0 {
		t.Fatal("rejected request queued work", jobs, err)
	}
	project, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Duration = maxDubbingSourceMS; return nil })
	if err != nil {
		t.Fatal(err)
	}
	code, body = call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatal("exact limit rejected", code, string(body))
	}
}

func TestDirectDubbingWaitsForExpiredYoutubeRecovery(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	a.Config.DubbingDirectCandidate = true
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = ""
		q.MediaExpired = true
		q.MediaUploaded = false
		q.URL = "https://www.youtube.com/watch?v=YuV8IY-Bgoc"
		q.Duration = 84000
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatal(code, string(body))
	}
	if _, err = s.ClaimDubbing(ctx); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("dub started before video recovery/export", err)
	}
}

func TestDubbingListingUsesRemainingPassagesAndComparableChronos(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	owner, p := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	a.Config.DubbingDirectCandidate = true
	token, csrf := sessionFor(t, s, owner)

	_, err := s.Mutate(ctx, owner, p.ID, func(p *Project, tx pgx.Tx) error {
		p.Stage = "ready"
		p.Duration = 10000
		p.Segments[0].French = "Bonjour."
		p.Segments[1].Start, p.Segments[1].End = 5000, 7000
		p.Segments[1].French = "Bienvenue."
		if err := enqueue(ctx, tx, owner, *p, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", p.ID).Scan(&original); err != nil {
			return err
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *p, original, "4482", "low", directDubbingRecipe)
	})
	if err != nil {
		t.Fatal(err)
	}
	get := func() DubbingJob {
		t.Helper()
		code, body := call(t, server, token, csrf, "GET", "/api/projects/"+p.ID+"/doublages", nil)
		var result []DubbingJob
		if err := json.Unmarshal(body, &result); code != 200 || err != nil || len(result) != 1 {
			t.Fatal(code, string(body), err)
		}
		return result[0]
	}
	cold := get()
	if cold.TotalPassages != 2 || cold.PreparedPassages != 0 || cold.Estimate != nil {
		t.Fatalf("unexpected initial ETA: %+v", cold)
	}
	addUnit := func(job string, ordinal int, phase string, elapsed, audio, source int64, chars int) {
		t.Helper()
		_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms)
		VALUES($1,$2,$3,'{}',$4,$5,$6,$7)`, job, ordinal, phase, elapsed, audio, chars, source)
		if err != nil {
			t.Fatal(err)
		}
	}
	addUnit(cold.ID, 0, "synthesize", 48000, 2000, 2000, 8)
	addUnit(cold.ID, 0, "align", 10000, 2000, 2000, 8)
	partial := get()
	if partial.PreparedPassages != 1 || partial.Estimate == nil || *partial.Estimate != 60 || partial.EstimateScope != "synthesis" {
		t.Fatalf("unexpected partial ETA: %+v", partial)
	}
	// Other voice / quality runtimes must not make a full estimate available.
	addHistory := func(voice, quality string, elapsed int64) string {
		t.Helper()
		history := id()
		historyProject := Project{ID: id(), Title: "Projet de mesure", Stage: "ready", Version: 1, Generation: 1}
		if err := s.Create(ctx, owner, historyProject); err != nil {
			t.Fatal(err)
		}
		_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_jobs(id,project_id,owner_id,original_job,source_version,generation,voice_id,quality,recipe,input,state)
			SELECT $2,$5,owner_id,original_job,source_version,generation,$3,$4,recipe,input,'succeeded' FROM dubbing_jobs WHERE id=$1`, cold.ID, history, voice, quality, historyProject.ID)
		if err != nil {
			t.Fatal(err)
		}
		addUnit(history, 2, "assemble", elapsed, 0, 10000, 0)
		return history
	}
	_ = addHistory("1770", "high", 50000)
	if result := get(); result.EstimateScope != "synthesis" {
		t.Fatalf("unrelated chrono included: %+v", result)
	}
	_ = addHistory("4482", "low", 50000)
	complete := get()
	if complete.Estimate == nil || *complete.Estimate != 180 || complete.EstimateScope != "" {
		t.Fatalf("unexpected full ETA: %+v", complete)
	}
	addUnit(cold.ID, 1, "synthesize", 60000, 2500, 2000, 10)
	addUnit(cold.ID, 1, "align", 10000, 2500, 2000, 10)
	assembly := get()
	if assembly.PreparedPassages != 2 || assembly.Estimate == nil || *assembly.Estimate != 60 || assembly.EstimateScope != "" {
		t.Fatalf("completed work counted in the remaining duration: %+v", assembly)
	}
}

func TestFailedDubbingRetryPreservesOriginalAndPreviousAttempt(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	owner, p := fixture(t, s)
	other, _ := fixture(t, s)
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	token, csrf := sessionFor(t, s, owner)
	otherToken, otherCSRF := sessionFor(t, s, other)
	var original, failed string
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "UPDATE jobs SET state='succeeded' WHERE project_id=$1 RETURNING id", q.ID).Scan(&original); err != nil {
			return err
		}
		if err := enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "UPDATE dubbing_jobs SET state='failed' WHERE project_id=$1 RETURNING id", q.ID).Scan(&failed)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms)
VALUES($1,0,'synthesize','{}',5000,1700,8,2000)`, failed); err != nil {
		t.Fatal(err)
	}
	// Replay the migration over the populated legacy schema. The failed job
	// and its checkpoints must be retained and usable after the upgrade.
	if _, err = s.DB.Exec(ctx, `
DROP INDEX dubbing_current_attempt;
ALTER TABLE dubbing_jobs DROP COLUMN retry_of;
ALTER TABLE dubbing_jobs ADD CONSTRAINT dubbing_jobs_project_id_source_version_generation_voice_id__key
	UNIQUE(project_id,source_version,generation,voice_id,quality);
DELETE FROM schema_migrations WHERE name='029_dubbing_retry.sql';
`); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	listPath := "/api/projects/" + p.ID + "/doublages"
	code, body := call(t, server, token, csrf, "GET", listPath, nil)
	var listed []DubbingJob
	if err := json.Unmarshal(body, &listed); code != 200 || err != nil || len(listed) != 1 || !listed[0].RetryAvailable {
		t.Fatal("retry option missing", code, string(body), err)
	}
	path := listPath + "/" + failed + "/retry"
	if code, _ := call(t, server, otherToken, otherCSRF, "POST", path, nil); code != 404 {
		t.Fatal("cross-owner retry", code)
	}
	retry := func(path string) string {
		t.Helper()
		code, body := call(t, server, token, csrf, "POST", path, nil)
		var result map[string]string
		if err := json.Unmarshal(body, &result); code != 200 || err != nil || result["job_id"] == "" {
			t.Fatal(code, string(body), err)
		}
		return result["job_id"]
	}
	next := retry(path)
	if next == failed || retry(path) != next {
		t.Fatal("retry was not idempotent", failed, next)
	}
	if _, err = s.DB.Exec(ctx, "UPDATE dubbing_jobs SET state='failed' WHERE id=$1", next); err != nil {
		t.Fatal(err)
	}
	if replay := retry(path); replay != next {
		t.Fatal("an old request queued a third attempt", replay)
	}
	third := retry(listPath + "/" + next + "/retry")
	if third == next || third == failed {
		t.Fatal("latest attempt could not be retried", third)
	}
	var originals, attempts, oldUnits, newUnits int
	err = s.DB.QueryRow(ctx, `SELECT
(SELECT count(*) FROM jobs WHERE project_id=$1 AND id=$2 AND state='succeeded'),
(SELECT count(*) FROM dubbing_jobs WHERE project_id=$1 AND original_job=$2),
(SELECT count(*) FROM dubbing_units WHERE job_id=$3),
(SELECT count(*) FROM dubbing_units WHERE job_id IN ($4,$5))`, p.ID, original, failed, next, third).Scan(&originals, &attempts, &oldUnits, &newUnits)
	if err != nil || originals != 1 || attempts != 3 || oldUnits != 1 || newUnits != 0 {
		t.Fatal(originals, attempts, oldUnits, newUnits, err)
	}
	if _, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil }); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(t, server, token, csrf, "POST", path, nil); code != 409 {
		t.Fatal("stale text retried", code)
	}
}
