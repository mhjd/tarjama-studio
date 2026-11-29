package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestExit1PrivateRecoveryCrashHelper(t *testing.T) {
	dsn := os.Getenv("TARJAMA_EXIT1_CRASH_DSN")
	if dsn == "" {
		t.Skip("private crash helper")
	}
	s, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	client := &IsolatedClient{URL: os.Getenv("TARJAMA_EXIT1_CRASH_BROKER"), Token: "synthetic", HTTP: http.DefaultClient}
	if _, err = s.prepareExit1PrivateRecovery(context.Background(), client, os.Getenv("TARJAMA_EXIT1_CRASH_JOB"), os.Getenv("TARJAMA_EXIT1_CRASH_TOKEN"), os.Getenv("TARJAMA_EXIT1_CRASH_ROOT")); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	t.Fatal("SIGKILL failed")
}

func TestSecondPrivateRecoveryCrashHelper(t *testing.T) {
	dsn := os.Getenv("TARJAMA_SECOND_CRASH_DSN")
	if dsn == "" {
		t.Skip("private crash helper")
	}
	s, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	client := &IsolatedClient{URL: os.Getenv("TARJAMA_SECOND_CRASH_BROKER"), Token: "synthetic", HTTP: http.DefaultClient}
	if _, err = s.prepareSecondPrivateRecovery(context.Background(), client, os.Getenv("TARJAMA_SECOND_CRASH_JOB"), os.Getenv("TARJAMA_SECOND_CRASH_TOKEN"), os.Getenv("TARJAMA_SECOND_CRASH_ROOT")); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	t.Fatal("SIGKILL failed")
}

