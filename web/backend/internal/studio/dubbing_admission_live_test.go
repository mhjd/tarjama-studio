package studio

// Private administrator qualification only: synthetic profiles, no Qwen.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDubbingAdmissionPrivateMTLS(t *testing.T) {
	if os.Getenv("TARJAMA_ADMISSION_LIVE") != "private-synthetic-broker-and-db" {
		t.Skip("private qualification not requested")
	}
	dsn, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil || dsn.Path != "/qualification" || (dsn.Hostname() != "127.0.0.1" && dsn.Hostname() != "localhost") || os.Getenv("APP_MODE") != "test" {
		t.Fatal("disposable loopback qualification DB and test mode required")
	}
	address := os.Getenv("TARJAMA_ADMISSION_BROKER_URL")
	if address != "https://10.42.0.1:40007" {
		t.Fatal("candidate broker address required")
	}
	ident := qualificationMTLSIdentity{Address: address, TokenFile: os.Getenv("TARJAMA_ADMISSION_TOKEN_FILE"), CAFile: os.Getenv("TARJAMA_ADMISSION_CA_FILE"), CertFile: os.Getenv("TARJAMA_ADMISSION_CERT_FILE"), KeyFile: os.Getenv("TARJAMA_ADMISSION_KEY_FILE")}
	client, e := ident.client()
	if e != nil {
		t.Fatal(e)
	}
	defer client.HTTP.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// These exact no-model test profiles must be installed by the administrator.
	const rejectProfile = "tarjama-admission-503-test-v1"
	const stagingProfile = "tarjama-idempotence-test-v1"
	const capacityProfile = "tarjama-capacity-timeout-test-v1"
	randomKey := func() string { return "dub-" + id() + id() }
	cancelKey := func(key string) {
		t.Helper()
		if _, err := client.cancelDubbingByKey(ctx, key); err != nil {
			t.Fatal("key fence not confirmed", err)
		}
	}
	rejection := randomKey()
	defer func() {
		if ctx.Err() == nil {
			cancelKey(rejection)
		}
	}()
	if _, e = client.create(ctx, operationRequest{Key: rejection, Profile: rejectProfile, Params: map[string]string{}}); !errors.Is(e, errIsolatedAdmissionWait) {
		t.Fatalf("expected admission 503, got %v", e)
	}
	staged := randomKey()
	defer func() {
		if ctx.Err() == nil {
			cancelKey(staged)
		}
	}()
	def := operationRequest{Key: staged, Profile: stagingProfile, Params: map[string]string{}}
	a, e := client.create(ctx, def)
	if e != nil {
		t.Fatal("staging create", e)
	}
	b, e := client.create(ctx, def)
	if e != nil || a.ID != b.ID {
		t.Fatal("create idempotence", e)
	}
	fence, e := client.cancelDubbingByKey(ctx, staged)
	if e != nil || fence.JobID != a.ID {
		t.Fatal("fence/job identity", e)
	}
	fence2, e := client.cancelDubbingByKey(ctx, staged)
	if e != nil || fence2.JobID != a.ID {
		t.Fatal("fence idempotence", e)
	}
	body, _ := json.Marshal(def)
	req, e := http.NewRequestWithContext(ctx, "POST", client.URL+"/v1/jobs", bytes.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "Bearer "+client.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, e := client.HTTP.Do(req)
	if e != nil {
		t.Fatal("late create request failed")
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatal("late create must return 409")
	}
	for {
		r, err := client.status(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if remoteTerminal(r.State) {
			if r.State != "acknowledged" {
				if err = client.action(ctx, a.ID, "ack"); err != nil {
					t.Fatal(err)
				}
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("synthetic cancellation timeout")
		case <-time.After(200 * time.Millisecond):
		}
	}
	s := testStore(t)
	owner, p := fixture(t, s)
	var original string
	sha := strings.Repeat("a", 64)
	media := id() + ".mp4"
	p, e = s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, SHA256: sha, Size: 100, Generation: q.Generation}
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2000, Arabic: "نص", French: "Bonjour.", Version: 1}, {ID: "two", Start: 4000, End: 6000, Arabic: "نص", French: "Salut.", Version: 1}}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); err != nil {
			return err
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe)
	})
	if e != nil {
		t.Fatal(e)
	}
	var job string
	if e = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT $1,0,phase,'{"acknowledged":true,"artifact_sha256":"synthetic"}'::jsonb,1,1,1,1 FROM (VALUES('synthesize'),('align')) x(phase)`, job)
	if e != nil {
		t.Fatal(e)
	}
	var before string
	if e = s.DB.QueryRow(ctx, `SELECT md5(string_agg(phase||checkpoint::text,',' ORDER BY phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&before); e != nil {
		t.Fatal(e)
	}
	w, e := s.ClaimDubbing(ctx)
	if e != nil {
		t.Fatal(e)
	}
	key, e := dubbingOperationKey(w)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if ctx.Err() == nil {
			cancelKey(key)
		}
	}()
	pin := id()
	_, e = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,'retired',100,$8)`, pin, owner, p.ID, media, p.Generation, p.Version, job, sha)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.recordDubbingOperation(ctx, w, key, capacityProfile); e != nil {
		t.Fatal(e)
	}
	op, e := client.create(ctx, operationRequest{Key: key, Profile: capacityProfile, Params: map[string]string{}})
	if e != nil {
		t.Fatal(e)
	}
	if e = s.recordDubbingRemote(ctx, w, key, op.ID); e != nil {
		t.Fatal(e)
	}
	if e = client.action(ctx, op.ID, "start"); e != nil {
		t.Fatal(e)
	}
	for {
		r, err := client.status(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		if r.State == "failed" && r.Error == "capacity_wait_timeout" && len(r.Outputs) == 0 {
			break
		}
		if remoteTerminal(r.State) {
			t.Fatal("unexpected terminal result")
		}
		select {
		case <-ctx.Done():
			t.Fatal("synthetic capacity timeout not reached")
		case <-time.After(200 * time.Millisecond):
		}
	}
	if e = s.waitForDubbingMemory(ctx, w, &dubbingMemoryStop{key: key, remote: op.ID, reason: "capacity_wait_timeout"}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, job); e != nil {
		t.Fatal(e)
	}
	if e = s.reconcileDubbingMemory(ctx, client); e != nil {
		t.Fatal(e)
	}
	var reason, after string
	var count int
	if e = s.DB.QueryRow(ctx, `SELECT (SELECT reason FROM dubbing_memory_retries WHERE job_id=$1),(SELECT count(*) FROM dubbing_units WHERE job_id=$1),(SELECT md5(string_agg(phase||checkpoint::text,',' ORDER BY phase)) FROM dubbing_units WHERE job_id=$1)`, job).Scan(&reason, &count, &after); e != nil || reason != "capacity_wait_timeout" || count != 2 || before != after {
		t.Fatal("retry or checkpoints invalid", e)
	}
	if _, e = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, job); e != nil {
		t.Fatal(e)
	}
	next, e := s.ClaimDubbing(ctx)
	if e != nil {
		t.Fatal(e)
	}
	retryKey, e := dubbingOperationKey(next)
	if e != nil || retryKey == key {
		t.Fatal("retry key unchanged", e)
	}
	fmt.Println("PASS_PRIVATE_MTLS_ADMISSION_CANCEL_CAPACITY_RETRY_NO_QWEN")
}
