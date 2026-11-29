package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type admissionWaitExecutor struct{}

func (admissionWaitExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return nil, brokerError(503)
}

func TestDubbingMemoryCrashAfterAckHelper(t *testing.T) {
	dsn := os.Getenv("TARJAMA_AUTO_CRASH_DSN")
	if dsn == "" {
		t.Skip("private crash child only")
	}
	s, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	c := &IsolatedClient{URL: os.Getenv("TARJAMA_AUTO_CRASH_BROKER"), Token: "synthetic", HTTP: http.DefaultClient}
	if err = s.reconcileDubbingMemory(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	t.Fatal("child should have been killed after ACK")
}

func TestDubbingMemoryWaitPostgres(t *testing.T) {
	for _, reason := range []string{"memory_below_threshold", "capacity_wait_timeout"} {
		t.Run(reason, func(t *testing.T) { testDubbingMemoryWaitPostgres(t, reason) })
	}
}
func testDubbingMemoryWaitPostgres(t *testing.T, reason string) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	sha := strings.Repeat("a", 64)
	media := id() + ".mp4"
	var original string
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, SHA256: sha, Size: 100, Generation: q.Generation}
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2000, Arabic: "نص", French: "Bonjour.", Version: 1}, {ID: "two", Start: 4000, End: 6000, Arabic: "نص", French: "Salut.", Version: 1}}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe)
	})
	if err != nil {
		t.Fatal(err)
	}
	var job string
	if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT $1,0,phase,'{"acknowledged":true,"artifact_sha256":"preserved"}'::jsonb,1,1,1,1 FROM (VALUES('synthesize'),('align')) x(phase)`, job); err != nil {
		t.Fatal(err)
	}
	var checkpointHash string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(phase||checkpoint::text,',' ORDER BY phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&checkpointHash); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET created_at=now()-interval '48 hours' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	worker := &DubbingWorker{Store: s, Executor: admissionWaitExecutor{}}
	if worked, err := worker.Once(ctx); err != nil || !worked {
		t.Fatalf("worker admission: %v %v", worked, err)
	}
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("503 backoff ignored")
	}
	var queueState string
	var queuedWithoutStarting bool
	if err = s.DB.QueryRow(ctx, `SELECT state,started_at IS NULL FROM dubbing_jobs WHERE id=$1`, job).Scan(&queueState, &queuedWithoutStarting); err != nil || queueState != "queued" || !queuedWithoutStarting {
		t.Fatalf("initial wait consumed the deadline: %s %t %v", queueState, queuedWithoutStarting, err)
	}

	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	key, err := dubbingOperationKey(work)
	if err != nil {
		t.Fatal(err)
	}
	remote, pin := id(), id()
	_, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,'retired',100,$8)`, pin, owner, p.ID, media, p.Generation, p.Version, work.ID, sha)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,1,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, key, work.ID, owner, p.ID, remote)
	if err != nil {
		t.Fatal(err)
	}
	terminal := dubbingRetryTerminal(reason)
	status := terminal
	cause := "client_request"
	ack := 0
	loseAckResponse := true
	var crashChild *exec.Cmd
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			ack++
			status = "acknowledged"
			if crashChild != nil {
				_ = crashChild.Process.Kill()
				w.WriteHeader(200)
				return
			}
			if loseAckResponse {
				loseAckResponse = false
				http.Error(w, "lost response", 503)
				return
			}
			w.WriteHeader(200)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": status, "final_state": terminal, "error": cause, "outputs": map[string]any{}})
	}))
	defer broker.Close()
	client := &IsolatedClient{URL: broker.URL, Token: "synthetic", HTTP: broker.Client()}
	if err = s.waitForDubbingMemory(ctx, work, &dubbingMemoryStop{key: key, remote: remote, reason: reason}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("claimed before reconciliation")
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil || ack != 0 {
		t.Fatal("non-memory cancellation accepted")
	}
	_, _, otherJob := enqueueSyntheticDubbing(t, s)
	executor := &observingAdmissionExecutor{}
	worker.Broker, worker.Executor = client, executor
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	if worked, e := worker.Once(ctx); e != nil || !worked || executor.seen != otherJob {
		t.Fatalf("invalid receipt blocked another job: %v %v %s", worked, e, executor.seen)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	cause = reason
	if terminal == "cancelled" {
		status = "failed"
	} else {
		status = "cancelled"
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil || ack != 0 {
		t.Fatal("mismatched terminal state accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	status = terminal
	if reason == "capacity_wait_timeout" {
		var schema string
		if err = s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
			t.Fatal(err)
		}
		dsn, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
		if e != nil {
			t.Fatal(e)
		}
		q := dsn.Query()
		q.Set("search_path", schema)
		dsn.RawQuery = q.Encode()
		crashChild = exec.Command(os.Args[0], "-test.run=^TestDubbingMemoryCrashAfterAckHelper$")
		crashChild.Env = append(os.Environ(), "TARJAMA_AUTO_CRASH_DSN="+dsn.String(), "TARJAMA_AUTO_CRASH_BROKER="+broker.URL)
		if err = crashChild.Start(); err != nil {
			t.Fatal(err)
		}
		if err = crashChild.Wait(); err == nil {
			t.Fatal("child did not die")
		}
		crashChild = nil
		loseAckResponse = false
		if status != "acknowledged" {
			t.Fatal("ACK was not observed before crash")
		}
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	if reason == "memory_below_threshold" {
		if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	var retries, units int
	var retired bool
	var retryPin, retryReason string
	err = s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_memory_retries WHERE job_id=$1),(SELECT count(*) FROM dubbing_units WHERE job_id=$1),(SELECT retired FROM dubbing_operations WHERE key=$2),(SELECT pin_id FROM dubbing_memory_retries WHERE job_id=$1),(SELECT reason FROM dubbing_memory_retries WHERE job_id=$1)`, work.ID, key).Scan(&retries, &units, &retired, &retryPin, &retryReason)
	if err != nil || retries != 1 || units != 2 || !retired || retryPin != pin || retryReason != reason || ack != 1 {
		t.Fatalf("retry=%d units=%d retired=%v pin=%s ack=%d err=%v", retries, units, retired, retryPin, ack, err)
	}
	var afterHash string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(phase||checkpoint::text,',' ORDER BY phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&afterHash); err != nil || afterHash != checkpointHash {
		t.Fatalf("existing checkpoints changed: %v", err)
	}
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("backoff ignored")
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next, err := dubbingOperationKey(again)
	if err != nil || next == key {
		t.Fatalf("retry key: %s %v", next, err)
	}
	// The old pin may have retired before recovery. The normal pin coordinator
	// must create and bind a different key for exactly the same source.
	pinBroker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/pins" {
			var request sourcePinRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.ExpectedSHA256 != sha || request.Media != media {
				http.Error(w, "wrong identity", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": request.Key, "owner": owner, "project": p.ID, "media": media, "generation": p.Generation, "size": 100, "sha256": sha, "state": "ready"})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer pinBroker.Close()
	pins := &SourcePinCoordinator{Store: s, Client: &IsolatedClient{URL: pinBroker.URL, Token: "synthetic", HTTP: pinBroker.Client()}}
	newPin, err := pins.BeginDubbing(ctx, again)
	if err != nil || newPin == pin {
		t.Fatalf("replacement pin %q: %v", newPin, err)
	}
	state, err := pins.Advance(ctx, newPin)
	if err != nil || state != "committed" {
		t.Fatalf("replacement pin %q: %v", state, err)
	}
	secondRemote := id()
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,1,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, next, work.ID, owner, p.ID, secondRemote)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, again, &dubbingMemoryStop{key: next, remote: secondRemote, reason: reason}); err != nil {
		t.Fatal(err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, work.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	if ack != 1 {
		t.Fatal("reconciled a user-cancelled job")
	}
	if err = s.deferDubbingAdmission(ctx, again); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancel overridden: %v", err)
	}
	// Reset the synthetic fixture to test another stop and the deadline.
	_, err = s.DB.Exec(ctx, `DELETE FROM dubbing_memory_waits WHERE job_id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='running',lease='cap-test',lease_until=now()+interval '2 minutes' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	for n := 2; n <= 2; n++ {
		token := id()
		_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) VALUES($1,1,'synthesize',$2,$3,'dub-'||repeat('a',64),$4,$5,'memory_below_threshold')`, work.ID, n, token, id(), newPin)
		if err != nil {
			t.Fatal(err)
		}
		again.MemoryRetryTokens[recoveryUnit{1, "synthesize"}] = token
	}
	again.Lease = "cap-test"
	capKey, err := dubbingOperationKey(again)
	if err != nil {
		t.Fatal(err)
	}
	remote = id()
	status = terminal
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,1,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, capKey, work.ID, owner, p.ID, remote)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, again, &dubbingMemoryStop{key: capKey, remote: remote, reason: reason}); err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	var finalState string
	var count int
	if err = s.DB.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM dubbing_memory_retries WHERE job_id=$1 AND ordinal=1) FROM dubbing_jobs WHERE id=$1`, work.ID).Scan(&finalState, &count); err != nil || finalState != "queued" || count != 3 {
		t.Fatalf("memory wait failed early: %s %d %v", finalState, count, err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	resumed, err := s.ClaimDubbing(ctx)
	if err != nil || resumed.Ordinal != 1 || resumed.Phase != "synthesize" {
		t.Fatalf("claim after memory wait: ordinal=%d phase=%s %v", resumed.Ordinal, resumed.Phase, err)
	}
	deadlineRemote, key := id(), "dub-"+strings.Repeat("e", 64)
	if err = s.recordDubbingOperation(ctx, resumed, key, "tarjama-tts-qwen-4cpu-v1"); err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingRemote(ctx, resumed, key, deadlineRemote); err != nil {
		t.Fatal(err)
	}
	started := time.Now().Add(-23 * time.Hour).Truncate(time.Second)
	if err = s.recordDubbingStarted(ctx, resumed, key, deadlineRemote, started.Unix()); err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingStarted(ctx, resumed, key, deadlineRemote, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	var preserved time.Time
	if err = s.DB.QueryRow(ctx, `SELECT started_at FROM dubbing_jobs WHERE id=$1`, job).Scan(&preserved); err != nil || !preserved.Equal(started) {
		t.Fatalf("start was extended: %s %v", preserved, err)
	}
	if err = s.deferDubbingAdmission(ctx, resumed); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET started_at=now()-interval '24 hours' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if ran, e := worker.Once(ctx); ran || e != nil {
		t.Fatalf("expired wait started again: %t %v", ran, e)
	}
	var after string
	var cancelled bool
	if err = s.DB.QueryRow(ctx, `SELECT state,(SELECT cancel_requested FROM dubbing_operations WHERE key=$2),(SELECT md5(string_agg(phase||checkpoint::text,',' ORDER BY phase)) FROM dubbing_units WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1`, job, key).Scan(&finalState, &cancelled, &after); err != nil || finalState != "failed" || !cancelled || after != checkpointHash {
		t.Fatalf("deadline did not stop the work and preserve the checkpoints: %s %t %v", finalState, cancelled, err)
	}
	retireBroker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/pins/"+newPin+"/retire-safe-v1" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": newPin, "state": "retired"})
	}))
	defer retireBroker.Close()
	pins.Client = &IsolatedClient{URL: retireBroker.URL, Token: "synthetic", HTTP: retireBroker.Client()}
	pins.SafeRetirement = true
	if err = pins.ReconcilePending(ctx); err != nil {
		t.Fatal(err)
	}
	var pinState string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, newPin).Scan(&pinState); err != nil || pinState != "retired" {
		t.Fatalf("safe pin retirement: %s %v", pinState, err)
	}
}