func TestExit1PrivateRecovery142(t *testing.T) {
	for _, repin := range []bool{false, true} {
		t.Run(fmt.Sprintf("repin_%v", repin), func(t *testing.T) { testExit1PrivateRecovery142(t, repin) })
	}
}
func testExit1PrivateRecovery142(t *testing.T, repin bool) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	root := t.TempDir()
	journal := filepath.Join(t.TempDir(), "old-journal.jsonl")
	if err := os.WriteFile(journal, []byte("old private journal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sha, media := strings.Repeat("a", 64), id()+".mp4"
	var original string
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, SHA256: sha, Size: 100, Generation: q.Generation}
		q.Segments = nil
		for i := 0; i < 72; i++ {
			q.Segments = append(q.Segments, Segment{ID: fmt.Sprintf("s%d", i), Start: int64(i * 4000), End: int64(i*4000 + 2000), Arabic: "نص", French: "Bonjour.", Version: 1})
		}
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
	paragraphs, err := dubbingParagraphs(p.Segments)
	if err != nil || len(paragraphs) != 72 {
		t.Fatal("fixture paragraphs", len(paragraphs), err)
	}
	oldPin, newPin, memoryToken, retryToken := id(), id(), id(), id()
	oldState := "committed"
	if repin {
		oldState = "retired"
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,100,$9)`, oldPin, owner, p.ID, media, p.Generation, p.Version, job, oldState, sha)
	if err != nil {
		t.Fatal(err)
	}
	w := DubbingWork{ID: job, Owner: owner, ProjectID: p.ID, Version: p.Version, Generation: p.Generation, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Paragraphs: paragraphs, MemoryRetryTokens: map[recoveryUnit]string{{39, "synthesize"}: memoryToken}}
	prior := w
	prior.Ordinal, prior.Phase, prior.MemoryRetryTokens = 39, "synthesize", nil
	priorKey, err := dubbingOperationKey(prior)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) VALUES($1,39,'synthesize',1,$2,$3,$4,$5,'memory_below_threshold')`, job, memoryToken, priorKey, id(), oldPin)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 71; i++ {
		for _, phase := range []string{"synthesize", "align"} {
			u := w
			u.Ordinal = i
			u.Phase = phase
			key, e := dubbingOperationKey(u)
			if e != nil {
				t.Fatal(e)
			}
			dir := filepath.Join(root, key)
			if e = os.Mkdir(dir, 0700); e != nil {
				t.Fatal(e)
			}
			name, data := "audio.wav", []byte("synthetic-audio")
			if phase == "align" {
				name = "alignment.json"
				data = []byte(`{"words":[{"word":"Bonjour.","start":0.1,"end":0.8}]}`)
			}
			if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
				t.Fatal(e)
			}
			hash := sha256.Sum256(data)
			cp := DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(hash[:]), SourcePinID: oldPin, AudioMS: 1000, SourceMS: 2000, TextChars: len([]rune(paragraphs[i].Text)), Acknowledged: true}
			raw, _ := json.Marshal(cp)
			if _, e = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,$2,$3,$4,1,1000,$5,2000)`, job, i, phase, raw, cp.TextChars); e != nil {
				t.Fatal(e)
			}
		}
	}
	w.Ordinal = 71
	w.Phase = "synthesize"
	oldKey, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	remote := id()
	secondRemote := id()
	secondState, secondCause, secondACKs := "failed", "operation failed", 0
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id,retired) VALUES($1,$2,$3,$4,71,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5,false)`, oldKey, job, owner, p.ID, remote)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	state, final, cause, pinStage := "acknowledged", "failed", "operation failed", "committed"
	remotePin := oldPin
	if repin {
		remotePin = newPin
		pinStage = "absent"
	}
	creates, commits := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		switch {
		case repin && r.Method == "POST" && r.URL.Path == "/v1/pins":
			var request sourcePinRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Key != remotePin || request.ExpectedSHA256 != sha {
				t.Error("pin identity")
				out.WriteHeader(400)
				return
			}
			creates++
			pinStage = "ready"
			if creates == 1 {
				http.Error(out, "response lost", 503)
				return
			}
			json.NewEncoder(out).Encode(map[string]any{"id": remotePin, "owner": owner, "project": p.ID, "media": media, "generation": p.Generation, "size": 100, "sha256": sha, "state": "ready"})
		case repin && r.Method == "POST" && r.URL.Path == "/v1/pins/"+remotePin+"/commit":
			commits++
			pinStage = "committed"
			if commits == 1 {
				http.Error(out, "response lost", 503)
				return
			}
			out.WriteHeader(204)
		case r.Method == "GET" && r.URL.Path == "/v1/pins/"+remotePin:
			json.NewEncoder(out).Encode(map[string]any{"id": remotePin, "owner": owner, "project": p.ID, "media": media, "generation": p.Generation, "size": 100, "sha256": sha, "stage": pinStage})
		case r.Method == "GET" && r.URL.Path == "/v1/jobs/"+remote:
			json.NewEncoder(out).Encode(map[string]any{"id": remote, "state": state, "final_state": final, "error": cause, "outputs": map[string]any{}})
		case r.Method == "GET" && r.URL.Path == "/v1/jobs/"+secondRemote:
			json.NewEncoder(out).Encode(map[string]any{"id": secondRemote, "state": secondState, "final_state": "failed", "error": secondCause, "outputs": map[string]any{}})
		case r.Method == "POST" && r.URL.Path == "/v1/jobs/"+secondRemote+"/ack":
			secondACKs++
			out.WriteHeader(204)
		default:
			t.Error("unexpected broker mutation")
			http.Error(out, "forbidden", 500)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	before, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	var checkpointsBefore string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&checkpointsBefore); err != nil {
		t.Fatal(err)
	}
	// A lost previous ACK is safe only after GET confirms acknowledged/failed.
	state = "failed"
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("unacknowledged accepted")
	}
	state = "acknowledged"
	cause = "memory_below_threshold"
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("memory failure misclassified")
	}
	cause = "operation failed"
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='cancelled' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("user cancellation accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='active',lease_until=now()+interval '1 minute' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("active lease accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{version}',to_jsonb($2::bigint)) WHERE id=$1`, p.ID, p.Version+1); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("changed project version accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{version}',to_jsonb($2::bigint)) WHERE id=$1`, p.ID, p.Version); err != nil {
		t.Fatal(err)
	}
	first := w
	first.Ordinal = 0
	first.Phase = "synthesize"
	firstKey, e := dubbingOperationKey(first)
	if e != nil {
		t.Fatal(e)
	}
	firstPath := filepath.Join(root, firstKey, "audio.wav")
	if err = os.WriteFile(firstPath, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareExit1PrivateRecoveryMode(ctx, client, job, retryToken, root, true); err == nil {
		t.Fatal("tampered checkpoint accepted")
	}
	if err = os.WriteFile(firstPath, []byte("synthetic-audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if repin {
		if err = s.prepareExit1ReplacementPin(ctx, client, job, retryToken, root, newPin); err == nil {
			t.Fatal("lost create not detected")
		}
		if err = s.prepareExit1ReplacementPin(ctx, client, job, retryToken, root, newPin); err == nil {
			t.Fatal("lost commit not detected")
		}
		if err = s.prepareExit1ReplacementPin(ctx, client, job, retryToken, root, newPin); err != nil {
			t.Fatal(err)
		}
		if creates != 2 || commits != 2 {
			t.Fatal("repin not idempotent", creates, commits)
		}
	}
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
	binary, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	child := exec.Command(binary, "-test.run=^TestExit1PrivateRecoveryCrashHelper$")
	child.Env = append(os.Environ(), "TARJAMA_EXIT1_CRASH_DSN="+dsn.String(), "TARJAMA_EXIT1_CRASH_BROKER="+server.URL, "TARJAMA_EXIT1_CRASH_JOB="+job, "TARJAMA_EXIT1_CRASH_TOKEN="+retryToken, "TARJAMA_EXIT1_CRASH_ROOT="+root)
	if e = child.Run(); e == nil {
		t.Fatal("child survived")
	} else if ex, ok := e.(*exec.ExitError); !ok || !ex.Sys().(syscall.WaitStatus).Signaled() || ex.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatal("child failed before commit", e)
	}
	audit, err := s.prepareExit1PrivateRecovery(ctx, client, job, retryToken, root)
	if err != nil || audit.Synthesized != 71 || audit.Aligned != 71 || audit.NextOrdinal != 71 {
		t.Fatal("resume after crash", audit, err)
	}
	if _, err = s.prepareExit1PrivateRecovery(ctx, client, job, id(), root); err == nil {
		t.Fatal("second retry permitted")
	}
	w2, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newKey, err := dubbingOperationKey(w2)
	if err != nil || w2.Ordinal != 71 || w2.Phase != "synthesize" || newKey == oldKey {
		t.Fatal("wrong resumed unit/key", err)
	}
	if err = s.recordDubbingOperation(ctx, w2, newKey, "tarjama-tts-qwen-4cpu-v1"); err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingRemote(ctx, w2, newKey, secondRemote); err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, w2, &dubbingMemoryStop{key: newKey, remote: secondRemote, reason: "memory_below_threshold"}); err != nil {
		t.Fatal(err)
	}
	var finalState string
	var waits int
	if err = s.DB.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM dubbing_memory_waits WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1`, job).Scan(&finalState, &waits); err != nil || finalState != "failed" || waits != 0 {
		t.Fatal("single retry incorrectly requeued", err)
	}
	// The second remote failure remains unacknowledged, with its unknown
	// structured diagnostic quarantined. A separate explicit retry must not
	// change either the old operation or the 142 committed takes.
	if !repin {
		if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_qwen_failure_diagnostics(operation_key,remote_id,category) VALUES($1,$2,'unknown')`, newKey, secondRemote); err != nil {
			t.Fatal(err)
		}
	}
	secondToken := id()
	if err = os.WriteFile(firstPath, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err == nil {
		t.Fatal("changed checkpoint accepted")
	}
	if err = os.WriteFile(firstPath, []byte("synthetic-audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='busy',lease_until=now()+interval '1 minute' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err == nil {
		t.Fatal("active lease accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, retryToken, root); err == nil {
		t.Fatal("first retry token reused")
	}
	secondState = "acknowledged"
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err == nil {
		t.Fatal("already ACKed failure accepted")
	}
	secondState = "failed"
	secondCause = "memory_below_threshold"
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err == nil {
		t.Fatal("other failure accepted")
	}
	secondCause = "operation failed"
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='cancelled' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err == nil {
		t.Fatal("cancelled job accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if repin {
		if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET state='retired' WHERE key=$1`, remotePin); err != nil {
			t.Fatal(err)
		}
		remotePin, pinStage, creates, commits = id(), "absent", 0, 0
		if err = s.prepareSecondReplacementPin(ctx, client, job, secondToken, root, remotePin); err == nil {
			t.Fatal("lost second pin create accepted")
		}
		if err = s.prepareSecondReplacementPin(ctx, client, job, secondToken, root, remotePin); err == nil {
			t.Fatal("lost second pin commit accepted")
		}
		if err = s.prepareSecondReplacementPin(ctx, client, job, secondToken, root, remotePin); err != nil {
			t.Fatal("second repin", err)
		}
		if creates != 2 || commits != 2 || secondACKs != 0 {
			t.Fatal("second repin replay changed failure")
		}
	}
	secondChild := exec.Command(binary, "-test.run=^TestSecondPrivateRecoveryCrashHelper$")
	secondChild.Env = append(os.Environ(), "TARJAMA_SECOND_CRASH_DSN="+dsn.String(), "TARJAMA_SECOND_CRASH_BROKER="+server.URL, "TARJAMA_SECOND_CRASH_JOB="+job, "TARJAMA_SECOND_CRASH_TOKEN="+secondToken, "TARJAMA_SECOND_CRASH_ROOT="+root)
	if e = secondChild.Run(); e == nil {
		t.Fatal("second child survived")
	} else if ex, ok := e.(*exec.ExitError); !ok || !ex.Sys().(syscall.WaitStatus).Signaled() || ex.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatal("second child failed before commit", e)
	}
	secondAudit, err := s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root)
	if err != nil || secondAudit.Synthesized != 71 || secondAudit.Aligned != 71 {
		t.Fatal("second private retry", err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, secondToken, root); err != nil {
		t.Fatal("lost response replay", err)
	}
	if _, err = s.prepareSecondPrivateRecovery(ctx, client, job, id(), root); err == nil {
		t.Fatal("third retry permitted")
	}
	// Make the quarantined failure obsolete. The reconciler must still never
	// inspect, ACK or retire it, even after a successful new preparation.
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
		t.Fatal(err)
	}
	var acked, retired bool
	var diagnosticCount int
	if err = s.DB.QueryRow(ctx, `SELECT COALESCE(d.ack_confirmed,false),o.retired,(SELECT count(*) FROM dubbing_qwen_failure_diagnostics WHERE operation_key=$1) FROM dubbing_operations o LEFT JOIN dubbing_qwen_failure_diagnostics d ON d.operation_key=o.key WHERE o.key=$1`, newKey).Scan(&acked, &retired, &diagnosticCount); err != nil || acked || retired || secondACKs != 0 || (repin && diagnosticCount != 0) || (!repin && diagnosticCount != 1) {
		t.Fatal("quarantine not preserved", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='queued' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	secondWork, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	secondKey, err := dubbingOperationKey(secondWork)
	if err != nil || secondWork.Ordinal != 71 || secondKey == newKey || secondKey == oldKey {
		t.Fatal("second key differs incorrectly", err)
	}
	var count int
	var after, reason string
	if err = s.DB.QueryRow(ctx, `SELECT count(*),md5(string_agg(ordinal::text||phase||checkpoint::text,',' ORDER BY ordinal,phase)),(SELECT reason FROM dubbing_exit1_private_retries WHERE job_id=$1) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count, &after, &reason); err != nil || count != 142 || after != checkpointsBefore || reason != "exit_code_1_operator_attested" {
		t.Fatal("checkpoint or reason changed", err)
	}
	afterJournal, err := os.ReadFile(journal)
	if err != nil || string(afterJournal) != string(before) {
		t.Fatal("journal changed")
	}
}

func TestExit1PrivateCommandsRejectProduction(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	if DubbingExit1PrivateRecoveryQualificationCommand(context.Background(), nil, []string{"--confirmed-private-copy", "--attest-exit-code-1", id(), id(), "/tmp/private"}) == nil {
		t.Fatal("production accepted")
	}
	if DubbingExit1PrivateRepinQualificationCommand(context.Background(), nil, []string{"--confirmed-private-copy", "--attest-exit-code-1", id(), id(), "/tmp/private", id()}) == nil {
		t.Fatal("production repin accepted")
	}
}

func TestSecondPrivateCommandsRejectOutsideQualification(t *testing.T) {
	args := []string{"--confirmed-private-copy", "--reviewed-diagnostic-preserved", id(), id(), "/tmp/private"}
	t.Setenv("APP_MODE", "production")
	if DubbingSecondPrivateRecoveryQualificationCommand(context.Background(), nil, args) == nil {
		t.Fatal("production accepted")
	}
	if DubbingSecondPrivateRepinQualificationCommand(context.Background(), nil, append(args, id())) == nil {
		t.Fatal("production repin accepted")
	}
	t.Setenv("APP_MODE", "test")
	if DubbingSecondPrivateRecoveryQualificationCommand(context.Background(), nil, args) == nil {
		t.Fatal("unrecognized copy accepted")
	}
	if DubbingSecondPrivateRepinQualificationCommand(context.Background(), nil, append(args, id())) == nil {
		t.Fatal("unrecognized copy repin accepted")
	}
}
