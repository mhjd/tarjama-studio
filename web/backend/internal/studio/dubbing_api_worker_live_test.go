package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// This child runs the same runtime factory and supervisor as dubbing-worker;
// its only test-specific substitution is the isolated PostgreSQL search_path.
func TestLiveAPIWorkerChild(t *testing.T) {
	if os.Getenv("TARJAMA_INTEGRATED_CHILD") != "1" {
		t.Skip("private worker child")
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test database")
	}
	schema := os.Getenv("TARJAMA_INTEGRATED_SCHEMA")
	if !strings.HasPrefix(schema, "test_") || !safeID.MatchString(schema) {
		t.Fatal("invalid isolated schema")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer pool.Close()
	runtime, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		t.Fatal(err)
	}
	if err = RunDubbingWorkerRefreshing(context.Background(), func() (*DubbingWorker, error) { return NewDubbingWorkerCandidate(&Store{pool}, runtime) }); err != nil {
		t.Fatal(err)
	}
}

// This is intentionally opt-in and uses only a synthetic 6 s fixture, a private
// broker, and a dedicated isolated database. It never runs against user data.
func TestLiveAPIWorkerRealModelsSIGKILL(t *testing.T) {
	if os.Getenv("TARJAMA_INTEGRATED_LIVE") != "1" {
		t.Skip("explicit private qualification required")
	}
	journal, fixture := os.Getenv("TARJAMA_INTEGRATED_JOURNAL"), os.Getenv("TARJAMA_INTEGRATED_FIXTURE")
	if !filepath.IsAbs(journal) || !filepath.IsAbs(fixture) {
		t.Fatal("private journal and fixture required")
	}
	if _, err := LoadDubbingRuntimeCandidate(); err != nil {
		t.Fatal(err)
	}
	const media = "aabbccddeeff00112233445566778899.mp4"
	const expected = "e526c9dfae9551a6d4bb9a3544d8b2b3ae10baa9e9ffdac3c9a4bcfbf2d31701"
	source, err := os.ReadFile(fixture)
	if err != nil || len(source) != 228806 {
		t.Fatal("synthetic source missing or wrong size")
	}
	sum := sha256.Sum256(source)
	if hex.EncodeToString(sum[:]) != expected {
		t.Fatal("synthetic source identity mismatch")
	}
	if err = os.MkdirAll(journal, 0700); err != nil {
		t.Fatal(err)
	}
	s := integratedRetainedStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	owner, p := fixtureProjectForIntegratedTest(t, s)
	api, server := testAPI(t, s)
	if external := os.Getenv("TARJAMA_INTEGRATED_EXTERNAL_API"); external != "" {
		// A dedicated candidate API sidecar must use this exact private address,
		// shared storage and the isolated schema requested below.
		if external != "http://127.0.0.1:18100" || os.Getenv("TARJAMA_INTEGRATED_FIXED_SCHEMA") == "" {
			t.Fatal("invalid candidate API address or isolated schema")
		}
		storage := os.Getenv("TARJAMA_INTEGRATED_SHARED_STORAGE")
		if storage != "/shared/storage" {
			t.Fatal("fixed shared storage required")
		}
		if err := candidateDirectory(storage); err != nil {
			t.Fatal(err)
		}
		api.Config.Storage = storage
		server.Close()
		target, _ := url.Parse(external)
		proxy := httputil.NewSingleHostReverseProxy(target)
		direct := proxy.Director
		proxy.Director = func(r *http.Request) {
			direct(r)
			// The sidecar runs with production-mode origin validation, but
			// remains on a network isolated from the public application.
			if r.Header.Get("Origin") != "" {
				r.Header.Set("Origin", "https://tarjama.test")
			}
		}
		server = httptest.NewServer(proxy)
		t.Cleanup(server.Close)
	}
	api.Config.DubbingQualification = true
	api.Config.DubbingDirectCandidate = true
	api.Config.DubbingQuarantine = os.Getenv("TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT")
	if err = os.WriteFile(filepath.Join(api.Config.Storage, media), source, 0600); err != nil {
		t.Fatal(err)
	}
	p, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.Duration = 6000
		q.Width = 320
		q.Height = 180
		q.Segments = []Segment{{ID: "one", Start: 0, End: 6000, Arabic: "مرحبا", French: "Bonjour à tous.", Version: 1}}
		q.MediaIdentity = &MediaIdentity{Name: media, Size: int64(len(source)), SHA256: expected, Generation: q.Generation}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "POST", "/api/projects/"+p.ID+"/exports", map[string]any{"version": p.Version, "track": "fr", "quality": "low", "dub": true})
	if code != 200 {
		t.Fatal("API export", code, string(body))
	}
	var job, original, schema string
	if err = s.DB.QueryRow(ctx, `SELECT id,original_job FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job, &original); err != nil {
		t.Fatal(err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	// Render the original for real through the normal queue and LocalMedia.
	// LocalMedia is confined to this isolated test pod and synthetic fixture.
	originalWorker := &Worker{Store: s, Config: api.Config, Media: LocalMedia{Test: true}}
	if worked, e := originalWorker.Once(ctx); e != nil || !worked {
		t.Fatal("original export failed", e)
	}
	var originalState string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM jobs WHERE id=$1`, original).Scan(&originalState); err != nil || originalState != "succeeded" {
		t.Fatal("original job not ready", originalState, err)
	}
	originalURL := "/api/projects/" + p.ID + "/exports/" + original
	if c, b := call(t, server, token, csrf, "GET", originalURL, nil); c != 200 || len(b) < 100 {
		t.Fatal("original unavailable before dubbing", c, len(b))
	}
	evidence := fmt.Sprintf("schema=%s\nproject=%s\njob=%s\nmedia=%s\n", schema, p.ID, job, media)
	if err = os.WriteFile(filepath.Join(journal, "integrated-identities.txt"), []byte(evidence), 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	start := func(logname string) *exec.Cmd {
		t.Helper()
		f, e := os.OpenFile(filepath.Join(journal, logname), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if e != nil {
			t.Fatal(e)
		}
		var c *exec.Cmd
		if os.Getenv("TARJAMA_INTEGRATED_REAL_COMMAND") == "1" {
			workerBinary := os.Getenv("TARJAMA_INTEGRATED_WORKER_BIN")
			if workerBinary != "/worker/tarjama" {
				f.Close()
				t.Fatal("fixed worker binary required")
			}
			dsn, err := integratedWorkerDSN(os.Getenv("TEST_DATABASE_URL"), schema)
			if err != nil {
				f.Close()
				t.Fatal("isolated worker database configuration invalid")
			}
			c = exec.Command(workerBinary, "dubbing-worker")
			c.Env = append(os.Environ(), "APP_MODE=test", "PUBLIC_ORIGIN=http://127.0.0.1:8090", "ENCRYPTION_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "ENCRYPTION_KEY_FILE=", "DATABASE_URL_FILE=", "DATABASE_URL="+dsn)
		} else {
			c = exec.Command(binary, "-test.run=^TestLiveAPIWorkerChild$", "-test.count=1")
			c.Env = append(os.Environ(), "TARJAMA_INTEGRATED_CHILD=1", "TARJAMA_INTEGRATED_SCHEMA="+schema)
		}
		c.Stdout = f
		c.Stderr = f
		if e = c.Start(); e != nil {
			f.Close()
			t.Fatal(e)
		}
		f.Close()
		return c
	}
	child := start("worker-first.log")
	defer func() {
		if child != nil && child.ProcessState == nil {
			_ = child.Process.Kill()
			_, _ = child.Process.Wait()
		}
	}()
	waitFor := func(phase string) {
		t.Helper()
		for {
			var n int
			var state string
			if e := s.DB.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM dubbing_units WHERE job_id=$1 AND phase=$2) FROM dubbing_jobs WHERE id=$1`, job, phase).Scan(&state, &n); e != nil {
				t.Fatal(e)
			}
			if n > 0 {
				return
			}
			if state == "failed" || state == "cancelled" {
				t.Fatal("job ended", state)
			}
			select {
			case <-ctx.Done():
				t.Fatal("deadline waiting for", phase)
			case <-time.After(time.Second):
			}
		}
	}
	waitFor("synthesize")
	if c, b := call(t, server, token, csrf, "GET", originalURL, nil); c != 200 || len(b) < 100 {
		t.Fatal("original unavailable while dubbing", c, len(b))
	}
	if err = child.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err = child.Wait(); err == nil {
		t.Fatal("worker survived")
	}
	child = nil
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1 AND state='running'`, job); err != nil {
		t.Fatal(err)
	}
	child = start("worker-resumed.log")
	for {
		var state string
		if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, job).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "succeeded" {
			break
		}
		if state == "failed" || state == "cancelled" {
			t.Fatal("worker did not publish", state)
		}
		select {
		case <-ctx.Done():
			t.Fatal("deadline waiting for publication")
		case <-time.After(time.Second):
		}
	}
	code, body = call(t, server, token, csrf, "GET", "/api/projects/"+p.ID+"/doublages/"+job, nil)
	if code != 200 || len(body) < 100 || len(body) > 32<<20 {
		t.Fatal("published video unavailable", code, len(body))
	}
	if c, b := call(t, server, token, csrf, "GET", originalURL, nil); c != 200 || len(b) < 100 {
		t.Fatal("original unavailable after dubbing", c, len(b))
	}
	sha := sha256.Sum256(body)
	if err = os.WriteFile(filepath.Join(journal, "result.sha256"), []byte(hex.EncodeToString(sha[:])+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(journal, "result.mp4"), body, 0600); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TARJAMA_INTEGRATED_CANCEL") == "1" {
		if os.Getenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT") != "1" {
			t.Fatal("safe pin retirement required for cancellation")
		}
		other, second := fixtureProjectForIntegratedTest(t, s)
		second, err = s.Mutate(ctx, other, second.ID, func(q *Project, _ pgx.Tx) error {
			q.Stage = "ready"
			q.ConfirmedReview = q.Version
			q.Media = media
			q.Duration = 6000
			q.Width = 320
			q.Height = 180
			q.Segments = []Segment{{ID: "one", Start: 0, End: 6000, Arabic: "مرحبا", French: "Bonjour à tous, voici un exemple pour vérifier l’arrêt de la génération de la voix française.", Version: 1}}
			q.MediaIdentity = &MediaIdentity{Name: media, Size: int64(len(source)), SHA256: expected, Generation: q.Generation}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		otherToken, otherCSRF := sessionFor(t, s, other)
		if c, b := call(t, server, otherToken, otherCSRF, "POST", "/api/projects/"+second.ID+"/exports", map[string]any{"version": second.Version, "track": "fr", "quality": "low", "dub": true}); c != 200 {
			t.Fatal("cancel fixture export", c, string(b))
		}
		var cancelJob string
		if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, second.ID).Scan(&cancelJob); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(journal, "cancel-job.txt"), []byte(cancelJob+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if worked, e := originalWorker.Once(ctx); e != nil || !worked {
			t.Fatal("cancel fixture original failed", e)
		}
		identity, e := LoadDubbingRuntimeCandidate()
		if e != nil {
			t.Fatal(e)
		}
		broker, e := (qualificationMTLSIdentity{Address: identity.Address, Socket: identity.Socket, TokenFile: identity.TokenFile, CAFile: identity.CAFile, CertFile: identity.CertFile, KeyFile: identity.KeyFile}).client()
		if e != nil {
			t.Fatal("candidate broker unavailable")
		}
		var remote string
		for {
			e = s.DB.QueryRow(ctx, `SELECT remote_id FROM dubbing_operations WHERE job_id=$1 AND phase='synthesize' AND remote_id<>''`, cancelJob).Scan(&remote)
			if e == nil {
				op, e := broker.status(ctx, remote)
				if e == nil && op.State == "running" {
					break
				}
			}
			var state string
			if e = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, cancelJob).Scan(&state); e != nil || state == "failed" || state == "succeeded" {
				t.Fatal("no running synthesis to cancel", state, e)
			}
			select {
			case <-ctx.Done():
				t.Fatal("waiting for active synthesis")
			case <-time.After(200 * time.Millisecond):
			}
		}
		if c, b := call(t, server, otherToken, otherCSRF, "POST", "/api/projects/"+second.ID+"/doublages/"+cancelJob+"/cancel", nil); c != 204 {
			t.Fatal("cancel API", c, string(b))
		}
		for {
			var retired bool
			var pinState string
			e = s.DB.QueryRow(ctx, `SELECT o.retired,p.state FROM dubbing_operations o JOIN source_pin_operations p ON p.job_id=o.job_id WHERE o.job_id=$1 AND o.remote_id=$2`, cancelJob, remote).Scan(&retired, &pinState)
			if e == nil && retired && pinState == "retired" {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("remote cancellation or pin retirement unconfirmed", e)
			case <-time.After(time.Second):
			}
		}
		if c, _ := call(t, server, otherToken, otherCSRF, "GET", "/api/projects/"+second.ID+"/doublages/"+cancelJob, nil); c != 404 {
			t.Fatal("cancelled download visible", c)
		}
		t.Log("PASS_PRIVATE_REAL_WORKER_CANCEL_AND_PIN_RETIREMENT")
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	child = nil
	t.Log("PASS_PRIVATE_API_REAL_MODELS_WORKER_SIGKILL")
}

func fixtureProjectForIntegratedTest(t *testing.T, s *Store) (string, Project) {
	t.Helper()
	return fixture(t, s)
}

// Preserve the isolated schema even on success so the administrator can audit
// remote cleanup and perform targeted cleanup after collecting evidence.
func integratedRetainedStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("test database configuration invalid")
	}
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	schema := "test_" + id()
	if fixed := os.Getenv("TARJAMA_INTEGRATED_FIXED_SCHEMA"); fixed != "" {
		if !strings.HasPrefix(fixed, "test_") || len(fixed) != 37 || !pinIDPattern.MatchString(strings.TrimPrefix(fixed, "test_")) {
			admin.Close()
			t.Fatal("invalid fixed test schema")
		}
		schema = fixed
	}
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal("test schema unavailable")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admin.Close()
		t.Fatal("test schema connection unavailable")
	}
	s := &Store{pool}
	if err = s.Migrate(ctx); err != nil {
		pool.Close()
		admin.Close()
		t.Fatal("test migration failed")
	}
	t.Cleanup(func() { pool.Close(); admin.Close(); t.Logf("isolated schema retained: %s", schema) })
	return s
}