func TestAdmission503IsTemporary(t *testing.T) {
	var p *ProviderError
	err := brokerError(503)
	if !errors.Is(err, errIsolatedAdmissionWait) || !errors.As(err, &p) || !p.Temporary {
		t.Fatalf("unexpected 503 %v", err)
	}
}

func TestDubbingRetryTerminalReasons(t *testing.T) {
	for reason, want := range map[string]string{"memory_below_threshold": "cancelled", "capacity_wait_timeout": "failed", "client_request": "", "model_error": "", "": ""} {
		if got := dubbingRetryTerminal(reason); got != want {
			t.Fatalf("%s: got %q want %q", reason, got, want)
		}
	}
}

func TestDubbingExecutorRecognizesCapacityTimeout(t *testing.T) {
	remote := id()
	state, reason := "failed", "capacity_wait_timeout"
	outputs := map[string]inputFingerprint{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": state})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": state, "error": reason, "inputs": dubbingInputFingerprints(map[string][]byte{"text.txt": []byte("Bonjour.\n")}), "outputs": outputs})
	}))
	defer server.Close()
	executor := &BrokerDubbingExecutor{Client: &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}, Root: t.TempDir()}
	work := DubbingWork{ID: id(), Owner: id(), ProjectID: id(), Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Version: 1, Generation: 1, Phase: "synthesize", Paragraphs: []DubbingParagraph{{Text: "Bonjour."}}}
	_, err := executor.Prepare(context.Background(), work)
	var stop *dubbingMemoryStop
	if !errors.As(err, &stop) || stop.reason != reason || stop.remote != remote {
		t.Fatalf("capacity timeout not recognized: %v", err)
	}
	outputs["audio.wav"] = inputFingerprint{Size: 1, SHA256: strings.Repeat("a", 64)}
	_, err = executor.Prepare(context.Background(), work)
	if errors.As(err, &stop) || err == nil {
		t.Fatalf("timeout with output misclassified: %v", err)
	}
	delete(outputs, "audio.wav")
	state = "cancelled"
	_, err = executor.Prepare(context.Background(), work)
	if errors.As(err, &stop) || err == nil {
		t.Fatalf("user cancellation misclassified: %v", err)
	}
	state, reason = "failed", "model_error"
	_, err = executor.Prepare(context.Background(), work)
	if errors.As(err, &stop) || err == nil {
		t.Fatalf("model failure misclassified: %v", err)
	}
}

