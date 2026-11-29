package studio

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeDubbingStore struct {
	mu        sync.Mutex
	beats     int
	failAfter int
	recordErr error
	recorded  bool
}

func (s *fakeDubbingStore) HeartbeatDubbing(_ context.Context, _ DubbingWork) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beats++
	return s.failAfter == 0 || s.beats < s.failAfter
}
func (s *fakeDubbingStore) RecordDubbingUnit(_ context.Context, _ DubbingWork, _ DubbingCheckpoint, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recordErr != nil {
		return s.recordErr
	}
	s.recorded = true
	return nil
}

type fakeDubbingResult struct {
	store        *fakeDubbingStore
	acknowledged bool
}

func (u *fakeDubbingResult) Checkpoint() DubbingCheckpoint { return DubbingCheckpoint{} }
func (u *fakeDubbingResult) Acknowledge(context.Context) error {
	u.store.mu.Lock()
	defer u.store.mu.Unlock()
	if !u.store.recorded {
		return errors.New("ACK avant checkpoint")
	}
	u.acknowledged = true
	return nil
}

type fakeDubbingExecutor struct {
	result *fakeDubbingResult
	wait   bool
}

type fakeDirectResult struct {
	committed    bool
	acknowledged bool
	commitErr    error
}

func (u *fakeDirectResult) Checkpoint() DubbingCheckpoint { return DubbingCheckpoint{} }
func (u *fakeDirectResult) CommitDirect(context.Context, DubbingWork, time.Duration) error {
	if u.commitErr != nil {
		return u.commitErr
	}
	u.committed = true
	return nil
}
func (u *fakeDirectResult) Acknowledge(context.Context) error {
	if !u.committed {
		return errors.New("ACK avant commit")
	}
	u.acknowledged = true
	return nil
}

type fakeDirectExecutor struct{ unit *fakeDirectResult }

func (e fakeDirectExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return e.unit, nil
}

func TestDirectRunnerAcknowledgesOnlyAfterCommit(t *testing.T) {
	w := DubbingWork{Recipe: directDubbingRecipe, Phase: "assemble"}
	store := &fakeDubbingStore{}
	bad := &fakeDirectResult{commitErr: errors.New("stale")}
	if err := runDubbingUnit(context.Background(), store, fakeDirectExecutor{bad}, w, time.Second); err == nil || bad.acknowledged {
		t.Fatal("stale output acknowledged")
	}
	good := &fakeDirectResult{}
	if err := runDubbingUnit(context.Background(), store, fakeDirectExecutor{good}, w, time.Second); err != nil || !good.acknowledged || store.recorded {
		t.Fatal("direct commit ordering", err)
	}
}

func (e fakeDubbingExecutor) Prepare(ctx context.Context, _ DubbingWork) (PreparedDubbingUnit, error) {
	if e.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return e.result, nil
}
func TestDubbingRunnerRecordsBeforeAcknowledgement(t *testing.T) {
	s := &fakeDubbingStore{}
	r := &fakeDubbingResult{store: s}
	if err := runDubbingUnit(context.Background(), s, fakeDubbingExecutor{result: r}, DubbingWork{}, time.Second); err != nil || !r.acknowledged {
		t.Fatalf("result: %v", err)
	}
}
func TestDubbingRunnerDoesNotAcknowledgeRejectedCheckpoint(t *testing.T) {
	s := &fakeDubbingStore{recordErr: errors.New("stale")}
	r := &fakeDubbingResult{store: s}
	if err := runDubbingUnit(context.Background(), s, fakeDubbingExecutor{result: r}, DubbingWork{}, time.Second); err == nil || r.acknowledged {
		t.Fatal("checkpoint périmé acquitté")
	}
}
func TestDubbingRunnerCancelsOnLostLease(t *testing.T) {
	s := &fakeDubbingStore{failAfter: 2}
	err := runDubbingUnit(context.Background(), s, fakeDubbingExecutor{wait: true}, DubbingWork{}, time.Millisecond)
	if !errors.Is(err, errDubbingLeaseLost) || s.recorded {
		t.Fatalf("unexpected result: %v", err)
	}
}
func TestDubbingRunnerHonoursCancellation(t *testing.T) {
	s := &fakeDubbingStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := runDubbingUnit(ctx, s, fakeDubbingExecutor{wait: true}, DubbingWork{}, time.Second)
	if !errors.Is(err, context.Canceled) || s.recorded {
		t.Fatalf("unexpected result: %v", err)
	}
}

func TestDubbingRunnerStopsAtVideoDeadline(t *testing.T) {
	s := &fakeDubbingStore{}
	started := time.Now().Add(-dubbingDurationLimit + 25*time.Millisecond)
	work := DubbingWork{StartedAt: &started}
	err := runDubbingUnit(context.Background(), s, fakeDubbingExecutor{wait: true}, work, time.Second)
	if !errors.Is(err, context.DeadlineExceeded) || s.recorded {
		t.Fatalf("expired work could continue: %v", err)
	}
}

func TestDubbingLongSentenceSplitsAtKnownSegments(t *testing.T) {
	segments := []Segment{{ID: "a", Start: 0, End: 30000, Arabic: "أ", French: "Une longue phrase"}, {ID: "b", Start: 30000, End: 60000, Arabic: "ب", French: "qui continue"}, {ID: "c", Start: 60000, End: 90000, Arabic: "ج", French: "jusqu'à la fin."}}
	groups, err := dubbingParagraphs(segments)
	if err != nil || len(groups) != 2 || groups[0].End != 60000 || groups[1].Start != 60000 || len(groups[0].IDs) != 2 || groups[1].IDs[0] != "c" {
		t.Fatalf("groups=%+v error=%v", groups, err)
	}
	segments[0].End = 60001
	segments = segments[:1]
	if _, err = dubbingParagraphs(segments); err == nil {
		t.Fatal("un segment individuel trop long doit être refusé")
	}
}

type routingExecutor struct{ count int }

func (r *routingExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	r.count++
	return nil, nil
}
func TestDubbingExecutorRouterRoutesOnlyKnownPhases(t *testing.T) {
	model, media := &routingExecutor{}, &routingExecutor{}
	router := DubbingExecutorRouter{Models: model, Media: media}
	for _, phase := range []string{"synthesize", "align", "extract", "render", "assemble"} {
		if _, err := router.Prepare(context.Background(), DubbingWork{Phase: phase}); err != nil {
			t.Fatal(err)
		}
	}
	if model.count != 2 || media.count != 3 {
		t.Fatal("mauvais exécuteur", model.count, media.count)
	}
	if _, err := router.Prepare(context.Background(), DubbingWork{Phase: "other"}); err == nil {
		t.Fatal("phase inconnue acceptée")
	}
}
