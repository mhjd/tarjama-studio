package studio

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestPinnedDirectRequestIsFencedAndRequiresAllVoiceCheckpoints(t *testing.T) {
	s, owner, p, _, pins := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	renderer := &pinFixtureRenderer{}
	unit, err := (PinnedDubbingExecutor{Pins: pins, Renderer: renderer}).Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	pin := renderer.key
	assemble := w
	assemble.Phase = "assemble"
	assemble.Ordinal = len(w.Paragraphs)
	if _, err = s.preparePinnedDirectRequest(ctx, assemble, pin); !errors.Is(err, ErrConflict) {
		t.Fatal("incomplete voice accepted", err)
	}
	cp := unit.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cp = DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin}
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if w.Phase != "assemble" || w.Ordinal != len(w.Paragraphs) {
		t.Fatal("direct recipe did not advance to final render")
	}
	request, err := s.preparePinnedDirectRequest(ctx, w, pin)
	if err != nil {
		t.Fatal(err)
	}
	if request.PinID != pin || request.PinSHA256 != strings.Repeat("a", 64) || request.Profile != directDubbingProfile || len(request.Params) != 0 {
		t.Fatal("wrong broker request")
	}
	raw, err := json.Marshal(request)
	if err != nil || strings.Contains(string(raw), "source.mp4") {
		t.Fatal("path leaked", err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = "changed.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.preparePinnedDirectRequest(ctx, w, pin); !errors.Is(err, ErrConflict) {
		t.Fatal("changed source accepted", err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = "synthetic.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='replacement' WHERE id=$1`, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.preparePinnedDirectRequest(ctx, w, pin); !errors.Is(err, ErrConflict) {
		t.Fatal("stale lease accepted", err)
	}
	if err = pins.RequestRetirement(ctx, pin); err != nil {
		t.Fatal(err)
	}
	if _, err = pins.Advance(ctx, pin); err != nil {
		t.Fatal(err)
	}
}
