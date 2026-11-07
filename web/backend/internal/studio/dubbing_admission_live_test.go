package studio

// Private administrator qualification only: synthetic profiles, no Qwen.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDubbingAdmissionPrivateMTLS(t *testing.T) {
	if os.Getenv("TARJAMA_ADMISSION_LIVE") != "private-synthetic-broker-and-db" {
		t.Skip("private qualification not requested")
	}
	dsn, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil || dsn.Path != "/qualification" || (dsn.Hostname() != "127.0.0.1" && dsn.Hostname() != "localhost") || os.Getenv("APP_MODE") != "test" {
		t.Fatal("disposable loopback qualification DB and test mode required")
	}
	address := os.Getenv("TARJAMA_ADMISSION_BROKER_URL")
	if address != "https://10.42.0.1:40007" {
		t.Fatal("candidate broker address required")
	}
	ident := qualificationMTLSIdentity{Address: address, TokenFile: os.Getenv("TARJAMA_ADMISSION_TOKEN_FILE"), CAFile: os.Getenv("TARJAMA_ADMISSION_CA_FILE"), CertFile: os.Getenv("TARJAMA_ADMISSION_CERT_FILE"), KeyFile: os.Getenv("TARJAMA_ADMISSION_KEY_FILE")}
	client, e := ident.client()
	if e != nil {
		t.Fatal(e)
	}
	defer client.HTTP.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// The administrator raises the isolated admission threshold so this
	// create is rejected before any Qwen job or container can be started.
	const rejectProfile = "tarjama-tts-qwen-4cpu-v1"
	stagingProfile := os.Getenv("TARJAMA_ADMISSION_SYNTHETIC_PROFILE")
	if stagingProfile == "" || !strings.HasPrefix(stagingProfile, "tarjama-") || !strings.HasSuffix(stagingProfile, "-test-v1") || len(stagingProfile) > 96 || !safeID.MatchString(stagingProfile) {
		t.Fatal("explicit private no-model synthetic test profile required")
	}

	randomKey := func() string { return "dub-" + id() + id() }
	cancelKey := func(key string) {
		t.Helper()
		if _, err := client.cancelDubbingByKey(ctx, key); err != nil {
			t.Fatal("key fence not confirmed", err)
		}
	}
	rejection := randomKey()
	defer func() {
		if ctx.Err() == nil {
			cancelKey(rejection)
		}
	}()
	if _, e = client.create(ctx, operationRequest{Key: rejection, Profile: rejectProfile, Params: map[string]string{"voice_id": "4482"}}); !errors.Is(e, errIsolatedAdmissionWait) {
		cancelKey(rejection)
		t.Fatalf("expected admission 503; no Qwen start attempted: %v", e)
	}
	staged := randomKey()
	defer func() {
		if ctx.Err() == nil {
			cancelKey(staged)
		}
	}()
	def := operationRequest{Key: staged, Profile: stagingProfile, Params: map[string]string{}}
	a, e := client.create(ctx, def)
	if e != nil {
		t.Fatal("staging create", e)
	}
	b, e := client.create(ctx, def)
	if e != nil || a.ID != b.ID {
		t.Fatal("create idempotence", e)
	}
	fence, e := client.cancelDubbingByKey(ctx, staged)
	if e != nil || fence.JobID != a.ID {
		t.Fatal("fence/job identity", e)
	}
	fence2, e := client.cancelDubbingByKey(ctx, staged)
	if e != nil || fence2.JobID != a.ID {
		t.Fatal("fence idempotence", e)
	}
	body, _ := json.Marshal(def)
	req, e := http.NewRequestWithContext(ctx, "POST", client.URL+"/v1/jobs", bytes.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "Bearer "+client.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, e := client.HTTP.Do(req)
	if e != nil {
		t.Fatal("late create request failed")
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatal("late create must return 409")
	}
	for {
		r, err := client.status(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if remoteTerminal(r.State) {
			if r.State != "acknowledged" {
				if err = client.action(ctx, a.ID, "ack"); err != nil {
					t.Fatal(err)
				}
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("synthetic cancellation timeout")
		case <-time.After(200 * time.Millisecond):
		}
	}
	// PostgreSQL is a fresh disposable schema; this performs no user work.
	s := testStore(t)
	var count int
	if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE name=ANY($1)`, []string{"019_dubbing_memory_retries.sql", "020_dubbing_memory_wait.sql", "021_dubbing_capacity_wait.sql"}).Scan(&count); e != nil || count != 3 {
		t.Fatal("private migrations missing", e)
	}

	fmt.Println("PASS_PRIVATE_MTLS_ADMISSION_IDEMPOTENCE_KEY_FENCE_NO_QWEN")
}