type observingAdmissionExecutor struct{ seen, phase string }

func (e *observingAdmissionExecutor) Prepare(_ context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	e.seen = w.ID
	e.phase = w.Phase
	return nil, brokerError(503)
}

type httpAdmissionExecutor struct {
	store  *Store
	client *IsolatedClient
	work   *DubbingWork
}

func (e httpAdmissionExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.work != nil {
		*e.work = w
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	if err = e.store.recordDubbingOperation(ctx, w, key, "tarjama-tts-qwen-v1"); err != nil {
		return nil, err
	}
	_, err = e.client.create(ctx, operationRequest{Key: key, Profile: "tarjama-tts-qwen-v1", Params: map[string]string{"voice_id": w.Voice}})
	return nil, err
}
func enqueueSyntheticDubbing(t *testing.T, s *Store) (string, Project, string) {
	t.Helper()
	ctx := context.Background()
	owner, p := fixture(t, s)
	var original string
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe)
	})
	if err != nil {
		t.Fatal(err)
	}
	var job string
	if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	return owner, p, job
}
func TestAdmissionCancelDoesNotCreateOrBlockOtherJob(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	var err error
	owner, p, first := enqueueSyntheticDubbing(t, s)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) { calls++; http.Error(out, "admission unavailable", 503) }))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	var firstWork DubbingWork
	firstWorker := &DubbingWorker{Store: s, Executor: httpAdmissionExecutor{store: s, client: client, work: &firstWork}}
	if worked, e := firstWorker.Once(ctx); e != nil || !worked || calls != 1 {
		t.Fatalf("HTTP 503 admission: %v %v %d", worked, e, calls)
	}
	var key string
	if err := s.DB.QueryRow(ctx, `SELECT key FROM dubbing_operations WHERE job_id=$1`, first).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, first); err != nil {
		t.Fatal(err)
	}
	if err = s.allowDubbingCreate(ctx, firstWork, key); !errors.Is(err, ErrConflict) {
		t.Fatalf("cancelled operation allowed to create: %v", err)
	}
	_, _, second := enqueueSyntheticDubbing(t, s)
	executor := &observingAdmissionExecutor{}
	worker := &DubbingWorker{Store: s, Executor: executor, Broker: client}
	worked, err := worker.Once(ctx)
	if err != nil || !worked || executor.seen != second || calls != 1 {
		t.Fatalf("worked=%v err=%v seen=%s want=%s HTTP=%d", worked, err, executor.seen, second, calls)
	}
	var unresolved string
	var retired, cancelRequested bool
	if err = s.DB.QueryRow(ctx, `SELECT reconcile_error,retired,cancel_requested FROM dubbing_operations WHERE key=$1`, key).Scan(&unresolved, &retired, &cancelRequested); err != nil || unresolved != "remote_identity_unresolved" || retired || !cancelRequested {
		t.Fatalf("intent discarded: %s %v %v", unresolved, retired, err)
	}
	lateRemote := id()
	if err = s.recordDubbingRemote(ctx, firstWork, key, lateRemote); err != nil {
		t.Fatalf("late accepted response lost: %v", err)
	}
	var gotRemote string
	if err = s.DB.QueryRow(ctx, `SELECT remote_id FROM dubbing_operations WHERE key=$1`, key).Scan(&gotRemote); err != nil || gotRemote != lateRemote {
		t.Fatalf("late remote not retained: %s %v", gotRemote, err)
	}
}
func TestCheckpointAck503DoesNotRepeatTake(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, _, job := enqueueSyntheticDubbing(t, s)
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	remote := id()
	cp := DubbingCheckpoint{ArtifactSHA256: strings.Repeat("a", 64), RemoteID: remote}
	if err = s.RecordDubbingUnit(ctx, work, cp, 0); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			json.NewEncoder(out).Encode(map[string]string{"id": remote, "state": "succeeded"})
			return
		}
		http.Error(out, "busy", 503)
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	executor := &observingAdmissionExecutor{}
	worker := &DubbingWorker{Store: s, Broker: client, Executor: executor}
	if worked, e := worker.Once(ctx); e != nil || !worked || executor.seen != job || executor.phase != "align" {
		t.Fatalf("ACK blocked next phase or repeated take: %v %v %+v", worked, e, executor)
	}
	var n int
	var label string
	if err = s.DB.QueryRow(ctx, `SELECT count(*),min(ack_error) FROM dubbing_units WHERE job_id=$1`, job).Scan(&n, &label); err != nil || n != 1 || label != "ack_unconfirmed" {
		t.Fatalf("checkpoint %d %s %v", n, label, err)
	}
}

