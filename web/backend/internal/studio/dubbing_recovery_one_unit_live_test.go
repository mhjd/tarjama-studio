package studio

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPrivateRecoveryOneRealUnit is intentionally opt-in and can mutate only
// the disposable qualification database and its private working checkpoint PVC.
// It executes exactly one worker unit and leaves all evidence for the operator.
func TestPrivateRecoveryOneRealUnit(t *testing.T) {
	if os.Getenv("TARJAMA_RECOVERY_ONE_UNIT") != "confirmed-private-qualification" {
		t.Skip("explicit private qualification required")
	}
	if os.Getenv("APP_MODE") != "test" || os.Getenv("TARJAMA_DUBBING_QWEN_PROFILE") != "tarjama-tts-qwen-4cpu-v1" {
		t.Fatal("unexpected qualification mode or model profile")
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs("/delivery", &fs); err != nil || fs.Bavail*uint64(fs.Bsize) <= 11<<30 {
		t.Fatal("disk reserve preflight failed")
	}
	mem, err := os.Open("/proc/meminfo")
	if err != nil {
		t.Fatal("memory preflight unavailable")
	}
	var available uint64
	scanner := bufio.NewScanner(mem)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "MemAvailable:" {
			available, _ = strconv.ParseUint(fields[1], 10, 64)
			break
		}
	}
	mem.Close()
	if available < 3932160 {
		t.Fatal("memory headroom below 3.75 GiB")
	}
	dsn := os.Getenv("TARJAMA_RECOVERY_COPY_DSN")
	token := os.Getenv("TARJAMA_RECOVERY_TOKEN")
	if dsn == "" || !pinIDPattern.MatchString(token) {
		t.Fatal("qualification DSN or recovery token missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal("qualification database unavailable")
	}
	defer s.DB.Close()
	var db, schema string
	if err = s.DB.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&db, &schema); err != nil || db != "qualification" || schema != "test_0854aafda71fef1cbda41f5ae1221908" {
		t.Fatal("incorrect isolated database")
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal("qualification migration", err)
	}
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Address != "https://10.42.0.1:40007" || cfg.Socket != "" || !cfg.SafePinRetirement || cfg.CheckpointRoot != "/journal/checkpoints" || cfg.QuarantineRoot != "/delivery" || cfg.AudioDeliveryRoot != "/delivery" {
		t.Fatal("unexpected private broker, pin retirement or mounts")
	}
	client, err := (qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}).client()
	if err != nil {
		t.Fatal(err)
	}
	defer client.HTTP.CloseIdleConnections()
	const job = "955d0ec1fa2ba59703cd6d166046e6af"
	const sourceSHA = "81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"
	var oldPin, oldSHA, before string
	if err = s.DB.QueryRow(ctx, `SELECT key,sha256 FROM source_pin_operations WHERE job_id=$1 AND state='retired'`, job).Scan(&oldPin, &oldSHA); err != nil || oldSHA != sourceSHA {
		t.Fatal("historic source pin not verified", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||':'||phase||':'||checkpoint::text, '|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&before); err != nil {
		t.Fatal(err)
	}
	audit, err := s.prepareCancelledRecovery(ctx, client, job, token, cfg.CheckpointRoot)
	if err != nil {
		t.Fatal("preparation refused", err)
	}
	if audit.Synthesized != 34 || audit.Aligned != 34 || audit.NextOrdinal != 34 || audit.NextPhase != "synthesize" {
		t.Fatal("unexpected recovery prefix", audit)
	}
	worker, err := NewDubbingWorkerCandidate(s, cfg)
	if err != nil {
		t.Fatal("worker configuration", err)
	}
	did, err := worker.Once(ctx)
	if err != nil || !did {
		t.Fatal("single worker unit failed; preserve database and remote evidence", err)
	}
	var state, phase string
	var count, ordinal int
	var checkpointRaw []byte
	if err = s.DB.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM dubbing_units WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1`, job).Scan(&state, &count); err != nil || state != "queued" || count != 69 {
		t.Fatal("unexpected post-unit job state", state, count, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 AND ordinal=34 AND phase='synthesize'`, job).Scan(&ordinal, &phase, &checkpointRaw); err != nil {
		t.Fatal(err)
	}
	var cp DubbingCheckpoint
	if json.Unmarshal(checkpointRaw, &cp) != nil || !pinIDPattern.MatchString(cp.SourcePinID) || cp.SourcePinID == oldPin || !cp.Acknowledged || !validSHA(cp.ArtifactSHA256) {
		t.Fatal("new checkpoint not fully validated")
	}
	var newState, newSHA string
	if err = s.DB.QueryRow(ctx, `SELECT state,sha256 FROM source_pin_operations WHERE key=$1 AND job_id=$2`, cp.SourcePinID, job).Scan(&newState, &newSHA); err != nil || newState != "committed" || newSHA != sourceSHA {
		t.Fatal("new source pin mismatch", err)
	}
	var after string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(ordinal::text||':'||phase||':'||checkpoint::text, '|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1 AND ordinal<34`, job).Scan(&after); err != nil || after != before {
		t.Fatal("prior checkpoints changed", err)
	}
	var identity DubbingWork
	var inputRaw []byte
	if err = s.DB.QueryRow(ctx, `SELECT owner_id,project_id,voice_id,quality,recipe,source_version,generation,input FROM dubbing_jobs WHERE id=$1`, job).Scan(&identity.Owner, &identity.ProjectID, &identity.Voice, &identity.Quality, &identity.Recipe, &identity.Version, &identity.Generation, &inputRaw); err != nil {
		t.Fatal(err)
	}
	identity.ID = job
	var input struct {
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}
	if json.Unmarshal(inputRaw, &input) != nil {
		t.Fatal("invalid snapshot")
	}
	identity.Paragraphs = input.Paragraphs
	rows, err := s.DB.Query(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 AND ordinal<34 ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 ELSE 1 END`, job)
	if err != nil {
		t.Fatal(err)
	}
	var historical []recoveryCheckpoint
	for rows.Next() {
		var row recoveryCheckpoint
		var raw []byte
		if err = rows.Scan(&row.Ordinal, &row.Phase, &raw); err != nil {
			break
		}
		if json.Unmarshal(raw, &row.Checkpoint) != nil {
			err = ErrConflict
			break
		}
		historical = append(historical, row)
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		t.Fatal("historical checkpoint query failed")
	}
	audited, err := auditCancelledTakes(identity, oldPin, cfg.CheckpointRoot, historical)
	if err != nil || audited.Synthesized != 34 || audited.Aligned != 34 {
		t.Fatal("historical files changed", err)
	}
	if strings.TrimSpace(phase) != "synthesize" || ordinal != 34 {
		t.Fatal("wrong phase executed")
	}
	t.Log("PASS_PRIVATE_RECOVERY_ONE_UNIT: previous 68 checkpoints unchanged, new pin committed, only ordinal 34 synthesized and acknowledged; no render")
}
