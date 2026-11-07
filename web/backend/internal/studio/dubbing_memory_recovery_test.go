package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func TestMemoryRecoveryCrashHelper(t *testing.T) {
	dsn := os.Getenv("TARJAMA_MEMORY_CRASH_DSN")
	if dsn == "" {
		t.Skip("crash helper not requested")
	}
	s, err := Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	client := &IsolatedClient{URL: os.Getenv("TARJAMA_MEMORY_CRASH_BROKER"), Token: "synthetic", HTTP: http.DefaultClient}
	if _, err = s.prepareMemoryRecovery(context.Background(), client, os.Getenv("TARJAMA_MEMORY_CRASH_JOB"), os.Getenv("TARJAMA_MEMORY_CRASH_TOKEN"), os.Getenv("TARJAMA_MEMORY_CRASH_ROOT")); err != nil {
		t.Fatal(err)
	}
	// Commit has returned; kill the client before it can claim or report success.
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	t.Fatal("SIGKILL failed")
}

func TestMemoryRecoveryCommandRejectsProduction(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	if err := DubbingMemoryRecoveryQualificationCommand(context.Background(), nil, []string{"--confirmed-private-copy", id(), id(), "/tmp/checkpoints"}); err == nil {
		t.Fatal("production accepted")
	}
	if err := DubbingMemoryRepinQualificationCommand(context.Background(), nil, []string{"--confirmed-private-copy", id(), id(), "/tmp/checkpoints", id()}); err == nil {
		t.Fatal("production repin accepted")
	}
}

func TestMemoryRecoveryTransactionOnIsolatedPostgres(t *testing.T) {
	for _, initialState := range []string{"failed", "cancelled"} {
		t.Run(initialState, func(t *testing.T) { exerciseMemoryRecoveryTransaction(t, initialState, false) })
	}
	t.Run("retired-pin-repin", func(t *testing.T) { exerciseMemoryRecoveryTransaction(t, "failed", true) })
}

