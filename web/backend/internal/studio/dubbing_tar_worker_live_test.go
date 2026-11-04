package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type tarWorkerCrashSpec struct {
	Plan              variableAudioManifest `json:"plan"`
	Files             map[string]string     `json:"files"`
	Root              string                `json:"root"`
	Pin               string                `json:"pin"`
	AudioDeliveryRoot string                `json:"audio_delivery_root"`
}

type tarWorkerKillAck struct{ base http.RoundTripper }

func (k tarWorkerKillAck) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := k.base.RoundTrip(r)
	if err == nil && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/ack") && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}
	return resp, err
}

type tarCrashWorkerExecutor struct {
	store  *Store
	client *IsolatedClient
	spec   tarWorkerCrashSpec
}

func (e tarCrashWorkerExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	b := &brokerComposeAudio{Store: e.store, Client: e.client, Root: e.spec.Root, Work: w, PinID: e.spec.Pin, Poll: time.Second, AudioDeliveryRoot: e.spec.AudioDeliveryRoot}
	_, _, err := b.prepareTarAudio(ctx, e.spec.Plan, e.spec.Files)
	if err != nil {
		return nil, err
	}
	return nil, errors.New("le worker devait être arrêté avant retour")
}

func TestTarWorkerSIGKILLHelper(t *testing.T) {
	if os.Getenv("TARJAMA_TAR_WORKER_CRASH_CHILD") != "1" {
		t.Skip("helper")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = os.Getenv("TARJAMA_TAR_WORKER_SCHEMA")
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	raw, err := os.ReadFile(os.Getenv("TARJAMA_TAR_WORKER_SPEC"))
	if err != nil {
		t.Fatal(err)
	}
	var spec tarWorkerCrashSpec
	if json.Unmarshal(raw, &spec) != nil {
		t.Fatal("spec")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal(err)
	}
	var c *IsolatedClient
	if os.Getenv("TARJAMA_AUDIO_CHAIN_POD") == "1" {
		c, err = NewIsolatedMTLSClient("https://10.42.0.1:40006", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
		if err == nil {
			c.HTTP.Transport.(*http.Transport).TLSClientConfig.ServerName = "127.0.0.1"
		}
	} else {
		c, err = NewIsolatedMTLSUnixClient("/run/vps-tts-relay/proxy.sock", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	}
	if err != nil {
		t.Fatal(err)
	}
	c.HTTP.Transport = tarWorkerKillAck{base: c.HTTP.Transport}
	s := &Store{pool}
	worker := DubbingWorker{Store: s, Executor: tarCrashWorkerExecutor{store: s, client: c, spec: spec}, Heartbeat: 5 * time.Second}
	_, err = worker.Once(ctx)
	t.Fatalf("worker non arrêté: %v", err)
}
