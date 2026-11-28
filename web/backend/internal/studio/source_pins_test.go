package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pinFake struct {
	t                                             *testing.T
	mu                                            sync.Mutex
	entries                                       map[string]sourcePinReceipt
	states                                        map[string]string
	requests                                      map[string]sourcePinRequest
	failCreate, failCommit, failRetire, failAbort bool
	nonFinalAbort                                 bool
	afterCreate                                   func()
	server                                        *httptest.Server
}

func newPinFake(t *testing.T) (*pinFake, *IsolatedClient) {
	b := &pinFake{t: t, entries: map[string]sourcePinReceipt{}, states: map[string]string{}, requests: map[string]sourcePinRequest{}}
	b.server = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.server.Close)
	return b, &IsolatedClient{URL: b.server.URL, Token: "synthetic", HTTP: b.server.Client()}
}
func (b *pinFake) serve(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if r.URL.Path == "/v1/pins" && r.Method == "POST" {
		var req sourcePinRequest
		if json.NewDecoder(r.Body).Decode(&req) != nil || !validPinRequest(req) {
			http.Error(w, "bad", 400)
			return
		}
		if b.states[req.Key] == "aborted" || b.states[req.Key] == "retired" {
			http.Error(w, "conflict", 409)
			return
		}
		if old, ok := b.requests[req.Key]; ok && old != req {
			http.Error(w, "conflict", 409)
			return
		}
		if _, ok := b.entries[req.Key]; !ok {
			b.requests[req.Key] = req
			b.entries[req.Key] = sourcePinReceipt{ID: req.Key, Owner: req.Owner, Project: req.Project, Media: req.Media, Generation: req.Generation, Size: 123, SHA256: strings.Repeat("a", 64)}
			b.states[req.Key] = "ready"
			if b.afterCreate != nil {
				b.afterCreate()
				b.afterCreate = nil
			}
		}
		if b.failCreate {
			b.failCreate = false
			http.Error(w, "lost", 503)
			return
		}
		jsonOut(w, b.entries[req.Key])
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/pins/"), "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	if b.states[parts[0]] == "" && parts[1] != "abort" {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "commit":
		b.states[parts[0]] = "committed"
		if b.failCommit {
			b.failCommit = false
			http.Error(w, "lost", 503)
			return
		}
	case "abort":
		if b.nonFinalAbort {
			b.nonFinalAbort = false
			w.WriteHeader(http.StatusAccepted)
			return
		}
		b.states[parts[0]] = "aborted"
		if b.failAbort {
			b.failAbort = false
			http.Error(w, "lost", 503)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	case "retire":
		b.states[parts[0]] = "retired"
		if b.failRetire {
			b.failRetire = false
			http.Error(w, "lost", 503)
			return
		}
	default:
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func pinFixture(t *testing.T) (*Store, string, Project, *pinFake, *SourcePinCoordinator) {
	t.Helper()
	s := testStore(t)
	owner, p := fixture(t, s)
	_, err := s.Mutate(context.Background(), owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = "synthetic.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	b, client := newPinFake(t)
	return s, owner, p, b, &SourcePinCoordinator{Store: s, Client: client}
}
func pinState(t *testing.T, s *Store, key string) string {
	t.Helper()
	var state string
	if err := s.DB.QueryRow(context.Background(), `SELECT state FROM source_pin_operations WHERE key=$1`, key).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}
func TestSourcePinBackfillRecoversLostCreateCommitAndRetire(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	b.failCreate, b.failCommit, b.failRetire = true, true, true
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Advance(ctx, key); err == nil || pinState(t, s, key) != "requested" {
		t.Fatal("lost create was not durable", err)
	}
	if _, err = c.Advance(ctx, key); err == nil || pinState(t, s, key) != "bound" {
		t.Fatal("binding not durable before commit", err)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || !currentMediaIdentity(got) || got.MediaIdentity.SHA256 != strings.Repeat("a", 64) {
		t.Fatal("identity not bound", err)
	}
	if _, err = c.Advance(ctx, key); err == nil || pinState(t, s, key) != "retire_requested" {
		t.Fatal("retirement not durable", err)
	}
	if err = c.ReconcilePending(ctx); err != nil {
		t.Fatal(err)
	}
	if pinState(t, s, key) != "retired" || b.states[key] != "retired" {
		t.Fatal("recovery failed")
	}
	if len(b.entries) != 1 {
		t.Fatal("duplicate private copies")
	}
}
func TestSourcePinRejectsProjectChangeAndMismatchedIdentity(t *testing.T) {
	t.Run("project changed", func(t *testing.T) {
		s, owner, p, b, c := pinFixture(t)
		ctx := context.Background()
		b.afterCreate = func() {
			_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Generation++; q.Media = "other.mp4"; return nil })
			if err != nil {
				t.Error(err)
			}
		}
		key, err := c.BeginBackfill(ctx, owner, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		state, err := c.Advance(ctx, key)
		if err != nil || state != "aborted" || b.states[key] != "aborted" {
			t.Fatal(state, err)
		}
		got, _ := s.Get(ctx, owner, p.ID)
		if got.MediaIdentity != nil {
			t.Fatal("stale identity bound")
		}
	})
	t.Run("wrong broker hash", func(t *testing.T) {
		s, owner, p, b, c := pinFixture(t)
		ctx := context.Background()
		_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
			q.MediaIdentity = &MediaIdentity{Name: q.Media, Generation: q.Generation, Size: 123, SHA256: strings.Repeat("b", 64)}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		key, err := c.BeginBackfill(ctx, owner, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		state, err := c.Advance(ctx, key)
		if err != nil || state != "aborted" || b.states[key] != "aborted" {
			t.Fatal(state, err)
		}
		got, _ := s.Get(ctx, owner, p.ID)
		if got.MediaIdentity.SHA256 != strings.Repeat("b", 64) {
			t.Fatal("original identity changed")
		}
	})
}
func TestSourcePinRefusesForeignOwnerOrInvalidMedia(t *testing.T) {
	s, owner, p, _, c := pinFixture(t)
	ctx := context.Background()
	if _, err := c.BeginBackfill(ctx, id(), p.ID); !errors.Is(err, ErrMissing) {
		t.Fatal("wrong owner", err)
	}
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = "../other.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.BeginBackfill(ctx, owner, p.ID); !errors.Is(err, ErrConflict) {
		t.Fatal("path accepted", err)
	}
}
func TestSourcePinRetirementRequiresPriorCommit(t *testing.T) {
	s, owner, p, _, c := pinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.RequestRetirement(ctx, key); !errors.Is(err, ErrConflict) {
		t.Fatal("retired before commit", err)
	}
	if pinState(t, s, key) != "requested" {
		t.Fatal("unexpected state")
	}
}

type pinFixtureRenderer struct {
	calls int
	key   string
}

func (r *pinFixtureRenderer) PreparePinned(_ context.Context, _ DubbingWork, key string) (PreparedDubbingUnit, error) {
	r.calls++
	r.key = key
	return &fakeDubbingResult{store: &fakeDubbingStore{}}, nil
}
func pinDubbingWork(t *testing.T, s *Store, owner string, p Project) DubbingWork {
	t.Helper()
	ctx := context.Background()
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour."}}
		q.Duration = 4000
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		var original string
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		return enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low")
	})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return w
}
func TestSourcePinDubbingExecutorAndLeaseLoss(t *testing.T) {
	for _, loseLease := range []bool{false, true} {
		t.Run(map[bool]string{false: "renderer receives committed pin", true: "lost lease aborts"}[loseLease], func(t *testing.T) {
			s, owner, p, b, c := pinFixture(t)
			ctx := context.Background()
			work := pinDubbingWork(t, s, owner, p)
			if loseLease {
				b.afterCreate = func() {
					_, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='replacement' WHERE id=$1`, work.ID)
					if err != nil {
						t.Error(err)
					}
				}
			}
			renderer := &pinFixtureRenderer{}
			_, err := (PinnedDubbingExecutor{Pins: c, Renderer: renderer}).Prepare(ctx, work)
			if loseLease {
				if !errors.Is(err, ErrConflict) || renderer.calls != 0 {
					t.Fatal("stale lease accepted", err)
				}
				var state string
				if e := s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE job_id=$1`, work.ID).Scan(&state); e != nil || state != "aborted" {
					t.Fatal(state, e)
				}
				return
			}
			if err != nil || renderer.calls != 1 || !pinIDPattern.MatchString(renderer.key) || pinState(t, s, renderer.key) != "committed" {
				t.Fatal(renderer, err)
			}
			if err = c.RequestRetirement(ctx, renderer.key); err != nil {
				t.Fatal(err)
			}
			state, err := c.Advance(ctx, renderer.key)
			if err != nil || state != "retired" {
				t.Fatal(state, err)
			}
		})
	}
}

func TestPinnedDubbingModelReusesSourceAcrossPhases(t *testing.T) {
	ctx := context.Background()
	s, owner, p, fake, pins := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	executor := pinnedDubbingModels{Pins: pins, Models: restartWorkerExecutor{}}
	unit, err := executor.Prepare(ctx, w)
	if err != nil || unit == nil || unit.Checkpoint().SourcePinID == "" {
		t.Fatal("first pinned model unit", err)
	}
	key := unit.Checkpoint().SourcePinID
	if err = s.RecordDubbingUnit(ctx, w, unit.Checkpoint(), time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil || w.Phase != "align" {
		t.Fatal("align phase", err)
	}
	unit, err = executor.Prepare(ctx, w)
	if err != nil || unit.Checkpoint().SourcePinID != key || len(fake.entries) != 1 {
		t.Fatal("source pin was not reused", err)
	}
}

func TestCompletedDubbingRetiresPinOnlyAfterPublicationAck(t *testing.T) {
	ctx := context.Background()
	s, owner, p, fake, pins := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	key, err := pins.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if state, e := pins.Advance(ctx, key); e != nil || state != "committed" {
		t.Fatal("pin", state, e)
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='succeeded' WHERE id=$1`, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state) VALUES($1,'render','remote',$2,$3,$4,$5,$6,'lease',$7,'source','voice',1,'subs',1,'manifest','{}','output',1,1,1,'committed')`, id(), owner, p.ID, w.ID, w.Version, w.Generation, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = pins.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "committed" {
		t.Fatal("pin retired before ack", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_publications SET acknowledged=true WHERE dubbing_job_id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = pins.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "retired" || fake.states[key] != "retired" {
		t.Fatal("completed pin not retired", err)
	}
}

type candidateRuntimeRenderer struct{ store *Store }
type candidateRuntimeUnit struct{ store *Store }

func (r candidateRuntimeRenderer) PreparePinned(_ context.Context, _ DubbingWork, _ string) (PreparedDubbingUnit, error) {
	return candidateRuntimeUnit{r.store}, nil
}
func (u candidateRuntimeUnit) Checkpoint() DubbingCheckpoint {
	return DubbingCheckpoint{ArtifactSHA256: strings.Repeat("a", 64)}
}
func (u candidateRuntimeUnit) Acknowledge(context.Context) error { return nil }
func (u candidateRuntimeUnit) CommitDirect(ctx context.Context, w DubbingWork, _ time.Duration) error {
	tag, err := u.store.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='succeeded',lease='',lease_until=NULL WHERE id=$1 AND lease=$2 AND state='running' AND lease_until>now()`, w.ID, w.Lease)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func TestDubbingRuntimeSchedulesPinnedPhases(t *testing.T) {
	ctx := context.Background()
	s, owner, p, fake, pins := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2,lease_until=now()-interval '1 second' WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Pins: pins, Executor: DubbingExecutorRouter{Models: pinnedDubbingModels{Pins: pins, Models: restartWorkerExecutor{}}, Media: PinnedDubbingExecutor{Pins: pins, Renderer: candidateRuntimeRenderer{s}}}, Heartbeat: time.Second}
	for i := 0; i < 3; i++ {
		worked, err := worker.Once(ctx)
		if err != nil || !worked {
			t.Fatalf("phase %d: %v", i, err)
		}
	}
	var state string
	if err := s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal("worker did not finish", state, err)
	}
	var count, distinctPins int
	if err := s.DB.QueryRow(ctx, `SELECT count(*),count(DISTINCT checkpoint->>'source_pin_id') FROM dubbing_units WHERE job_id=$1`, w.ID).Scan(&count, &distinctPins); err != nil || count != 2 || distinctPins != 1 || len(fake.entries) != 1 {
		t.Fatal("phase pins differ", count, distinctPins, err)
	}
}

func TestSourcePinCrashHelper(t *testing.T) {
	if os.Getenv("TARJAMA_PIN_CRASH_HELPER") != "1" {
		return
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = os.Getenv("TARJAMA_PIN_TEST_SCHEMA")
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	client := &IsolatedClient{URL: os.Getenv("TARJAMA_PIN_TEST_SERVER"), Token: "synthetic", HTTP: &http.Client{Timeout: 20 * time.Second}}
	if os.Getenv("TARJAMA_PIN_LIVE") == "1" {
		client = livePinClient(t)
		client.HTTP.Transport = &pinDropTransport{base: client.HTTP.Transport, kill: os.Getenv("TARJAMA_PIN_KILL_ABORT") != "1", killAbort: os.Getenv("TARJAMA_PIN_KILL_ABORT") == "1"}
	}
	c := SourcePinCoordinator{Store: &Store{DB: pool}, Client: client}
	_, _ = c.Advance(context.Background(), os.Getenv("TARJAMA_PIN_TEST_KEY"))
}
func TestSourcePinSIGKILLAfterRemoteCreationRecovers(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	created, release := make(chan struct{}), make(chan struct{})
	b.afterCreate = func() { close(created); <-release }
	cmd := exec.Command(os.Args[0], "-test.run=^TestSourcePinCrashHelper$")
	cmd.Env = append(os.Environ(), "TARJAMA_PIN_CRASH_HELPER=1", "TARJAMA_PIN_TEST_SCHEMA="+s.DB.Config().ConnConfig.RuntimeParams["search_path"], "TARJAMA_PIN_TEST_SERVER="+b.server.URL, "TARJAMA_PIN_TEST_KEY="+key)
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-created:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		close(release)
		_ = cmd.Wait()
		t.Fatal("helper did not reach broker")
	}
	if err = cmd.Process.Kill(); err != nil {
		close(release)
		t.Fatal(err)
	}
	_ = cmd.Wait()
	close(release)
	if pinState(t, s, key) != "requested" {
		t.Fatal("request was not durable")
	}
	if err = c.ReconcilePending(ctx); err != nil {
		t.Fatal(err)
	}
	if pinState(t, s, key) != "retired" {
		t.Fatal("recovery did not complete")
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || !currentMediaIdentity(got) {
		t.Fatal("identity not recovered", err)
	}
}

func TestSourcePinConcurrentAdvanceSerialized(t *testing.T) {
	_, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	b.afterCreate = func() { close(started); <-release }
	finished := make(chan error, 1)
	go func() { _, e := c.Advance(ctx, key); finished <- e }()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("broker did not start")
	}
	_, err = c.Advance(ctx, key)
	if !errors.Is(err, ErrConflict) {
		close(release)
		t.Fatal("concurrent reconciler admitted", err)
	}
	close(release)
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestSourcePinWorkerReconcilesBackfillBeforeClaimingWork(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	b.failCreate = true
	if _, err = c.Advance(ctx, key); err == nil {
		t.Fatal("expected lost response")
	}
	worker := DubbingWorker{Store: s, Pins: c, Executor: fakeDubbingExecutor{}}
	worked, err := worker.Once(ctx)
	if err != nil || worked || pinState(t, s, key) != "retired" {
		t.Fatal("worker did not reconcile before claiming", worked, err)
	}
}

func TestSourcePinFailedReconcileDoesNotBlockOtherProjects(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	owner2, p2 := fixture(t, s)
	_, err := s.Mutate(ctx, owner2, p2.ID, func(q *Project, _ pgx.Tx) error { q.Media = "second.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.BeginBackfill(ctx, owner2, p2.ID)
	if err != nil {
		t.Fatal(err)
	}
	b.failCreate = true
	if err = c.ReconcilePending(ctx); err == nil {
		t.Fatal("failure not reported")
	}
	if pinState(t, s, first) != "requested" || pinState(t, s, second) != "retired" {
		t.Fatal("other project not processed")
	}
	var due bool
	if err = s.DB.QueryRow(ctx, `SELECT next_attempt_at<=now() FROM source_pin_operations WHERE key=$1`, first).Scan(&due); err != nil || due {
		t.Fatal("retry not delayed", err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET next_attempt_at=now()-interval '1 second' WHERE key=$1`, first)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ReconcilePending(ctx); err != nil || pinState(t, s, first) != "retired" {
		t.Fatal("retry did not complete", err)
	}
}

func TestSourcePinDeletedProjectCleansUpAfterLostAbort(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	b.failAbort = true
	b.afterCreate = func() {
		if _, err := s.DB.Exec(ctx, `DELETE FROM projects WHERE id=$1 AND owner_id=$2`, p.ID, owner); err != nil {
			t.Error(err)
		}
	}
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Advance(ctx, key); err == nil || pinState(t, s, key) != "abort_requested" {
		t.Fatal("abort intent not persisted", err)
	}
	if err = c.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "aborted" {
		t.Fatal("abort cleanup not recovered", err)
	}
}

func TestSourcePinCheckpointRejectsMediaChangedWithoutGenerationChange(t *testing.T) {
	s, owner, p, _, c := pinFixture(t)
	ctx := context.Background()
	work := pinDubbingWork(t, s, owner, p)
	renderer := &pinFixtureRenderer{}
	unit, err := (PinnedDubbingExecutor{Pins: c, Renderer: renderer}).Prepare(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	cp := unit.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = "replacement.mp4"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, work, cp, time.Second); !errors.Is(err, ErrConflict) {
		t.Fatal("stale source checkpoint accepted", err)
	}
	var count int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, work.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("stale checkpoint persisted", err)
	}
	if err = c.RequestRetirement(ctx, renderer.key); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Advance(ctx, renderer.key); err != nil {
		t.Fatal(err)
	}
}

func TestSourcePinExplicitAbortPersistsBeforeRemoteCleanup(t *testing.T) {
	s, owner, p, b, c := pinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	b.failCreate = true
	if _, err = c.Advance(ctx, key); err == nil {
		t.Fatal("expected interrupted creation")
	}
	if err = c.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	if pinState(t, s, key) != "abort_requested" {
		t.Fatal("abort was not persisted")
	}
	if err = c.ReconcilePending(ctx); err != nil {
		t.Fatal(err)
	}
	if pinState(t, s, key) != "aborted" || b.states[key] != "aborted" {
		t.Fatal("remote pin not aborted")
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.MediaIdentity != nil {
		t.Fatal("canceled backfill changed project", err)
	}
}

func TestSourcePinStaleUnsentRequestCreatesAbortTombstone(t *testing.T) {
	s, owner, p, broker, coordinator := pinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Generation++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	state, err := coordinator.Advance(ctx, key)
	if err != nil || state != "aborted" || broker.states[key] != "aborted" {
		t.Fatalf("abort tombstone: %s %v", state, err)
	}
	if _, created := broker.requests[key]; created {
		t.Fatal("stale source was unnecessarily copied")
	}
	if err = coordinator.Client.json(ctx, "POST", "/v1/pins", op.sourcePinRequest, nil); err == nil {
		t.Fatal("late creation accepted")
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.MediaIdentity != nil {
		t.Fatal("stale identity bound", err)
	}
}

func TestSourcePinLostPreventiveAbortIsReplayed(t *testing.T) {
	s, owner, p, broker, coordinator := pinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = coordinator.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	broker.failAbort = true
	if _, err = coordinator.Advance(ctx, key); err == nil || pinState(t, s, key) != "abort_requested" {
		t.Fatal("lost abort not preserved", err)
	}
	if err = coordinator.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "aborted" {
		t.Fatal("abort not replayed", err)
	}
}

func TestSourcePinAbortRequiresHTTP200(t *testing.T) {
	s, owner, p, broker, coordinator := pinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = coordinator.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	broker.nonFinalAbort = true
	if _, err = coordinator.Advance(ctx, key); err == nil || pinState(t, s, key) != "abort_requested" {
		t.Fatal("nonfinal 202 treated as successful abort", err)
	}
	if err = coordinator.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "aborted" {
		t.Fatal("confirmed abort not replayed", err)
	}
}