func exerciseMemoryRecoveryTransaction(t *testing.T, initialState string, repin bool) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	root := t.TempDir()
	journal := filepath.Join(t.TempDir(), "old-journal.jsonl")
	if err := os.WriteFile(journal, []byte("{\"event\":\"stopped\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	media := id() + ".mp4"
	oldPin, newPin := id(), id()
	firstToken, newToken := id(), id()
	var job, original string
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, SHA256: sha, Size: 100, Generation: q.Generation}
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2000, Arabic: "نص", French: "Bonjour.", Version: 1}, {ID: "two", Start: 4000, End: 6000, Arabic: "نص", French: "Salut.", Version: 1}, {ID: "three", Start: 8000, End: 10000, Arabic: "نص", French: "Merci.", Version: 1}}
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
	if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	for _, pin := range []struct{ id, state string }{{oldPin, "retired"}, {newPin, "committed"}} {
		if _, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,100,$9)`, pin.id, owner, p.ID, media, p.Generation, p.Version, job, pin.state, sha); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_recoveries(job_id,owner_id,project_id,source_version,generation,original_pin,source_sha256,retry_ordinal,retry_phase,retry_token) VALUES($1,$2,$3,$4,$5,$6,$7,0,'synthesize',$8)`, job, owner, p.ID, p.Version, p.Generation, oldPin, sha, firstToken); err != nil {
		t.Fatal(err)
	}
	paragraphs, err := dubbingParagraphs(p.Segments)
	if err != nil || len(paragraphs) != 3 {
		t.Fatal(paragraphs, err)
	}
	work := DubbingWork{ID: job, Owner: owner, ProjectID: p.ID, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Version: p.Version, Generation: p.Generation, Paragraphs: paragraphs, RecoveryOrdinal: 0, RecoveryPhase: "synthesize", RecoveryToken: firstToken}
	var firstKey string
	for i := 0; i < 2; i++ {
		for _, phase := range []string{"synthesize", "align"} {
			unit := work
			unit.Ordinal = i
			unit.Phase = phase
			key, e := dubbingOperationKey(unit)
			if e != nil {
				t.Fatal(e)
			}
			if i == 0 && phase == "synthesize" {
				firstKey = key
			}
			dir := filepath.Join(root, key)
			if e = os.Mkdir(dir, 0700); e != nil {
				t.Fatal(e)
			}
			name, data := "audio.wav", []byte("synthetic")
			if phase == "align" {
				name = "alignment.json"
				word := "Bonjour"
				if i == 1 {
					word = "Salut"
				}
				data = []byte(`{"words":[{"word":"` + word + `","start":0.1,"end":0.8}]}`)
			}
			if e = os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
				t.Fatal(e)
			}
			sum := sha256.Sum256(data)
			pin := oldPin
			if i == 1 {
				pin = newPin
			}
			cp := DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(sum[:]), SourcePinID: pin, AudioMS: 1000, SourceMS: 2000, TextChars: len([]rune(paragraphs[i].Text)), Acknowledged: true}
			raw, _ := json.Marshal(cp)
			if _, e = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,$2,$3,$4,1,1000,$5,2000)`, job, i, phase, raw, cp.TextChars); e != nil {
				t.Fatal(e)
			}
		}
	}
	failed := work
	failed.Ordinal = 2
	failed.Phase = "synthesize"
	oldKey, err := dubbingOperationKey(failed)
	if err != nil {
		t.Fatal(err)
	}
	remote := id()
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id,retired) VALUES($1,$2,$3,$4,2,'synthesize','tarjama-tts-qwen-4cpu-v1','4482',$5,true)`, oldKey, job, owner, p.ID, remote); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	state, final, cause := "acknowledged", "cancelled", "memory_below_threshold"
	pinStage := "committed"
	remotePin := newPin
	createCount := 0
	commitCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if repin && r.Method == "POST" && r.URL.Path == "/v1/pins" {
			var request sourcePinRequest
			if json.NewDecoder(r.Body).Decode(&request) != nil || request.Key != remotePin || request.ExpectedSHA256 != sha {
				t.Error("invalid pin request")
				http.Error(w, "bad", 400)
				return
			}
			createCount++
			pinStage = "ready"
			if createCount == 1 {
				http.Error(w, "response lost", 503)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"id": remotePin, "owner": owner, "project": p.ID, "media": media, "generation": p.Generation, "size": 100, "sha256": sha, "state": "ready"})
			return
		}
		if repin && r.Method == "POST" && r.URL.Path == "/v1/pins/"+remotePin+"/commit" {
			pinStage = "committed"
			commitCount++
			if commitCount == 1 {
				http.Error(w, "commit response lost", 503)
				return
			}
			w.WriteHeader(204)
			return
		}
		if r.Method != "GET" {
			t.Error("broker mutation")
			http.Error(w, "forbidden", 500)
			return
		}
		if r.URL.Path == "/v1/pins/"+remotePin {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": remotePin, "owner": owner, "project": p.ID, "media": media, "generation": p.Generation, "size": 100, "sha256": sha, "stage": pinStage})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": state, "final_state": final, "error": cause})
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	pinStage = "retired"
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("remotely retired pin accepted")
	}
	pinStage = "committed"
	for _, v := range []string{"client_request", "disk_below_threshold", ""} {
		cause = v
		if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
			t.Fatal("unexpected cause accepted", v)
		}
	}
	cause = "memory_below_threshold"
	final = "failed"
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("wrong final state accepted")
	}
	final = "cancelled"
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='cancelled',message='Doublage annulé' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("user cancellation accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',message='' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='active',lease_until=now()+interval '2 minutes' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("active lease accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{generation}','2'::jsonb) WHERE id=$1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("stale generation accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{generation}','1'::jsonb) WHERE id=$1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET state='retired' WHERE key=$1`, newPin); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err == nil {
		t.Fatal("missing committed pin accepted")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET state='committed' WHERE key=$1`, newPin); err != nil {
		t.Fatal(err)
	}
	if initialState == "cancelled" {
		if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='cancelled',message='Garde mémoire confirmé' WHERE id=$1`, job); err != nil {
			t.Fatal(err)
		}
	}
	if repin {
		if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET state='retired' WHERE key=$1`, newPin); err != nil {
			t.Fatal(err)
		}
		remotePin = id()
		cause = "client_request"
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err == nil {
			t.Fatal("repin accepted non-memory cause")
		}
		var pinCount int
		if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM source_pin_operations WHERE key=$1`, remotePin).Scan(&pinCount); err != nil || pinCount != 0 {
			t.Fatal("refused repin created intent", err)
		}
		cause = "memory_below_threshold"
		if _, err = s.DB.Exec(ctx, `INSERT INTO media_operations(key,job_id,attempt,unit,definition) VALUES('synthetic-pending',$1,1,1,'{}')`, original); err != nil {
			t.Fatal(err)
		}
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err == nil {
			t.Fatal("unreconciled original operation accepted")
		}
		if _, err = s.DB.Exec(ctx, `DELETE FROM media_operations WHERE key='synthetic-pending'`); err != nil {
			t.Fatal(err)
		}
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err == nil {
			t.Fatal("lost response not reported")
		}
		var pinState string
		if err = s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, remotePin).Scan(&pinState); err != nil || pinState != "requested" {
			t.Fatal("intent lost", pinState, err)
		}
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err == nil {
			t.Fatal("lost commit response not reported")
		}
		if err = s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, remotePin).Scan(&pinState); err != nil || pinState != "bound" {
			t.Fatal("bound intent lost", pinState, err)
		}
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err != nil {
			t.Fatal("repin retry", err)
		}
		if err = s.prepareMemoryReplacementPin(ctx, client, job, newToken, root, remotePin); err != nil {
			t.Fatal("repin idempotence", err)
		}
	}
	var before string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,'|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&before); err != nil {
		t.Fatal(err)
	}
	var audit recoveryAudit
	if initialState == "failed" {
		var schema string
		if err = s.DB.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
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
		child := exec.Command(binary, "-test.run=^TestMemoryRecoveryCrashHelper$", "-test.v")
		child.Env = append(os.Environ(), "TARJAMA_MEMORY_CRASH_DSN="+dsn.String(), "TARJAMA_MEMORY_CRASH_BROKER="+server.URL, "TARJAMA_MEMORY_CRASH_JOB="+job, "TARJAMA_MEMORY_CRASH_TOKEN="+newToken, "TARJAMA_MEMORY_CRASH_ROOT="+root)
		if e = child.Run(); e == nil {
			t.Fatal("child was not killed")
		} else if ex, ok := e.(*exec.ExitError); !ok || !ex.Sys().(syscall.WaitStatus).Signaled() || ex.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatal("unexpected child failure", e)
		}
		// Same request after client death, before any worker claims the job.
		audit, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root)
	} else {
		audit, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root)
	}
	if err != nil || audit.NextOrdinal != 2 || audit.NextPhase != "synthesize" {
		t.Fatal(audit, err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err != nil {
		t.Fatal("idempotence", err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, id(), root); err == nil {
		t.Fatal("conflicting token accepted")
	}
	claimed, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.ID != job || claimed.Ordinal != 2 {
		t.Fatal("incorrect claim", claimed.Ordinal)
	}
	if !s.recoveryAllowsHistoricalPin(ctx, claimed, oldPin, remotePin) {
		t.Fatal("verified historical pin no longer usable")
	}
	if s.recoveryAllowsHistoricalPin(ctx, claimed, id(), remotePin) {
		t.Fatal("unknown historical pin accepted")
	}
	prior := claimed
	prior.Ordinal = 0
	prior.Phase = "synthesize"
	got, err := dubbingOperationKey(prior)
	if err != nil || got != firstKey {
		t.Fatal("first retry changed", err)
	}
	next, err := dubbingOperationKey(claimed)
	if err != nil || next == oldKey {
		t.Fatal("new retry key missing", err)
	}
	var units, count int
	if err = s.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_units WHERE job_id=$1),(SELECT count(*) FROM dubbing_memory_retries WHERE job_id=$1)`, job).Scan(&units, &count); err != nil || units != 4 || count != 1 {
		t.Fatal(units, count, err)
	}
	var after string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||phase||checkpoint::text,'|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&after); err != nil || before != after {
		t.Fatal("checkpoints changed", err)
	}
	if contents, err := os.ReadFile(journal); err != nil || string(contents) != "{\"event\":\"stopped\"}\n" {
		t.Fatal("historical journal changed", err)
	}
	// Lost response after the retried synthesis has already committed: the
	// same token must remain idempotent without altering the old four units.
	if err = os.Mkdir(filepath.Join(root, next), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("new synthetic voice")
	if err = os.WriteFile(filepath.Join(root, next, "audio.wav"), data, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	cp := DubbingCheckpoint{ArtifactSHA256: hex.EncodeToString(sum[:]), SourcePinID: remotePin, AudioMS: 1000, SourceMS: 2000, TextChars: len([]rune(paragraphs[2].Text)), Acknowledged: true}
	raw, _ := json.Marshal(cp)
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,2,'synthesize',$2,1,1000,$3,2000)`, job, raw, cp.TextChars); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, newToken, root); err != nil {
		t.Fatal("idempotence after completed retry", err)
	}
}
