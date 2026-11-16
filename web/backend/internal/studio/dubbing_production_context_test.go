package studio

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func adaptiveRuntimeTestEnv(t *testing.T, mode string) DubbingRuntimeCandidate {
	t.Helper()
	dir := t.TempDir()
	values := map[string]string{
		"APP_MODE": mode, "TARJAMA_DUBBING_WORKER_EXPLICIT": "1", "TARJAMA_DUBBING_RELEASE_ENABLED": "1",
		"TARJAMA_DUBBING_CONTEXT_SPLIT": "1", "TARJAMA_DUBBING_CONTEXT_ROOT": dir,
		"TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256": qualifiedContextRunnerSHA,
		"TARJAMA_DUBBING_QWEN_PROFILE":          "tarjama-tts-qwen-4cpu-v1",
		"TARJAMA_DUBBING_SAFE_PIN_RETIREMENT":   "1", "TARJAMA_DUBBING_CANCEL_BY_KEY": "1",
		"TARJAMA_DUBBING_BROKER_URL": "https://10.42.0.1:40007", "TARJAMA_DUBBING_BROKER_SOCKET": "",
	}
	for _, suffix := range []string{"CHECKPOINT_ROOT", "SOURCE_ROOT", "COMPOSE_ROOT", "VAD_ROOT", "RENDER_ROOT", "VIDEO_DELIVERY_ROOT", "AUDIO_DELIVERY_ROOT"} {
		values["TARJAMA_DUBBING_"+suffix] = dir
	}
	for _, suffix := range []string{"TOKEN_FILE", "CA_FILE", "CERT_FILE", "KEY_FILE"} {
		values["TARJAMA_DUBBING_"+suffix] = filepath.Join(dir, suffix)
	}
	for key, value := range values {
		t.Setenv(key, value)
	}
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAdaptiveProductionRuntimeGateBothEntryPoints(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
		mutate           func(*DubbingRuntimeCandidate)
	}{
		{name: "release absent", key: "TARJAMA_DUBBING_RELEASE_ENABLED", value: ""},
		{name: "release off", key: "TARJAMA_DUBBING_RELEASE_ENABLED", value: "0"},
		{name: "release invalid", key: "TARJAMA_DUBBING_RELEASE_ENABLED", value: "yes"},
		{name: "worker implicit", key: "TARJAMA_DUBBING_WORKER_EXPLICIT", value: "0"},
		{name: "unknown mode", key: "APP_MODE", value: "development"},
		{name: "unset mode", key: "APP_MODE", value: ""},
		{name: "runner unknown", key: "TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256", value: strings.Repeat("a", 64), mutate: func(c *DubbingRuntimeCandidate) { c.ContextRunnerSHA = strings.Repeat("a", 64) }},
		{name: "runner absent", key: "TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256", value: "", mutate: func(c *DubbingRuntimeCandidate) { c.ContextRunnerSHA = "" }},
		{name: "qwen implicit", key: "TARJAMA_DUBBING_QWEN_PROFILE", value: "", mutate: func(c *DubbingRuntimeCandidate) { c.QwenProfile = "" }},
		{name: "qwen legacy", key: "TARJAMA_DUBBING_QWEN_PROFILE", value: "tarjama-tts-qwen-v1", mutate: func(c *DubbingRuntimeCandidate) { c.QwenProfile = "tarjama-tts-qwen-v1" }},
		{name: "unsafe pin", key: "TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", value: "0", mutate: func(c *DubbingRuntimeCandidate) { c.SafePinRetirement = false }},
		{name: "no fence", key: "TARJAMA_DUBBING_CANCEL_BY_KEY", value: "0", mutate: func(c *DubbingRuntimeCandidate) { c.CancelByKey = false }},
		{name: "other URL", key: "TARJAMA_DUBBING_BROKER_URL", value: "https://other:40007", mutate: func(c *DubbingRuntimeCandidate) { c.Address = "https://other:40007" }},
		{name: "other port", key: "TARJAMA_DUBBING_BROKER_URL", value: "https://10.42.0.1:40006", mutate: func(c *DubbingRuntimeCandidate) { c.Address = "https://10.42.0.1:40006" }},
		{name: "HTTP", key: "TARJAMA_DUBBING_BROKER_URL", value: "http://10.42.0.1:40007", mutate: func(c *DubbingRuntimeCandidate) { c.Address = "http://10.42.0.1:40007" }},
		{name: "userinfo", key: "TARJAMA_DUBBING_BROKER_URL", value: "https://user@10.42.0.1:40007", mutate: func(c *DubbingRuntimeCandidate) { c.Address = "https://user@10.42.0.1:40007" }},
		{name: "URL suffix", key: "TARJAMA_DUBBING_BROKER_URL", value: "https://10.42.0.1:40007/", mutate: func(c *DubbingRuntimeCandidate) { c.Address = "https://10.42.0.1:40007/" }},
		{name: "ambiguous transport", key: "TARJAMA_DUBBING_BROKER_SOCKET", value: "/run/vps-tts-relay/proxy.sock", mutate: func(c *DubbingRuntimeCandidate) { c.Socket = "/run/vps-tts-relay/proxy.sock" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := adaptiveRuntimeTestEnv(t, "production")
			t.Setenv(tc.key, tc.value)
			if tc.mutate != nil {
				tc.mutate(&cfg)
			}
			if _, err := LoadDubbingRuntimeCandidate(); err == nil {
				t.Fatal("loader accepted unsafe production configuration")
			}
			gateErr := validateDubbingRuntimeGate(cfg)
			if gateErr == nil {
				t.Fatal("gate accepted unsafe direct configuration")
			}
			// A non-nil pool is sufficient: the factory must reject before any DB,
			// filesystem identity read or worker construction; no connection is made.
			if _, err := NewDubbingWorkerCandidate(&Store{DB: new(pgxpool.Pool)}, cfg); err == nil || err.Error() != gateErr.Error() {
				t.Fatal("factory bypassed the shared gate", err)
			}
		})
	}
}

