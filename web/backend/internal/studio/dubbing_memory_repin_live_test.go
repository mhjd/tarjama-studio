package studio

// Admin-only: run on a disposable restored copy and private mTLS broker.
// This test creates one reserved pin and queues no worker. It is skipped by
// default and must not be pointed at the original pilot or public services.
import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestMemoryRecoveryRepinLiveCopy(t *testing.T) {
	if os.Getenv("TARJAMA_MEMORY_LIVE_CONFIRMED") != "private-copy-workers-gated" {
		t.Skip("private live copy not explicitly supplied")
	}
	if os.Getenv("APP_MODE") != "test" {
		t.Fatal("test mode required")
	}
	dsn, job, token, pin, root, journal := os.Getenv("TARJAMA_MEMORY_COPY_DSN"), os.Getenv("TARJAMA_MEMORY_JOB"), os.Getenv("TARJAMA_MEMORY_TOKEN"), os.Getenv("TARJAMA_MEMORY_PIN"), os.Getenv("TARJAMA_MEMORY_CHECKPOINT_ROOT"), os.Getenv("TARJAMA_MEMORY_OLD_JOURNAL")
	if dsn == "" || !pinIDPattern.MatchString(job) || !pinIDPattern.MatchString(token) || !pinIDPattern.MatchString(pin) || !filepath.IsAbs(root) || !filepath.IsAbs(journal) {
		t.Fatal("private fixture parameters invalid")
	}
	ctx := context.Background()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	var database, schema string
	if err = s.DB.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&database, &schema); err != nil || database != "qualification" || !recoverySchemaPattern.MatchString(schema) {
		t.Fatal("private database required")
	}
	// A migration is intentionally not performed by this test.
	var before, after string
	var count int
	if err = s.DB.QueryRow(ctx, `SELECT count(*),md5(string_agg(ordinal::text||phase||checkpoint::text,'|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count, &before); err != nil || count != 78 {
		t.Fatal("expected 78 checkpoints", err)
	}
	old, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal("journal unavailable")
	}
	digest := sha256.Sum256(old)
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		t.Fatal(err)
	}
	client, err := (qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}).client()
	if err != nil {
		t.Fatal(err)
	}
	defer client.HTTP.CloseIdleConnections()
	if err = s.prepareMemoryReplacementPin(ctx, client, job, token, root, pin); err != nil {
		t.Fatal("repin failed", err)
	}
	if err = s.prepareMemoryReplacementPin(ctx, client, job, token, root, pin); err != nil {
		t.Fatal("repin idempotence failed", err)
	}
	audit, err := s.prepareMemoryRecovery(ctx, client, job, token, root)
	if err != nil || audit.NextOrdinal != 39 || audit.NextPhase != "synthesize" {
		t.Fatal("recovery failed", err)
	}
	if _, err = s.prepareMemoryRecovery(ctx, client, job, token, root); err != nil {
		t.Fatal("recovery idempotence failed", err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, job).Scan(&state); err != nil || state != "queued" {
		t.Fatal("wrong job state", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*),md5(string_agg(ordinal::text||phase||checkpoint::text,'|' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count, &after); err != nil || count != 78 || before != after {
		t.Fatal("checkpoints changed", err)
	}
	current, err := os.ReadFile(journal)
	if err != nil || sha256.Sum256(current) != digest {
		t.Fatal("old journal changed")
	}
	fmt.Println("PASS_PRIVATE_MEMORY_REPIN_RECOVERY_78_NO_WORKER")
}
