package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDubbingCandidateWiresSamePrivateClient(t *testing.T) {
	s := &Store{}
	client := &IsolatedClient{}
	cfg := DubbingRuntimeCandidate{CheckpointRoot: "/checkpoints", SourceRoot: "/source", ComposeRoot: "/compose", VADRoot: "/vad", RenderInputRoot: "/render", QuarantineRoot: "/video", AudioDeliveryRoot: "/audio"}
	w := newDubbingWorkerCandidateWithClient(s, cfg, client)
	r, ok := w.Executor.(DubbingExecutorRouter)
	if !ok {
		t.Fatal("router absent")
	}
	models, ok := r.Models.(pinnedDubbingModels)
	if !ok {
		t.Fatal("model pin absent")
	}
	model, ok := models.Models.(*BrokerDubbingExecutor)
	if !ok || model.Client != client || models.Pins != w.Pins {
		t.Fatal("inconsistent model client")
	}
	media, ok := r.Media.(PinnedDubbingExecutor)
	if !ok || media.Pins != w.Pins {
		t.Fatal("media pin absent")
	}
	renderer, ok := media.Renderer.(*brokerDirectRenderer)
	if !ok || renderer.Client != client || renderer.Source != w.SourceAudio || renderer.AudioDeliveryRoot != cfg.AudioDeliveryRoot || renderer.Quarantine != cfg.QuarantineRoot {
		t.Fatal("inconsistent render wiring")
	}
	if w.Pins.SafeRetirement {
		t.Fatal("safe pin retirement enabled by default")
	}
	cfg.SafePinRetirement = true
	if !newDubbingWorkerCandidateWithClient(s, cfg, client).Pins.SafeRetirement {
		t.Fatal("safe pin option not wired")
	}
	cfg.CancelByKey = true
	if !newDubbingWorkerCandidateWithClient(s, cfg, client).CancelByKey {
		t.Fatal("key fence option not wired")
	}
	if w.Broker != client || w.ComposeAudio.Client != client || w.Pins.Client != client {
		t.Fatal("reconciliation client differs")
	}
}

func TestDubbingCandidateDirectoryRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := candidateDirectory(dir); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "relative", link, filepath.Join(dir, "missing")} {
		if candidateDirectory(path) == nil {
			t.Fatal("invalid directory accepted", path)
		}
	}
}

func TestDubbingRuntimeRequiresExplicitCompleteConfiguration(t *testing.T) {
	t.Setenv("APP_MODE", "test")
	t.Setenv("TARJAMA_DUBBING_WORKER_EXPLICIT", "")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("worker enabled by default")
	}
	t.Setenv("TARJAMA_DUBBING_WORKER_EXPLICIT", "1")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("incomplete worker configuration accepted")
	}
	dir := t.TempDir()
	for _, key := range []string{"TARJAMA_DUBBING_CHECKPOINT_ROOT", "TARJAMA_DUBBING_SOURCE_ROOT", "TARJAMA_DUBBING_COMPOSE_ROOT", "TARJAMA_DUBBING_VAD_ROOT", "TARJAMA_DUBBING_RENDER_ROOT", "TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT", "TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT"} {
		t.Setenv(key, dir)
	}
	for _, key := range []string{"TARJAMA_DUBBING_TOKEN_FILE", "TARJAMA_DUBBING_CA_FILE", "TARJAMA_DUBBING_CERT_FILE", "TARJAMA_DUBBING_KEY_FILE"} {
		t.Setenv(key, filepath.Join(dir, "identity"))
	}
	t.Setenv("TARJAMA_DUBBING_BROKER_URL", "https://127.0.0.1:40004")
	t.Setenv("TARJAMA_DUBBING_BROKER_SOCKET", "")
	if _, err := LoadDubbingRuntimeCandidate(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TARJAMA_DUBBING_QWEN_PROFILE", "tarjama-tts-qwen-4cpu-v1")
	if cfg, err := LoadDubbingRuntimeCandidate(); err != nil || cfg.QwenProfile != "tarjama-tts-qwen-4cpu-v1" {
		t.Fatal("qualified alternate profile rejected", err)
	}
	candidate := newDubbingWorkerCandidateWithClient(nil, DubbingRuntimeCandidate{QwenProfile: "tarjama-tts-qwen-4cpu-v1"}, nil)
	router := candidate.Executor.(DubbingExecutorRouter)
	models := router.Models.(pinnedDubbingModels).Models.(*BrokerDubbingExecutor)
	if models.QwenProfile != "tarjama-tts-qwen-4cpu-v1" {
		t.Fatal("alternate profile not wired to executor")
	}
	t.Setenv("TARJAMA_DUBBING_QWEN_PROFILE", "../../untrusted")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("invalid alternate profile accepted")
	}
	t.Setenv("TARJAMA_DUBBING_QWEN_PROFILE", "")
	t.Setenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", "1")
	if cfg, err := LoadDubbingRuntimeCandidate(); err != nil || !cfg.SafePinRetirement {
		t.Fatal("explicit safe pin option failed", err)
	}
	t.Setenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", "bad")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("invalid safe pin option accepted")
	}
	t.Setenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", "")
	t.Setenv("APP_MODE", "production")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("production accepted implicit profile or unsafe retirement")
	}
	t.Setenv("TARJAMA_DUBBING_QWEN_PROFILE", "tarjama-tts-qwen-4cpu-v1")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("production accepted unsafe retirement")
	}
	t.Setenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT", "1")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("production accepted missing key fence")
	}
	t.Setenv("TARJAMA_DUBBING_CANCEL_BY_KEY", "bad")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("invalid key fence option accepted")
	}
	t.Setenv("TARJAMA_DUBBING_CANCEL_BY_KEY", "1")
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("production worker accepted missing release activation")
	}
	t.Setenv("TARJAMA_DUBBING_RELEASE_ENABLED", "1")
	if _, err := LoadDubbingRuntimeCandidate(); err != nil {
		t.Fatal("explicit production settings rejected", err)
	}
	t.Setenv("APP_MODE", "test")
	t.Setenv("TARJAMA_DUBBING_BROKER_SOCKET", filepath.Join(dir, "socket"))
	if _, err := LoadDubbingRuntimeCandidate(); err == nil {
		t.Fatal("ambiguous broker accepted")
	}
}