// Only a PostgreSQL URL for a test-generated schema is accepted. Credentials
// stay in the child environment and never appear in arguments or logs.
func integratedWorkerDSN(raw, schema string) (string, error) {
	if !strings.HasPrefix(schema, "test_") || !safeID.MatchString(schema) {
		return "", fmt.Errorf("invalid schema")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() != "127.0.0.1" {
		return "", fmt.Errorf("isolated loopback database required")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func TestIntegratedWorkerDSNRequiresIsolatedLoopback(t *testing.T) {
	for _, raw := range []string{"postgres://u:p@db.internal/test", "postgres://u:p@127.0.0.2/test", "not-a-url"} {
		if _, err := integratedWorkerDSN(raw, "test_abc"); err == nil {
			t.Fatal("unsafe database accepted")
		}
	}
	if _, err := integratedWorkerDSN("postgres://u:p@127.0.0.1/test", "public"); err == nil {
		t.Fatal("unsafe schema accepted")
	}
	result, err := integratedWorkerDSN("postgres://u:p@127.0.0.1/test?sslmode=disable", "test_abc")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := pgxpool.ParseConfig(result)
	if err != nil || parsed.ConnConfig.RuntimeParams["search_path"] != "test_abc" {
		t.Fatal("schema fence lost", err)
	}
}
