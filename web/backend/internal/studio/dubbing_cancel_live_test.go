package studio

import (
	"context"
	"github.com/jackc/pgx/v5"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDubbingCancelRunningLive(t *testing.T) {
	if os.Getenv("TARJAMA_LOCAL_TTS_TEST") != "1" {
		t.Skip("qualification locale explicite requise")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("jeton absent")
	}
	c, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	s := realConferenceStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	owner, p := fixture(t, s)
	var job string
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		for i := range q.Segments {
			q.Segments[i].French = "Ceci est une phrase de test pour vérifier une annulation pendant la synthèse."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); err != nil {
			return err
		}
		if err := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT id FROM dubbing_jobs WHERE project_id=$1", q.ID).Scan(&job)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("preserving job and remote diagnostics job=%s", job)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		_ = s.CancelDubbing(cleanup, owner, p.ID, job)
		for cleanup.Err() == nil {
			_ = s.ReconcileDubbingOperations(cleanup, c)
			var pending bool
			if s.DB.QueryRow(cleanup, "SELECT EXISTS(SELECT 1 FROM dubbing_operations WHERE job_id=$1 AND NOT retired)", job).Scan(&pending) != nil || !pending {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	models := &BrokerDubbingExecutor{Operations: s, Client: c, Root: t.TempDir(), Poll: 200 * time.Millisecond, LoadCheckpoint: s.LoadDubbingCheckpoint}
	worker := DubbingWorker{Store: s, Executor: models, Heartbeat: 200 * time.Millisecond, Broker: c}
	workerCtx, stopWorker := context.WithCancel(ctx)
	defer stopWorker()
	done := make(chan error, 1)
	go func() { done <- RunDubbingWorker(workerCtx, &worker) }()
	var remote string
	for {
		err = s.DB.QueryRow(ctx, "SELECT remote_id FROM dubbing_operations WHERE job_id=$1", job).Scan(&remote)
		if err == nil && remote != "" {
			status, e := c.status(ctx, remote)
			if e == nil && status.State == "running" {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("synthèse non démarrée")
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Logf("qualification job=%s remote=%s", job, remote)
	if err = s.CancelDubbing(ctx, owner, p.ID, job); err != nil {
		t.Fatal(err)
	}
	for {
		var retired bool
		if err = s.DB.QueryRow(ctx, "SELECT retired FROM dubbing_operations WHERE job_id=$1", job).Scan(&retired); err != nil {
			t.Fatal(err)
		}
		if retired {
			break
		}
		select {
		case err = <-done:
			t.Fatal("worker arrêté avant nettoyage", err)
		case <-ctx.Done():
			t.Fatal("nettoyage distant non confirmé")
		case <-time.After(200 * time.Millisecond):
		}
	}
	stopWorker()
	select {
	case err = <-done:
		if err != nil {
			t.Fatal("arrêt worker", err)
		}
	case <-ctx.Done():
		t.Fatal("arrêt worker non observé")
	}

	var state string
	var count int
	if err = s.DB.QueryRow(ctx, "SELECT state,(SELECT count(*) FROM dubbing_units WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1", job).Scan(&state, &count); err != nil || state != "cancelled" || count != 0 {
		t.Fatal("état ou checkpoint invalide", state, count, err)
	}
}
