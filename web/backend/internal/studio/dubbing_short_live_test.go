package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var errInjectedAck = errors.New("interruption simulée avant ACK")

type failAckUnit struct{ PreparedDubbingUnit }

func (f failAckUnit) Acknowledge(context.Context) error { return errInjectedAck }

type failOnceExecutor struct {
	next     DubbingUnitExecutor
	injected bool
}

func (f *failOnceExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	unit, err := f.next.Prepare(ctx, w)
	if err != nil {
		return nil, err
	}
	if w.Phase == "synthesize" && !f.injected {
		f.injected = true
		return failAckUnit{unit}, nil
	}
	return unit, nil
}

// Isolated project using a short existing clip and aligned transcript. This
// checks the engineering path, not linguistic or audiovisual quality.
func TestDubbingShortLive(t *testing.T) {
	if os.Getenv("TARJAMA_LOCAL_TTS_TEST") != "1" {
		t.Skip("qualification locale explicite requise")
	}
	fixturePath := os.Getenv("TARJAMA_SOURCE_FIXTURE")
	source, err := os.ReadFile(fixturePath)
	if err != nil || len(source) == 0 || len(source) > 32<<20 {
		t.Fatal("fixture indisponible")
	}
	segmentRaw, err := os.ReadFile(os.Getenv("TARJAMA_SEGMENTS_FIXTURE"))
	if err != nil {
		t.Fatal("segments de qualification absents")
	}
	var segments []Segment
	if json.Unmarshal(segmentRaw, &segments) != nil || len(segments) == 0 {
		t.Fatal("segments de qualification invalides")
	}
	offset := segments[0].Start
	for i := range segments {
		segments[i].Start -= offset
		segments[i].End -= offset
	}
	duration := segments[len(segments)-1].End
	if duration != 17380 {
		t.Fatal("durée fixture inattendue")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("jeton indisponible")
	}
	client, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	s := testStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	owner, p := fixture(t, s)
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	media := "source-" + p.ID + ".mp4"
	if err = os.WriteFile(filepath.Join(root, media), source, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Media = media
		q.Duration = 17380
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Segments = segments
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	api, server := testAPI(t, s)
	api.Config.Storage = root
	api.Config.DubbingQualification = true
	tokenSession, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, tokenSession, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": p.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatalf("demande export %d: %s", code, string(body))
	}
	var original string
	if err = s.DB.QueryRow(ctx, "SELECT id FROM jobs WHERE project_id=$1", p.ID).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, "UPDATE jobs SET state='succeeded' WHERE id=$1", original); err != nil {
		t.Fatal(err)
	}
	originalPath := filepath.Join(root, original+".mp4")
	if err = os.WriteFile(originalPath, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	loader := &ShortDubbingInputs{Store: s, Storage: root, Cache: cache}
	models := &BrokerDubbingExecutor{Operations: s, Client: client, Root: cache, Poll: time.Second, LoadCheckpoint: s.LoadDubbingCheckpoint}
	mediaExecutor := &BrokerDubbingMediaExecutor{Operations: s, Client: client, Root: cache, Poll: time.Second, LoadInputs: loader.Load}
	router := DubbingExecutorRouter{Models: models, Media: mediaExecutor}
	fault := &failOnceExecutor{next: router}
	worker := DubbingWorker{Store: s, Executor: DubbingPublishingExecutor{Next: fault, Storage: root}, Heartbeat: 5 * time.Second, Broker: client}
	worked, err := worker.Once(ctx)
	if !worked || !errors.Is(err, errInjectedAck) {
		t.Fatal("interruption non simulée", err)
	}
	// Reconstruct every client and executor from the same durable DB/cache:
	// no in-memory state from the interrupted worker is reused.
	freshClient, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	freshLoader := &ShortDubbingInputs{Store: s, Storage: root, Cache: cache}
	freshModels := &BrokerDubbingExecutor{Operations: s, Client: freshClient, Root: cache, Poll: time.Second, LoadCheckpoint: s.LoadDubbingCheckpoint}
	freshMedia := &BrokerDubbingMediaExecutor{Operations: s, Client: freshClient, Root: cache, Poll: time.Second, LoadInputs: freshLoader.Load}
	freshRouter := DubbingExecutorRouter{Models: freshModels, Media: freshMedia}
	worker = DubbingWorker{Store: s, Executor: DubbingPublishingExecutor{Next: freshRouter, Storage: root}, Heartbeat: 5 * time.Second, Broker: freshClient}
	for i := 0; i < 4; i++ {
		worked, err := worker.Once(ctx)
		if err != nil || !worked {
			t.Fatalf("phase %d: %v", i, err)
		}
		data, err := os.ReadFile(originalPath)
		if err != nil || string(data) != "original" {
			t.Fatal("export original modifié", err)
		}
		code, body := call(t, server, tokenSession, csrf, "GET", "/api/projects/"+p.ID+"/exports/"+original, nil)
		if code != 200 || string(body) != "original" {
			t.Fatalf("export original indisponible: %d", code)
		}
	}
	jobs, err := s.DubbingJobs(ctx, owner, p.ID)
	if err != nil || len(jobs) != 1 || jobs[0].State != "succeeded" {
		t.Fatal("travail incomplet", err)
	}
	if fp, err := fingerprint(filepath.Join(root, jobs[0].ID+".mp4"), 8<<20); err != nil || !validSHA(fp.SHA256) {
		t.Fatal("vidéo doublée absente", err)
	}
	code, body = call(t, server, tokenSession, csrf, "GET", "/api/projects/"+p.ID+"/doublages/"+jobs[0].ID, nil)
	if code != 200 || len(body) == 0 {
		t.Fatalf("téléchargement doublage indisponible: %d", code)
	}
}
