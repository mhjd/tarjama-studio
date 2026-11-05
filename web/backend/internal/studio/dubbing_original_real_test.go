package studio

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Real local FFmpeg rendering in an isolated test only; no broker or models.
func TestAPIOriginalExportBeforeDubbingReal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	api, server := testAPI(t, s)
	api.Config.DubbingQualification = true
	api.Config.DubbingDirectCandidate = true
	media := id() + ".mp4"
	path := filepath.Join(api.Config.Storage, media)
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=320x180:d=3", "-f", "lavfi", "-i", "sine=duration=3", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", "-shortest", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	project, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.Duration = 3000
		q.Width = 320
		q.Height = 180
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2500, Arabic: "مرحبا", French: "Bonjour à tous.", Version: 1}}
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
	if _, err = s.ClaimDubbing(ctx); err == nil {
		t.Fatal("dubbing started before original")
	}
	worker := Worker{Store: s, Config: api.Config, Media: LocalMedia{Test: true}}
	if worked, e := worker.Once(ctx); e != nil || !worked {
		t.Fatal("original rendering failed", e)
	}
	url := "/api/projects/" + p.ID + "/exports/" + original
	if code, body = call(t, server, token, csrf, "GET", url, nil); code != 200 || len(body) < 1000 {
		t.Fatal("original unavailable", code, len(body))
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil || w.ID != job || w.Phase != "synthesize" {
		t.Fatal("dubbing was not queued after original", err)
	}
	if code, body = call(t, server, token, csrf, "GET", url, nil); code != 200 || len(body) < 1000 {
		t.Fatal("original disappeared", code, len(body))
	}
}
