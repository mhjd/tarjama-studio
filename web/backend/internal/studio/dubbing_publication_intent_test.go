package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDirectAckSIGKILLHelper(t *testing.T) {
	if os.Getenv("TARJAMA_TEST_KILL_AFTER_ACK") != "1" {
		t.Skip("helper")
	}
	c := &IsolatedClient{URL: os.Getenv("TARJAMA_TEST_BROKER"), Token: "synthetic", HTTP: &http.Client{Timeout: 5 * time.Second}}
	if err := c.action(context.Background(), "synthetic-remote-job", "ack"); err != nil {
		t.Fatal(err)
	}
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
}

func TestDirectPublicationIntentIsDurableFencedAndInvisible(t *testing.T) {
	s, owner, p, _, pins := pinFixture(t)
	ctx := context.Background()
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Width = 320; q.Height = 180; q.Duration = 4000; return nil })
	if err != nil {
		t.Fatal(err)
	}
	w := pinDubbingWork(t, s, owner, p)
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	renderer := &pinFixtureRenderer{}
	unit, err := (PinnedDubbingExecutor{Pins: pins, Renderer: renderer}).Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	pin := renderer.key
	t.Cleanup(func() {
		_ = pins.RequestRetirement(context.Background(), pin)
		_, _ = pins.Advance(context.Background(), pin)
	})
	cp := unit.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil || w.Phase != "assemble" {
		t.Fatal("assemble", err)
	}
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("e", 64)}, time.Second); err == nil {
		t.Fatal("direct render bypassed quarantine publication")
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingOperation(ctx, w, key, directDubbingProfile); err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingRemote(ctx, w, key, "synthetic-remote-job"); err != nil {
		t.Fatal(err)
	}
	project, err := s.Get(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	voice := inputFingerprint{Size: 100, SHA256: strings.Repeat("a", 64)}
	subtitles := inputFingerprint{Size: 200, SHA256: strings.Repeat("b", 64)}
	m := directManifest{Version: 1, Source: inputFingerprint{Size: project.MediaIdentity.Size, SHA256: project.MediaIdentity.SHA256}, Voice: voice, Subtitles: subtitles, SourceMS: 4000, OutputMS: 5000, FPS: "24", Width: 320, Height: 180, Pieces: []directPiece{{SourceStart: 0, SourceEnd: 4000, OutputStart: 0, OutputEnd: 5000}}, Windows: [][]int64{}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("synthetic mp4")
	digest := sha256.Sum256(data)
	in := directPublicationIntent{ID: id(), RenderKey: key, RemoteJobID: "synthetic-remote-job", PinID: pin, Manifest: raw, Voice: voice, Subtitles: subtitles, Output: inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}, OutputMS: 5000, OutputFrames: 120}
	root := t.TempDir()
	if err = os.WriteFile(filepath.Join(root, in.RemoteJobID+".mp4"), data, 0400); err != nil {
		t.Fatal(err)
	}
	a, server := testAPI(t, s)
	a.Config.DubbingQualification = true
	a.Config.DubbingQuarantine = root
	token, csrf := sessionFor(t, s, owner)
	other, _ := fixture(t, s)
	otherToken, otherCSRF := sessionFor(t, s, other)
	url := "/api/projects/" + p.ID + "/doublages/" + w.ID
	if code, _ := call(t, server, token, csrf, "GET", url, nil); code != 404 {
		t.Fatal("uncommitted artifact visible", code)
	}
	for i := 0; i < 2; i++ {
		if err = s.prepareDirectPublication(ctx, w, in); err != nil {
			t.Fatal("idempotent prepare", err)
		}
	}
	var state, leaseHash string
	var saved []byte
	if err = s.DB.QueryRow(ctx, `SELECT state,lease_hash,manifest FROM dubbing_publications WHERE id=$1`, in.ID).Scan(&state, &leaseHash, &saved); err != nil || state != "prepared" || string(saved) != string(raw) || leaseHash == w.Lease {
		t.Fatal("intent not durable/private", err)
	}
	var jobState string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&jobState); err != nil || jobState != "running" {
		t.Fatal("intent exposed output", err)
	}
	// One broker artifact cannot be bound to two publication identities, even
	// if a second caller uses a different render key.
	_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state) SELECT $2,$3,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state FROM dubbing_publications WHERE id=$1`, in.ID, id(), "other-render")
	if err == nil {
		t.Fatal("remote artifact bound to two publication identities")
	}
	changed := in
	changed.Output.Size++
	if err = s.prepareDirectPublication(ctx, w, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("contradictory retry accepted", err)
	}
	changed = in
	changed.OutputFrames++
	if err = s.prepareDirectPublication(ctx, w, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("incorrect frame count accepted", err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err = s.prepareDirectPublication(ctx, w, in); !errors.Is(err, ErrConflict) {
		t.Fatal("stale publication accepted", err)
	}
	if err = s.commitDirectPublication(ctx, w, in, root, 0); !errors.Is(err, ErrConflict) {
		t.Fatal("stale commit accepted", err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version--; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.commitDirectPublication(ctx, w, in, root, 0); !errors.Is(err, ErrConflict) {
		t.Fatal("expired lease committed", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=clock_timestamp()+interval '2 minutes' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.commitDirectPublication(ctx, w, in, root, 1250*time.Millisecond); err != nil {
		t.Fatal("valid commit", err)
	}
	if err = s.commitDirectPublication(ctx, w, in, root, 0); err != nil {
		t.Fatal("lost response replay", err)
	}
	var elapsed, sourceMS int64
	if err = s.DB.QueryRow(ctx, `SELECT elapsed_ms,source_ms FROM dubbing_units WHERE job_id=$1 AND phase='assemble'`, w.ID).Scan(&elapsed, &sourceMS); err != nil || elapsed != 1250 || sourceMS != 4000 {
		t.Fatal("assembly measurement lost or overwritten on replay", elapsed, sourceMS, err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&jobState); err != nil || jobState != "succeeded" {
		t.Fatal("job was not committed", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, in.ID).Scan(&state); err != nil || state != "committed" {
		t.Fatal("publication was not committed", err)
	}
	remoteState := "succeeded"
	broker := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/ack"):
			remoteState = "acknowledged"
			out.WriteHeader(200)
		case req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/handoff"):
			_ = json.NewEncoder(out).Encode(dubbingHandoffReceipt{JobID: in.RemoteJobID, Name: in.RemoteJobID + ".mp4", Size: in.Output.Size, SHA256: in.Output.SHA256})
		case req.Method == "GET":
			_ = json.NewEncoder(out).Encode(remoteOperation{ID: in.RemoteJobID, State: remoteState})
		default:
			out.WriteHeader(404)
		}
	}))
	defer broker.Close()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(binary, "-test.run=^TestDirectAckSIGKILLHelper$", "-test.count=1")
	child.Env = append(os.Environ(), "TARJAMA_TEST_KILL_AFTER_ACK=1", "TARJAMA_TEST_BROKER="+broker.URL)
	if err = child.Run(); err == nil {
		t.Fatal("helper did not die")
	} else if exit, ok := err.(*exec.ExitError); !ok || !exit.Sys().(syscall.WaitStatus).Signaled() || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatal("unexpected helper exit", err)
	}
	brokerClient := &IsolatedClient{URL: broker.URL, Token: "synthetic", HTTP: broker.Client()}
	if err = s.ReconcileDirectPublicationAcks(ctx, brokerClient, root); err != nil {
		t.Fatal("SIGKILL ACK recovery", err)
	}
	var ack bool
	if err = s.DB.QueryRow(ctx, `SELECT acknowledged FROM dubbing_publications WHERE id=$1`, in.ID).Scan(&ack); err != nil || !ack {
		t.Fatal("ACK not durable", err)
	}
	if code, body := call(t, server, token, csrf, "GET", url, nil); code != 200 || string(body) != string(data) {
		t.Fatal("owner download", code, string(body))
	}
	if code, _ := call(t, server, otherToken, otherCSRF, "GET", url, nil); code != 404 {
		t.Fatal("cross-owner download", code)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := call(t, server, token, csrf, "GET", url, nil); code != 404 {
		t.Fatal("stale download", code)
	}
}
