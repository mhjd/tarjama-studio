package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type admissionWaitExecutor struct{}

func (admissionWaitExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return nil, brokerError(503)
}

func TestDubbingMemoryWaitPostgres(t *testing.T) {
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
	worker := &DubbingWorker{Store: s, Executor: admissionWaitExecutor{}}
	if worked, err := worker.Once(ctx); err != nil || !worked {
		t.Fatalf("worker admission: %v %v", worked, err)
	}
	var job string
	if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("503 backoff ignored")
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
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,0,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, key, work.ID, owner, p.ID, remote)
	if err != nil {
		t.Fatal(err)
	}
	status := "cancelled"
	cause := "client_request"
	ack := 0
	loseAckResponse := true
	broker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			ack++
			status = "acknowledged"
			if loseAckResponse {
				loseAckResponse = false
				http.Error(w, "lost response", 503)
				return
			}
			w.WriteHeader(200)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": status, "final_state": "cancelled", "error": cause, "outputs": map[string]any{}})
	}))
	defer broker.Close()
	client := &IsolatedClient{URL: broker.URL, Token: "synthetic", HTTP: broker.Client()}
	if err = s.waitForDubbingMemory(ctx, work, &dubbingMemoryStop{key: key, remote: remote}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("claimed before reconciliation")
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err == nil || ack != 0 {
		t.Fatal("non-memory cancellation accepted")
	}
	cause = "memory_below_threshold"
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, work.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileDubbingMemory(ctx, client); err != nil {
		t.Fatal(err)
	}
	var retries, units int
	var retired bool
	var retryPin string
	err = s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_memory_retries WHERE job_id=$1),(SELECT count(*) FROM dubbing_units WHERE job_id=$1),(SELECT retired FROM dubbing_operations WHERE key=$2),(SELECT pin_id FROM dubbing_memory_retries WHERE job_id=$1)`, work.ID, key).Scan(&retries, &units, &retired, &retryPin)
	if err != nil || retries != 1 || units != 0 || !retired || retryPin != pin || ack != 1 {
		t.Fatalf("retry=%d units=%d retired=%v pin=%s ack=%d err=%v", retries, units, retired, retryPin, ack, err)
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
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,0,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, next, work.ID, owner, p.ID, secondRemote)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, again, &dubbingMemoryStop{key: next, remote: secondRemote}); err != nil {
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
	// In this synthetic fixture, reset the job only to exercise the retry cap.
	_, err = s.DB.Exec(ctx, `DELETE FROM dubbing_memory_waits WHERE job_id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='running',lease='cap-test',lease_until=now()+interval '2 minutes' WHERE id=$1`, work.ID)
	if err != nil {
		t.Fatal(err)
	}
	for n := 2; n <= 3; n++ {
		token := id()
		_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) VALUES($1,0,'synthesize',$2,$3,'old',$4,$5,'memory_below_threshold')`, work.ID, n, token, id(), newPin)
		if err != nil {
			t.Fatal(err)
		}
		again.MemoryRetryTokens[recoveryUnit{0, "synthesize"}] = token
	}
	again.Lease = "cap-test"
	capKey, err := dubbingOperationKey(again)
	if err != nil {
		t.Fatal(err)
	}
	remote = id()
	status = "cancelled"
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,0,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5)`, capKey, work.ID, owner, p.ID, remote)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, again, &dubbingMemoryStop{key: capKey, remote: remote}); err != nil {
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
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, work.ID).Scan(&finalState); err != nil || finalState != "failed" {
		t.Fatalf("retry cap: %s %v", finalState, err)
	}
}

func TestAdmission503IsTemporary(t *testing.T) {
	var p *ProviderError
	err := brokerError(503)
	if !errors.Is(err, errIsolatedAdmissionWait) || !errors.As(err, &p) || !p.Temporary {
		t.Fatalf("unexpected 503 %v", err)
	}
}