func TestDubbingReleaseRequiresExplicitFlagAndReadOnlyDelivery(t *testing.T) {
	if (Config{Mode: "production", DubbingQualification: true}).dubbingAvailable() {
		t.Fatal("test flag enabled production")
	}
	if !(Config{Mode: "production", DubbingReleaseEnabled: true}).directDubbingAvailable() {
		t.Fatal("explicit release unavailable")
	}
	t.Setenv("APP_MODE", "production")
	t.Setenv("TARJAMA_DUBBING_RELEASE_ENABLED", "1")
	t.Setenv("TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT", t.TempDir())
	if _, err := loadConfig(false); err == nil || !strings.Contains(err.Error(), "lecture seule") {
		t.Fatal("writable delivery accepted", err)
	}
	t.Setenv("TARJAMA_DUBBING_RELEASE_ENABLED", "other")
	if _, err := loadConfig(false); err == nil || !strings.Contains(err.Error(), "invalide") {
		t.Fatal("invalid flag accepted", err)
	}
}

func TestDubbingDeliveryReadOnlyMountInContainer(t *testing.T) {
	if os.Getenv("TARJAMA_TEST_READONLY_MOUNTS") != "1" {
		t.Skip("explicit restricted-container check")
	}
	if !dubbingReadOnlyMount("/") || dubbingReadOnlyMount("/tmp") {
		t.Fatal("read-only and writable mounts not distinguished")
	}
}

func TestDirectRecipeKeepsItsRenderingProfile(t *testing.T) {
	if directProfileForRecipe(legacyDirectDubbingRecipe) != legacyDirectDubbingProfile || directProfileForRecipe(directDubbingRecipe) != directDubbingProfile || directDubbingProfile == legacyDirectDubbingProfile {
		t.Fatal("render profile changed across recipe versions")
	}
	if !isDirectDubbingRecipe(legacyDirectDubbingRecipe) || !isDirectDubbingRecipe(directDubbingRecipe) || isDirectDubbingRecipe("unknown") || directProfileForRecipe("unknown") != "" {
		t.Fatal("invalid recipe classification")
	}
	legacy, legacyErr := dubbingPhases(legacyDirectDubbingRecipe)
	current, currentErr := dubbingPhases(directDubbingRecipe)
	if legacyErr != nil || currentErr != nil || len(legacy) != len(current) {
		t.Fatal("legacy jobs cannot resume their phases")
	}
}
