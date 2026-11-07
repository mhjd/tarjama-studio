package studio

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type crashWorkerExecutor struct{ signal string }

func (e crashWorkerExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if err := os.WriteFile(e.signal, []byte(w.ID+"\n"+w.Lease), 0600); err != nil {
		return nil, err
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type restartWorkerExecutor struct{}
type restartWorkerUnit struct{}

type unavailableWorkerExecutor struct{}

type accessDeniedWorkerExecutor struct{}

type excessiveSlowWorkerExecutor struct{}

func (excessiveSlowWorkerExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return nil, errDubbingExcessiveSlowdown
}

func TestDubbingWorkerExplainsExcessiveSlowdown(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, _ := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: excessiveSlowWorkerExecutor{}, Heartbeat: time.Second}
	worked, err := worker.Once(ctx)
	if !worked || !errors.Is(err, errDubbingExcessiveSlowdown) {
		t.Fatal("slowdown not reported", err)
	}
	var state, message string
	var units int
	if err = s.DB.QueryRow(ctx, `SELECT state,message,(SELECT count(*) FROM dubbing_units WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&state, &message, &units); err != nil || state != "failed" || message != errDubbingExcessiveSlowdown.Error() || units != 0 {
		t.Fatal("failure message or state incorrect", state, message, units, err)
	}
}

func (accessDeniedWorkerExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return nil, brokerError(403)
}

func (unavailableWorkerExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return nil, &ProviderError{Public: "Courtier temporairement indisponible", Temporary: true}
}

func TestDubbingWorkerRetriesTemporaryBrokerFailure(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, _ := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: unavailableWorkerExecutor{}, Heartbeat: time.Second}
	worked, err := worker.Once(ctx)
	var unavailable *ProviderError
	if !worked || !errors.As(err, &unavailable) || !unavailable.Temporary {
		t.Fatalf("expected temporary failure, got worked=%v error=%v", worked, err)
	}
	var state string
	var units int
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&state); err != nil || state != "running" {
		t.Fatalf("temporary failure must preserve the job: state=%q error=%v", state, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, w.ID).Scan(&units); err != nil || units != 0 {
		t.Fatal("incomplete unit published", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker.Executor = restartWorkerExecutor{}
	worked, err = worker.Once(ctx)
	if err != nil || !worked {
		t.Fatalf("retry after lease expiry: worked=%v error=%v", worked, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1 AND phase='synthesize'`, w.ID).Scan(&units); err != nil || units != 1 {
		t.Fatal("unit not committed exactly once", err)
	}
}

func TestDubbingWorkerPreservesWorkWhenIdentityRotates(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, _ := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if !errors.Is(brokerError(401), errIsolatedAccessDenied) || !errors.Is(brokerError(403), errIsolatedAccessDenied) {
		t.Fatal("identity refusal not classified")
	}
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: accessDeniedWorkerExecutor{}, Heartbeat: time.Second}
	worked, err := worker.Once(ctx)
	if !worked || !errors.Is(err, errIsolatedAccessDenied) {
		t.Fatal("refusal not preserved", err)
	}
	var state, message string
	if err = s.DB.QueryRow(ctx, `SELECT state,message FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&state, &message); err != nil || state != "running" || !strings.Contains(message, "reprise automatique") {
		t.Fatal("waiting state missing", state, message, err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker.Executor = restartWorkerExecutor{}
	if worked, err = worker.Once(ctx); err != nil || !worked {
		t.Fatal("retry failed", err)
	}
	var units int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, w.ID).Scan(&units); err != nil || units != 1 {
		t.Fatal("checkpoint repeated", err)
	}
}

func (restartWorkerExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return restartWorkerUnit{}, nil
}
func (restartWorkerUnit) Checkpoint() DubbingCheckpoint {
	return DubbingCheckpoint{ArtifactSHA256: strings.Repeat("a", 64), AudioMS: 1000}
}
func (restartWorkerUnit) Acknowledge(context.Context) error { return nil }

func TestCrashDubbingWorkerHelper(t *testing.T) {
	if os.Getenv("TARJAMA_WORKER_CRASH_CHILD") != "1" {
		t.Skip("helper")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = os.Getenv("TARJAMA_WORKER_CRASH_SCHEMA")
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	w := DubbingWorker{Store: &Store{pool}, Executor: crashWorkerExecutor{signal: os.Getenv("TARJAMA_WORKER_CRASH_SIGNAL")}, Heartbeat: time.Second}
	_, err = w.Once(ctx)
	t.Fatalf("worker ended without kill: %v", err)
}

// This kills the complete qualification worker process during a unit. Its
// PostgreSQL database remains alive. It does not simulate a broker or node crash.
func TestDubbingWorkerSIGKILLReclaimsExpiredLease(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, _ := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	var schema string
	if err := s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	signal := filepath.Join(t.TempDir(), "worker-started")
	child := exec.Command(binary, "-test.run=^TestCrashDubbingWorkerHelper$", "-test.count=1")
	child.Env = append(os.Environ(), "TARJAMA_WORKER_CRASH_CHILD=1", "TARJAMA_WORKER_CRASH_SCHEMA="+schema, "TARJAMA_WORKER_CRASH_SIGNAL="+signal)
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_, _ = child.Process.Wait()
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	var data []byte
	for time.Now().Before(deadline) {
		data, err = os.ReadFile(signal)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	parts := strings.Split(string(data), "\n")
	if len(parts) != 2 || parts[0] != w.ID || parts[1] == "" {
		t.Fatal("worker did not claim the synthetic job")
	}
	if err = child.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err == nil {
		t.Fatal("worker did not die")
	} else if status, ok := err.(*exec.ExitError); !ok || !status.Sys().(syscall.WaitStatus).Signaled() || status.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatal("unexpected termination", err)
	}
	var units int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, w.ID).Scan(&units); err != nil || units != 0 {
		t.Fatal("incomplete unit published", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: restartWorkerExecutor{}, Heartbeat: time.Second}
	worked, err := worker.Once(ctx)
	if err != nil || !worked {
		t.Fatal("worker restart", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1 AND phase='synthesize'`, w.ID).Scan(&units); err != nil || units != 1 {
		t.Fatal("unit not committed exactly once", err)
	}
	stale := w
	stale.Lease = parts[1]
	if s.HeartbeatDubbing(ctx, stale) {
		t.Fatal("old lease revived")
	}
}
