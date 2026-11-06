package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Runs only against an explicitly supplied disposable restored qualification DB.
func TestPrivateRecoveryRestoredCopy(t *testing.T) {
	dsn, root := os.Getenv("TARJAMA_RECOVERY_COPY_DSN"), os.Getenv("TARJAMA_PRIVATE_RECOVERY_ROOT")
	if dsn == "" || root == "" {
		t.Skip("disposable recovery copy not supplied")
	}
	ctx := context.Background()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	var db, schema string
	if err = s.DB.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&db, &schema); err != nil || db != "qualification" || !recoverySchemaPattern.MatchString(schema) {
		t.Fatal("unsafe database")
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var job, oldPin, remote string
	if err = s.DB.QueryRow(ctx, `SELECT d.id,p.key,o.remote_id FROM dubbing_jobs d JOIN source_pin_operations p ON p.job_id=d.id AND p.state='retired' JOIN dubbing_operations o ON o.job_id=d.id AND o.ordinal=34 AND o.phase='synthesize' AND o.retired WHERE d.state='cancelled'`).Scan(&job, &oldPin, &remote); err != nil {
		t.Fatal(err)
	}
	var before string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||':'||phase||':'||checkpoint::text, '|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&before); err != nil {
		t.Fatal(err)
	}
	posts := 0
	brokerUnavailable := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			posts++
			http.Error(w, "unexpected", 500)
			return
		}
		if brokerUnavailable {
			http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": "acknowledged"})
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	token := strings.Repeat("a", 32)
	if _, err = s.prepareCancelledRecovery(ctx, client, job, token, root); err == nil {
		t.Fatal("unavailable broker accepted")
	}
	var unchangedState string
	var recoveryCount int
	if err = s.DB.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM dubbing_recoveries WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1`, job).Scan(&unchangedState, &recoveryCount); err != nil || unchangedState != "cancelled" || recoveryCount != 0 {
		t.Fatal("failed recovery mutated state", err)
	}
	brokerUnavailable = false
	audit, err := s.prepareCancelledRecovery(ctx, client, job, token, root)
	if err != nil {
		t.Fatal(err)
	}
	if audit.Synthesized != 34 || audit.Aligned != 34 || audit.NextOrdinal != 34 || audit.NextPhase != "synthesize" {
		t.Fatal(audit)
	}
	var owner, project string
	if err = s.DB.QueryRow(ctx, `SELECT owner_id,project_id FROM dubbing_jobs WHERE id=$1`, job).Scan(&owner, &project); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.DubbingJobs(ctx, owner, project)
	if err != nil || len(jobs) != 1 || !jobs[0].RecoveryPrepared || jobs[0].ID != job {
		t.Fatal("recovery state not visible to private pilot", err)
	}
	if _, err = s.prepareCancelledRecovery(ctx, client, job, token, root); err != nil {
		t.Fatal("idempotency", err)
	}
	if _, err = s.prepareCancelledRecovery(ctx, client, job, strings.Repeat("b", 32), root); err == nil {
		t.Fatal("different token accepted")
	}
	var count int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count); err != nil || count != 68 {
		t.Fatal("original checkpoints changed", count, err)
	}
	work, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if work.ID != job || work.Ordinal != 34 || work.Phase != "synthesize" || work.RecoveryToken != token {
		t.Fatal("wrong next unit", work.Ordinal, work.Phase)
	}
	newKey, err := dubbingOperationKey(work)
	if err != nil {
		t.Fatal(err)
	}
	oldWork := work
	oldWork.RecoveryToken = ""
	oldKey, err := dubbingOperationKey(oldWork)
	if err != nil || oldKey == newKey {
		t.Fatal("retry key unchanged", err)
	}
	complete := work
	complete.Ordinal = 0
	complete.Phase = "synthesize"
	newCompleted, _ := dubbingOperationKey(complete)
	complete.RecoveryToken = ""
	oldCompleted, _ := dubbingOperationKey(complete)
	if newCompleted != oldCompleted {
		t.Fatal("completed checkpoint key changed")
	}
	newPin := strings.Repeat("b", 32)
	_, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,job_lease,expected_sha256,state,size,sha256) SELECT $1,owner_id,project_id,media,generation,source_version,job_id,$2,expected_sha256,'committed',size,sha256 FROM source_pin_operations WHERE key=$3`, newPin, work.Lease, oldPin)
	if err != nil {
		t.Fatal(err)
	}
	if !s.recoveryAllowsHistoricalPin(ctx, work, oldPin, newPin) {
		t.Fatal("matching repin rejected")
	}
	// Simulate only the missing synthesis checkpoint; no model is invoked.
	completedRetry := DubbingCheckpoint{ArtifactSHA256: strings.Repeat("c", 64), SourcePinID: newPin, AudioMS: 1000, SourceMS: work.Paragraphs[work.Ordinal].End - work.Paragraphs[work.Ordinal].Start, TextChars: len([]rune(work.Paragraphs[work.Ordinal].Text))}
	if err = s.RecordDubbingUnit(ctx, work, completedRetry, time.Second); err != nil {
		t.Fatal(err)
	}
	work, err = s.ClaimDubbing(ctx)
	if err != nil || work.Ordinal != 34 || work.Phase != "align" {
		t.Fatal("missing alignment was not selected", err)
	}
	previous := work
	previous.Phase = "synthesize"
	previousKey, err := dubbingOperationKey(previous)
	if err != nil || previousKey != newKey {
		t.Fatal("alignment cannot locate retried synthesis", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1 AND ordinal<34`, job).Scan(&count); err != nil || count != 68 {
		t.Fatal("completed takes changed", count, err)
	}
	var after string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||':'||phase||':'||checkpoint::text, '|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1 AND ordinal<34`, job).Scan(&after); err != nil || after != before {
		t.Fatal("completed checkpoint bytes changed", err)
	}
	_, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{version}','2'::jsonb) WHERE id=$1`, work.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if s.recoveryAllowsHistoricalPin(ctx, work, oldPin, newPin) {
		t.Fatal("stale project accepted")
	}
	if _, err = s.prepareCancelledRecovery(ctx, client, job, token, root); err == nil {
		t.Fatal("stale idempotent recovery accepted")
	}
	if posts != 0 {
		t.Fatal("broker mutation attempted")
	}
	t.Log("PRIVATE_RECOVERY_RESTORED_COPY_PASS 34 takes preserved; next synthesize; no broker mutation")
}
