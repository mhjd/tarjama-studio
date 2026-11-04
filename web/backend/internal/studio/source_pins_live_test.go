package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const livePinMedia = "qualification-app.mp4"
const livePinSHA = "823ec724396eebd3be18fb8fa5201d412323c485ebda4532580a8c58ba376dd9"

type pinDropTransport struct {
	base      http.RoundTripper
	drop      bool
	kill      bool
	after     func()
	dropAbort bool
	killAbort bool
}

func (t *pinDropTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(r)
	if err == nil && r.Method == "POST" && r.URL.Path == "/v1/pins" && response.StatusCode == http.StatusCreated {
		if t.after != nil {
			t.after()
			t.after = nil
		}
		if t.kill {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		}
		if t.drop {
			t.drop = false
			response.Body.Close()
			return nil, errors.New("synthetic lost response")
		}
	}
	if err == nil && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/abort") && response.StatusCode == http.StatusOK {
		if t.killAbort {
			_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		}
		if t.dropAbort {
			t.dropAbort = false
			response.Body.Close()
			return nil, errors.New("synthetic lost abort response")
		}
	}
	return response, err
}
func livePinClient(t *testing.T) *IsolatedClient {
	t.Helper()
	if os.Getenv("TARJAMA_SOURCE_PIN_LIVE") != "1" {
		t.Skip("explicit isolated source-pin qualification required")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("test credentials unavailable")
	}
	client, err := NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	return client
}
func livePinStage(t *testing.T, c *IsolatedClient, key string) string {
	t.Helper()
	var data struct {
		Stage string `json:"stage"`
	}
	if err := c.json(context.Background(), "GET", "/v1/pins/"+key, nil, &data); err != nil {
		t.Fatal("cannot verify remote pin state", err)
	}
	return data.Stage
}