func TestDubbingWorkerFencesCancelled503BeforeOtherJob(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p, job := enqueueSyntheticDubbing(t, s)
	creates, fences := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/jobs":
			creates++
			http.Error(out, "admission unavailable", 503)
		case "/v1/jobs/cancel-by-key":
			fences++
			var body struct {
				Key string `json:"key"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || !dubbingBrokerKeyPattern.MatchString(body.Key) {
				t.Error("invalid fence key")
			}
			json.NewEncoder(out).Encode(map[string]string{"fence": "closed"})
		default:
			http.Error(out, "unexpected", 500)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	executor := &BrokerDubbingExecutor{Operations: s, Client: client, Root: t.TempDir()}
	worker := &DubbingWorker{Store: s, Broker: client, Executor: executor, CancelByKey: true}
	if worked, err := worker.Once(ctx); err != nil || !worked || creates != 1 {
		t.Fatalf("actual broker executor: %v %v %d", worked, err, creates)
	}
	if err := s.CancelDubbing(ctx, owner, p.ID, job); err != nil {
		t.Fatal(err)
	}
	_, _, next := enqueueSyntheticDubbing(t, s)
	observed := &observingAdmissionExecutor{}
	worker.Executor = observed
	if worked, err := worker.Once(ctx); err != nil || !worked || observed.seen != next || fences != 1 || creates != 1 {
		t.Fatalf("fence/next job: %v %v %s %d %d", worked, err, observed.seen, fences, creates)
	}
	var retired, marked bool
	if err := s.DB.QueryRow(ctx, `SELECT retired,cancel_requested FROM dubbing_operations WHERE job_id=$1`, job).Scan(&retired, &marked); err != nil || !retired || !marked {
		t.Fatalf("fence not durable: %v %v %v", retired, marked, err)
	}
}
