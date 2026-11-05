package studio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Exercises the actual database-backed worker scheduler, with a synthetic
// executor and original-export completion. It does not exercise a real broker.
func TestAPIWorkerCrashRecoveryAndCancellation(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	api, server := testAPI(t, s)
	api.Config.DubbingQualification = true
	api.Config.DubbingDirectCandidate = true
	media := id() + ".mp4"
	if err := os.WriteFile(filepath.Join(api.Config.Storage, media), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.Duration = 4000
		q.Segments = []Segment{{ID: "one", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour.", Version: 1}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": project.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatal(code, string(body))
	}
	var job, original string
	if err = s.DB.QueryRow(ctx, `SELECT id,original_job FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job, &original); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); err != nil {
		t.Fatal(err)
	}
	var schema string
	if err = s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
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
	var raw []byte
	for time.Now().Before(deadline) {
		raw, err = os.ReadFile(signal)
		if err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	parts := strings.Split(string(raw), "\n")
	if len(parts) != 2 || parts[0] != job || parts[1] == "" {
		t.Fatal("worker failed to claim API job", err)
	}
	if err = child.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err == nil {
		t.Fatal("worker survived SIGKILL")
	}
	var count int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial checkpoint", count, err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: restartWorkerExecutor{}, Heartbeat: time.Second}
	if worked, err := worker.Once(ctx); err != nil || !worked {
		t.Fatal("reclaim", worked, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1 AND phase='synthesize'`, job).Scan(&count); err != nil || count != 1 {
		t.Fatal("checkpoint", count, err)
	}
	code, body = call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/doublages/"+job+"/cancel", nil)
	if code != 204 {
		t.Fatal("cancel", code, string(body))
	}
	if worked, err := worker.Once(ctx); err != nil || worked {
		t.Fatal("cancelled work restarted", worked, err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, job).Scan(&state); err != nil || state != "cancelled" {
		t.Fatal(state, err)
	}
	if code, _ = call(t, server, token, csrf, "GET", "/api/projects/"+p.ID+"/doublages/"+job, nil); code != 404 {
		t.Fatal("cancelled result visible", code)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, original).Scan(&state); err != nil || state != "succeeded" {
		t.Fatal("original changed", state, err)
	}
}