// The local journal survives the test process and database schema if cleanup
// fails; it contains only the opaque key, never credentials or media contents.
func livePinJournal(t *testing.T, c *SourcePinCoordinator, key string) {
	t.Helper()
	root := os.Getenv("TARJAMA_PIN_JOURNAL_DIR")
	if root == "" {
		t.Fatal("a persistent private qualification journal is required")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "pending-"+key+".json")
	payload, _ := json.Marshal(map[string]string{"key": key, "media": livePinMedia})
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var remote struct {
			Stage string `json:"stage"`
		}
		err := c.Client.json(ctx, "GET", "/v1/pins/"+key, nil, &remote)
		if err != nil {
			// An unobservable or currently absent creation is canceled by a
			// durable tombstone; never infer safety from GET failure alone.
			if abortErr := c.Client.json(ctx, "POST", "/v1/pins/"+key+"/abort", nil, nil); abortErr == nil {
				err = c.Client.json(ctx, "GET", "/v1/pins/"+key, nil, &remote)
			}
		}
		if err == nil {
			switch remote.Stage {
			case "ready":
				err = c.Client.json(ctx, "POST", "/v1/pins/"+key+"/abort", nil, nil)
			case "committed":
				err = c.Client.json(ctx, "POST", "/v1/pins/"+key+"/retire", nil, nil)
			case "aborted", "retired":
			default:
				err = errors.New("unknown remote stage")
			}
			if err == nil {
				err = c.Client.json(ctx, "GET", "/v1/pins/"+key, nil, &remote)
			}
			if err == nil && remote.Stage != "aborted" && remote.Stage != "retired" {
				err = errors.New("remote source not released")
			}
		}
		if err != nil {
			t.Errorf("cleanup non confirmé ; journal conservé : %s", path)
			return
		}
		if err = os.Remove(path); err != nil {
			t.Errorf("journal removal: %v", err)
		}
	})
}
func livePinFixture(t *testing.T) (*Store, string, Project, *SourcePinCoordinator) {
	t.Helper()
	client := livePinClient(t)
	s := testStore(t)
	owner, p := fixture(t, s)
	_, err := s.Mutate(context.Background(), owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Media = livePinMedia; return nil })
	if err != nil {
		t.Fatal(err)
	}
	return s, owner, p, &SourcePinCoordinator{Store: s, Client: client}
}
func TestSourcePinLiveBackfillLostResponseAndRetirement(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	original := c.Client.HTTP.Transport
	c.Client.HTTP.Transport = &pinDropTransport{base: original, drop: true}
	if _, err = c.Advance(ctx, key); err == nil {
		t.Fatal("expected lost creation response")
	}
	c.Client.HTTP.Transport = original
	if stage := livePinStage(t, c.Client, key); stage != "ready" {
		t.Fatalf("unexpected stage %q", stage)
	}
	state, err := c.Advance(ctx, key)
	if err != nil || state != "retired" {
		t.Fatal(state, err)
	}
	if stage := livePinStage(t, c.Client, key); stage != "retired" {
		t.Fatalf("remote stage %q", stage)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || !currentMediaIdentity(got) || got.MediaIdentity.SHA256 != livePinSHA || got.MediaIdentity.Size != 2200000 {
		t.Fatal("real receipt not bound", err)
	}
}
func TestSourcePinLiveDubbingWorkerAndRetirement(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	work := pinDubbingWork(t, s, owner, p)
	key, err := c.BeginDubbing(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	renderer := &pinFixtureRenderer{}
	unit, err := (PinnedDubbingExecutor{Pins: c, Renderer: renderer}).Prepare(ctx, work)
	if err != nil || renderer.key != key {
		t.Fatal("pin not passed to renderer", err)
	}
	checkpoint := unit.Checkpoint()
	checkpoint.ArtifactSHA256 = strings.Repeat("c", 64)
	if err = s.RecordDubbingUnit(ctx, work, checkpoint, time.Second); err != nil {
		t.Fatal("checkpoint", err)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || !currentMediaIdentity(got) || got.MediaIdentity.SHA256 != livePinSHA {
		t.Fatal("wrong identity", err)
	}
	if err = c.RequestRetirement(ctx, key); err != nil {
		t.Fatal(err)
	}
	state, err := c.Advance(ctx, key)
	if err != nil || state != "retired" {
		t.Fatal(state, err)
	}
	if stage := livePinStage(t, c.Client, key); stage != "retired" {
		t.Fatal("not retired", stage)
	}
}
func TestSourcePinLiveSIGKILLRecovery(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSourcePinCrashHelper$")
	cmd.Env = append(os.Environ(), "TARJAMA_PIN_CRASH_HELPER=1", "TARJAMA_PIN_LIVE=1", "TARJAMA_PIN_TEST_SCHEMA="+s.DB.Config().ConnConfig.RuntimeParams["search_path"], "TARJAMA_PIN_TEST_KEY="+key)
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !exit.ProcessState.Sys().(syscall.WaitStatus).Signaled() {
		t.Fatal("helper not killed", err)
	}
	if stage := livePinStage(t, c.Client, key); stage != "ready" {
		t.Fatalf("pin not ready after crash: %s", stage)
	}
	if pinState(t, s, key) != "requested" {
		t.Fatal("unexpected database state after crash")
	}
	if err = c.ReconcilePending(ctx); err != nil {
		t.Fatal("reconcile", err)
	}
	if pinState(t, s, key) != "retired" || livePinStage(t, c.Client, key) != "retired" {
		t.Fatal("pin not retired")
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || !currentMediaIdentity(got) || got.MediaIdentity.SHA256 != livePinSHA {
		t.Fatal("identity not recovered", err)
	}
}

func TestSourcePinLiveProjectChangeAbortsReceipt(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	original := c.Client.HTTP.Transport
	var mutationErr error
	c.Client.HTTP.Transport = &pinDropTransport{base: original, after: func() {
		_, mutationErr = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Generation++; return nil })
	}}
	state, err := c.Advance(ctx, key)
	c.Client.HTTP.Transport = original
	if mutationErr != nil || err != nil || state != "aborted" {
		t.Fatal("changed project not aborted", state, err, mutationErr)
	}
	if stage := livePinStage(t, c.Client, key); stage != "aborted" {
		t.Fatal("source not aborted", stage)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.MediaIdentity != nil {
		t.Fatal("stale receipt bound", err)
	}
}

func TestSourcePinLiveExplicitAbort(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	var receipt sourcePinReceipt
	if err = c.Client.json(ctx, "POST", "/v1/pins", op.sourcePinRequest, &receipt); err != nil || !validPinReceipt(receipt, op.sourcePinRequest) {
		t.Fatal("receipt", err)
	}
	if err = c.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	state, err := c.Advance(ctx, key)
	if err != nil || state != "aborted" {
		t.Fatal("abort", state, err)
	}
	if stage := livePinStage(t, c.Client, key); stage != "aborted" {
		t.Fatal("remote abort", stage)
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.MediaIdentity != nil {
		t.Fatal("aborted backfill changed project", err)
	}
}

func TestSourcePinLiveExistingIdentityIsVerified(t *testing.T) {
	s, owner, p, c := livePinFixture(t)
	ctx := context.Background()
	_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.MediaIdentity = &MediaIdentity{Name: livePinMedia, Generation: q.Generation, Size: 2200000, SHA256: livePinSHA}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := c.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, c, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil || op.ExpectedSHA256 != livePinSHA {
		t.Fatal("expected hash not transmitted", err)
	}
	state, err := c.Advance(ctx, key)
	if err != nil || state != "retired" {
		t.Fatal(state, err)
	}
	if stage := livePinStage(t, c.Client, key); stage != "retired" {
		t.Fatal("remote pin not retired", stage)
	}
}

func livePinRawStatus(t *testing.T, c *IsolatedClient, method, path string, data any) int {
	t.Helper()
	var raw []byte
	var err error
	if data != nil {
		raw, err = json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(context.Background(), method, c.URL+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		t.Fatal("test broker unavailable")
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestSourcePinLivePreventiveAbortBlocksLateCreation(t *testing.T) {
	s, owner, p, coordinator := livePinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, coordinator, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	if status := livePinRawStatus(t, coordinator.Client, "GET", "/v1/pins/"+key, nil); status != http.StatusNotFound {
		t.Fatal("expected initial 404", status)
	}
	if err = coordinator.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	state, err := coordinator.Advance(ctx, key)
	if err != nil || state != "aborted" || livePinStage(t, coordinator.Client, key) != "aborted" {
		t.Fatal("preventive abort", state, err)
	}
	if status := livePinRawStatus(t, coordinator.Client, "POST", "/v1/pins", op.sourcePinRequest); status != http.StatusConflict {
		t.Fatal("late create not refused", status)
	}
	if livePinStage(t, coordinator.Client, key) != "aborted" {
		t.Fatal("tombstone lost")
	}
	got, err := s.Get(ctx, owner, p.ID)
	if err != nil || got.MediaIdentity != nil {
		t.Fatal("aborted project changed", err)
	}
}

func TestSourcePinLivePreventiveAbortLostResponseRecovers(t *testing.T) {
	s, owner, p, coordinator := livePinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, coordinator, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	if err = coordinator.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	original := coordinator.Client.HTTP.Transport
	coordinator.Client.HTTP.Transport = &pinDropTransport{base: original, dropAbort: true}
	_, err = coordinator.Advance(ctx, key)
	coordinator.Client.HTTP.Transport = original
	if err == nil || pinState(t, s, key) != "abort_requested" {
		t.Fatal("lost response not retained", err)
	}
	if stage := livePinStage(t, coordinator.Client, key); stage != "aborted" {
		t.Fatal("remote tombstone missing", stage)
	}
	if err = coordinator.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "aborted" {
		t.Fatal("abort replay failed", err)
	}
	if status := livePinRawStatus(t, coordinator.Client, "POST", "/v1/pins", op.sourcePinRequest); status != http.StatusConflict {
		t.Fatal("late create not refused", status)
	}
}

func TestSourcePinLiveStaleUnsentRequestIsTombstoned(t *testing.T) {
	s, owner, p, coordinator := livePinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, coordinator, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Generation++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	state, err := coordinator.Advance(ctx, key)
	if err != nil || state != "aborted" || livePinStage(t, coordinator.Client, key) != "aborted" {
		t.Fatal("stale intent not tombstoned", state, err)
	}
	if status := livePinRawStatus(t, coordinator.Client, "POST", "/v1/pins", op.sourcePinRequest); status != http.StatusConflict {
		t.Fatal("late create not refused", status)
	}
}

func TestSourcePinLiveSIGKILLAfterPreventiveAbort(t *testing.T) {
	s, owner, p, coordinator := livePinFixture(t)
	ctx := context.Background()
	key, err := coordinator.BeginBackfill(ctx, owner, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	livePinJournal(t, coordinator, key)
	op, err := scanPin(s.DB.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
	if err != nil {
		t.Fatal(err)
	}
	if err = coordinator.RequestAbort(ctx, key); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSourcePinCrashHelper$")
	cmd.Env = append(os.Environ(), "TARJAMA_PIN_CRASH_HELPER=1", "TARJAMA_PIN_LIVE=1", "TARJAMA_PIN_KILL_ABORT=1", "TARJAMA_PIN_TEST_SCHEMA="+s.DB.Config().ConnConfig.RuntimeParams["search_path"], "TARJAMA_PIN_TEST_KEY="+key)
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !exit.ProcessState.Sys().(syscall.WaitStatus).Signaled() {
		t.Fatal("helper not killed", err)
	}
	if pinState(t, s, key) != "abort_requested" || livePinStage(t, coordinator.Client, key) != "aborted" {
		t.Fatal("wrong state after crash")
	}
	if err = coordinator.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "aborted" {
		t.Fatal("abort recovery failed", err)
	}
	if status := livePinRawStatus(t, coordinator.Client, "POST", "/v1/pins", op.sourcePinRequest); status != http.StatusConflict {
		t.Fatal("late creation accepted", status)
	}
}
