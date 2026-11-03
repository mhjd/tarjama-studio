package studio

import (
	"context"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDubbingVideoExpiresWithoutDeletingTextsOrOriginal(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	root := t.TempDir()
	var dub, original string
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		for i := range q.Segments {
			q.Segments[i].French = "Texte conservé."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE jobs SET state='succeeded',updated_at=now() WHERE id=$1", original); err != nil {
			return err
		}
		if err := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM dubbing_jobs WHERE project_id=$1", q.ID).Scan(&dub); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE dubbing_jobs SET state='succeeded',updated_at=now()-interval '8 days' WHERE id=$1", dub)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, dub+".mp4"), []byte("dub"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, original+".mp4"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = s.ExpireVideos(ctx, root, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(root, dub+".mp4")); !os.IsNotExist(err) {
		t.Fatal("vidéo conservée", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, original+".mp4")); err != nil || string(data) != "original" {
		t.Fatal("original supprimé", err)
	}
	p2, err := s.Get(ctx, owner, p.ID)
	if err != nil || p2.Segments[0].French != "Texte conservé." {
		t.Fatal("texte perdu", err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, "SELECT state FROM dubbing_jobs WHERE id=$1", dub).Scan(&state); err != nil || state != "expired" {
		t.Fatal(state, err)
	}
}
