package studio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
)

type publishUnit struct{ path, sha string }

func (u publishUnit) Checkpoint() DubbingCheckpoint     { return DubbingCheckpoint{ArtifactSHA256: u.sha} }
func (u publishUnit) ArtifactPath() string              { return u.path }
func (u publishUnit) Acknowledge(context.Context) error { return nil }

type publishExecutor struct{ unit PreparedDubbingUnit }

func (e publishExecutor) Prepare(context.Context, DubbingWork) (PreparedDubbingUnit, error) {
	return e.unit, nil
}
func TestDubbingPublishingIsPrivateAndIdempotent(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "input")
	if err := os.WriteFile(source, []byte("result"), 0600); err != nil {
		t.Fatal(err)
	}
	fp, err := fingerprint(source, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	storage := filepath.Join(root, "storage")
	exec := DubbingPublishingExecutor{Next: publishExecutor{unit: publishUnit{path: source, sha: fp.SHA256}}, Storage: storage}
	work := DubbingWork{ID: "qualification-job", Phase: "assemble"}
	for i := 0; i < 2; i++ {
		if _, err = exec.Prepare(context.Background(), work); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(storage, work.ID+".mp4"))
	if err != nil || string(got) != "result" {
		t.Fatal("fichier incorrect", err)
	}
	if err = os.WriteFile(source, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = exec.Prepare(context.Background(), work); err == nil {
		t.Fatal("résultat modifié accepté")
	}
	got, err = os.ReadFile(filepath.Join(storage, work.ID+".mp4"))
	if err != nil || string(got) != "result" {
		t.Fatal("fichier écrasé", err)
	}
	link := filepath.Join(root, "link")
	if err = os.Symlink(filepath.Join(storage, work.ID+".mp4"), link); err != nil {
		t.Fatal(err)
	}
	exec.Next = publishExecutor{unit: publishUnit{path: link, sha: fp.SHA256}}
	work.ID = "other-job"
	if _, err = exec.Prepare(context.Background(), work); err == nil {
		t.Fatal("lien symbolique accepté")
	}
}

func TestDubbingDownloadIsOwnerAndVersionFenced(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	other, _ := fixture(t, s)
	a, server := testAPI(t, s)
	token, csrf := sessionFor(t, s, owner)
	otherToken, otherCSRF := sessionFor(t, s, other)
	var job string
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		for i := range q.Segments {
			q.Segments[i].French = "Bonjour."
		}
		if err := enqueue(ctx, tx, owner, *q, "export_fr_low"); err != nil {
			return err
		}
		var original string
		if err := tx.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", q.ID).Scan(&original); err != nil {
			return err
		}
		if err := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT id FROM dubbing_jobs WHERE project_id=$1", q.ID).Scan(&job); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE dubbing_jobs SET state='succeeded' WHERE id=$1", job)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(a.Config.Storage, job+".mp4"), []byte("doublage"), 0600); err != nil {
		t.Fatal(err)
	}
	path := "/api/projects/" + p.ID + "/doublages/" + job
	code, body := call(t, server, token, csrf, "GET", path, nil)
	if code != 200 || string(body) != "doublage" {
		t.Fatal(code, string(body))
	}
	code, _ = call(t, server, otherToken, otherCSRF, "GET", path, nil)
	if code != 404 {
		t.Fatal("autre utilisateur", code)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	code, _ = call(t, server, token, csrf, "GET", path, nil)
	if code != 404 {
		t.Fatal("résultat périmé", code)
	}
}

func TestPinnedDubbingUnitPreservesPrivateArtifactPath(t *testing.T) {
	wrapped := pinnedDubbingUnit{PreparedDubbingUnit: publishUnit{path: "/private/result.mp4", sha: "digest"}, key: "pinned"}
	if wrapped.ArtifactPath() != "/private/result.mp4" || wrapped.Checkpoint().SourcePinID != "pinned" {
		t.Fatal("pin wrapper lost artifact or source identity")
	}
}