func TestAdaptiveRuntimeTestParityAndProductionExplicit(t *testing.T) {
	t.Run("test unchanged", func(t *testing.T) {
		cfg := adaptiveRuntimeTestEnv(t, "test")
		t.Setenv("TARJAMA_DUBBING_RELEASE_ENABLED", "0")
		t.Setenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", "0")
		t.Setenv("TARJAMA_DUBBING_CANCEL_BY_KEY", "0")
		t.Setenv("TARJAMA_DUBBING_BROKER_URL", "https://127.0.0.1:40004")
		cfg, err := LoadDubbingRuntimeCandidate()
		if err != nil || !cfg.AdaptiveContext || cfg.SafePinRetirement || cfg.CancelByKey {
			t.Fatal("private test path changed", err)
		}
		if err = validateDubbingRuntimeGate(cfg); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("explicit production", func(t *testing.T) {
		cfg := adaptiveRuntimeTestEnv(t, "production")
		if err := validateDubbingRuntimeGate(cfg); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TARJAMA_DUBBING_BROKER_URL", "")
		t.Setenv("TARJAMA_DUBBING_BROKER_SOCKET", "/run/vps-tts-relay/proxy.sock")
		if _, err := LoadDubbingRuntimeCandidate(); err != nil {
			t.Fatal("existing fixed mTLS relay rejected", err)
		}
		t.Setenv("TARJAMA_DUBBING_BROKER_SOCKET", "/tmp/other.sock")
		if _, err := LoadDubbingRuntimeCandidate(); err == nil {
			t.Fatal("arbitrary socket accepted")
		}
	})
}

func TestAdaptiveProductionFactoryRetainsMTLSAndReadOnlyDelivery(t *testing.T) {
	if os.Getenv("TARJAMA_TEST_READONLY_MOUNTS") != "1" {
		t.Skip("requires bounded read-only container")
	}
	cfg := adaptiveRuntimeTestEnv(t, "production")
	store := &Store{DB: new(pgxpool.Pool)} // Factory only; never run Once or query this pool.
	if _, err := NewDubbingWorkerCandidate(store, cfg); err == nil || !strings.Contains(err.Error(), "lecture seule") {
		t.Fatal("writable delivery accepted", err)
	}
	cfg.QuarantineRoot = "/etc"
	cfg.AudioDeliveryRoot = "/etc"
	if _, err := NewDubbingWorkerCandidate(store, cfg); err == nil {
		t.Fatal("missing mTLS files accepted")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "synthetic-runtime-client"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, certificate, certificate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for path, contents := range map[string][]byte{cfg.TokenFile: []byte(strings.Repeat("synthetic", 8)), cfg.CAFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), cfg.CertFile: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), cfg.KeyFile: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})} {
		if err = os.WriteFile(path, contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	worker, err := NewDubbingWorkerCandidate(store, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer worker.Broker.HTTP.CloseIdleConnections()
	transport := worker.Broker.HTTP.Transport.(*http.Transport)
	if transport.TLSClientConfig.InsecureSkipVerify || transport.TLSClientConfig.RootCAs == nil || len(transport.TLSClientConfig.Certificates) != 1 || transport.TLSClientConfig.MinVersion < tls.VersionTLS12 || !worker.Pins.SafeRetirement || !worker.CancelByKey {
		t.Fatal("TLS or retirement/fence weakened")
	}
	models := worker.Executor.(DubbingExecutorRouter).Models.(pinnedDubbingModels).Models.(adaptiveDubbingModels)
	if models.Adaptive == nil {
		t.Fatal("adaptive executor absent")
	}
	if err = os.WriteFile(cfg.KeyFile, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = NewDubbingWorkerCandidate(store, cfg); err == nil {
		t.Fatal("invalid client key accepted")
	}
}

func TestDubbingRuntimeRejectsImplicitModeWithoutAdaptive(t *testing.T) {
	for _, mode := range []string{"", "development", "other"} {
		t.Run("mode="+mode, func(t *testing.T) {
			cfg := adaptiveRuntimeTestEnv(t, "test")
			cfg.AdaptiveContext = false
			t.Setenv("TARJAMA_DUBBING_CONTEXT_SPLIT", "0")
			t.Setenv("APP_MODE", mode)
			if _, err := LoadDubbingRuntimeCandidate(); err == nil {
				t.Fatal("implicit or unsupported mode accepted")
			}
			if _, err := NewDubbingWorkerCandidate(&Store{DB: new(pgxpool.Pool)}, cfg); err == nil || !strings.Contains(err.Error(), "Mode explicite") {
				t.Fatal("factory inferred production", err)
			}
		})
	}
}
