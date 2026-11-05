package studio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Opt-in test against a test-only broker. Its fixture must be a private,
// administrator-provided synthetic media name and must never be user media.
func TestSafeRetirementWorkerLive(t *testing.T) {
	if os.Getenv("TARJAMA_SAFE_PIN_LIVE") != "1" {
		t.Skip("explicit private safe-retirement qualification required")
	}
	// Separate tenant and credentials: never fall back to the older test
	// broker or production, and preserve ordinary TLS hostname verification.
	identity := qualificationMTLSIdentity{
		Address:   "https://10.42.0.1:40007",
		TokenFile: "/run/tarjama-pin-candidate/token",
		CAFile:    "/run/tarjama-pin-candidate/server.crt",
		CertFile:  "/run/tarjama-pin-candidate/client.crt",
		KeyFile:   "/run/tarjama-pin-candidate/client.key",
	}
	client, err := identity.client()
	if err != nil {
		t.Fatal("candidate mTLS identity unavailable")
	}
	media, sha, journal := os.Getenv("TARJAMA_SAFE_PIN_MEDIA"), os.Getenv("TARJAMA_SAFE_PIN_SHA256"), os.Getenv("TARJAMA_PIN_JOURNAL_DIR")
	size, sizeErr := strconv.ParseInt(os.Getenv("TARJAMA_SAFE_PIN_SIZE"), 10, 64)
	if !pinMediaPattern.MatchString(media) || !validSHA(sha) || !filepath.IsAbs(journal) || sizeErr != nil || size <= 0 || size > MaxMediaBytes {
		t.Fatal("private synthetic fixture identity and journal required")
	}
	if err := os.MkdirAll(journal, 0700); err != nil {
		t.Fatal(err)
	}
	s := integratedRetainedStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	owner, p := fixture(t, s)
	if _, err := s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error {
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, Size: size, SHA256: sha, Generation: q.Generation}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	w := pinDubbingWork(t, s, owner, p)
	// The helper checks the expected hash before the source receipt is bound;
	// the source itself is never modified by this test.
	c := &SourcePinCoordinator{Store: s, Client: client, SafeRetirement: true}
	key, err := c.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	if err = s.DB.QueryRow(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(journal, "safe-retirement-"+key+".txt"), []byte(fmt.Sprintf("schema=%s\npin=%s\njob=%s\nmedia=%s\n", schema, key, w.ID, media)), 0600); err != nil {
		t.Fatal(err)
	}
	if state, e := c.Advance(ctx, key); e != nil || state != "committed" {
		t.Fatal("pin", state, e)
	}
	var got string
	if err = s.DB.QueryRow(ctx, `SELECT sha256 FROM source_pin_operations WHERE key=$1`, key).Scan(&got); err != nil || got != sha {
		t.Fatal("unexpected source hash", err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, w.ID); err != nil {
		t.Fatal(err)
	}
	worker := DubbingWorker{Store: s, Executor: restartWorkerExecutor{}, Pins: c}
	for {
		if _, err = worker.Once(ctx); err != nil {
			t.Fatal("worker reconcile", err)
		}
		var state string
		if err = s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, key).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "retired" {
			break
		}
		if state != "retire_requested" {
			t.Fatal("unexpected state", state)
		}
		if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET next_attempt_at=now() WHERE key=$1`, key); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("retirement timeout")
		case <-time.After(time.Second):
		}
	}
	t.Logf("PASS_PRIVATE_SAFE_PIN_RETIREMENT pin=%s job=%s", key, w.ID)
}
