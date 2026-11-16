package studio

import (
	"errors"
	"os"
	"path/filepath"
)

// DubbingRuntimeCandidate is a deployment-review contract, not an environment
// switch. Constructing it does not start a worker or enable the public API.
// Administrators provision independent durable and read-only mounts first.
type DubbingRuntimeCandidate struct {
	AdaptiveContext                                       bool
	ContextRoot                                           string
	ContextRunnerSHA                                      string
	Address, Socket, TokenFile, CAFile, CertFile, KeyFile string
	CheckpointRoot, SourceRoot, ComposeRoot, VADRoot      string
	RenderInputRoot, QuarantineRoot, AudioDeliveryRoot    string
	SafePinRetirement                                     bool
	CancelByKey                                           bool
	QwenProfile                                           string
}

// LoadDubbingRuntimeCandidate is used only by the explicitly invoked separate
// worker command. No configuration here enables the public export endpoint.
func LoadDubbingRuntimeCandidate() (DubbingRuntimeCandidate, error) {
	var cfg DubbingRuntimeCandidate
	if os.Getenv("TARJAMA_DUBBING_WORKER_EXPLICIT") != "1" {
		return cfg, errors.New("Worker de doublage non autorisé par sa configuration")
	}
	cfg = DubbingRuntimeCandidate{
		Address: os.Getenv("TARJAMA_DUBBING_BROKER_URL"), Socket: os.Getenv("TARJAMA_DUBBING_BROKER_SOCKET"),
		TokenFile: os.Getenv("TARJAMA_DUBBING_TOKEN_FILE"), CAFile: os.Getenv("TARJAMA_DUBBING_CA_FILE"), CertFile: os.Getenv("TARJAMA_DUBBING_CERT_FILE"), KeyFile: os.Getenv("TARJAMA_DUBBING_KEY_FILE"),
		CheckpointRoot: os.Getenv("TARJAMA_DUBBING_CHECKPOINT_ROOT"), SourceRoot: os.Getenv("TARJAMA_DUBBING_SOURCE_ROOT"), ComposeRoot: os.Getenv("TARJAMA_DUBBING_COMPOSE_ROOT"), VADRoot: os.Getenv("TARJAMA_DUBBING_VAD_ROOT"), RenderInputRoot: os.Getenv("TARJAMA_DUBBING_RENDER_ROOT"), QuarantineRoot: os.Getenv("TARJAMA_DUBBING_VIDEO_DELIVERY_ROOT"), AudioDeliveryRoot: os.Getenv("TARJAMA_DUBBING_AUDIO_DELIVERY_ROOT"),
	}
	switch os.Getenv("TARJAMA_DUBBING_CONTEXT_SPLIT") {
	case "", "0":
	case "1":
		cfg.AdaptiveContext = true
		cfg.ContextRoot = os.Getenv("TARJAMA_DUBBING_CONTEXT_ROOT")
		cfg.ContextRunnerSHA = os.Getenv("TARJAMA_DUBBING_CONTEXT_RUNNER_SHA256")
		if err := candidateDirectory(cfg.ContextRoot); err != nil {
			return DubbingRuntimeCandidate{}, err
		}
	default:
		return DubbingRuntimeCandidate{}, errors.New("Configuration de découpage invalide")
	}
	cfg.QwenProfile = os.Getenv("TARJAMA_DUBBING_QWEN_PROFILE")
	if cfg.QwenProfile != "" && !validDubbingQwenProfile(cfg.QwenProfile) {
		return DubbingRuntimeCandidate{}, errors.New("Profil vocal invalide")
	}
	switch os.Getenv("TARJAMA_DUBBING_SAFE_PIN_RETIREMENT") {
	case "", "0":
	case "1":
		cfg.SafePinRetirement = true
	default:
		return DubbingRuntimeCandidate{}, errors.New("Configuration du retrait sécurisé invalide")
	}
	switch os.Getenv("TARJAMA_DUBBING_CANCEL_BY_KEY") {
	case "", "0":
	case "1":
		cfg.CancelByKey = true
	default:
		return DubbingRuntimeCandidate{}, errors.New("Configuration de la tombe de doublage invalide")
	}
	if err := validateDubbingRuntimeGate(cfg); err != nil {
		return DubbingRuntimeCandidate{}, err
	}
	if (cfg.Address == "") == (cfg.Socket == "") {
		return DubbingRuntimeCandidate{}, errors.New("Adresse de doublage invalide")
	}
	for _, path := range []string{cfg.TokenFile, cfg.CAFile, cfg.CertFile, cfg.KeyFile} {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return DubbingRuntimeCandidate{}, errors.New("Identité de doublage invalide")
		}
	}
	for _, path := range []string{cfg.CheckpointRoot, cfg.SourceRoot, cfg.ComposeRoot, cfg.VADRoot, cfg.RenderInputRoot, cfg.QuarantineRoot, cfg.AudioDeliveryRoot} {
		if err := candidateDirectory(path); err != nil {
			return DubbingRuntimeCandidate{}, err
		}
	}
	return cfg, nil
}

// Both entry points enforce this gate, including callers that construct cfg
// directly instead of going through the environment loader. No worker is run.
func validateDubbingRuntimeGate(cfg DubbingRuntimeCandidate) error {
	mode := os.Getenv("APP_MODE")
	if mode != "test" && mode != "production" {
		return errors.New("Mode explicite test ou production requis pour le worker de doublage")
	}
	if mode == "production" {
		if os.Getenv("TARJAMA_DUBBING_WORKER_EXPLICIT") != "1" || os.Getenv("TARJAMA_DUBBING_RELEASE_ENABLED") != "1" {
			return errors.New("Worker de production réservé à une activation explicite de release")
		}
		if cfg.QwenProfile == "" || !validDubbingQwenProfile(cfg.QwenProfile) || !cfg.SafePinRetirement || !cfg.CancelByKey {
			return errors.New("Le profil vocal, le retrait sécurisé et la tombe de doublage doivent être configurés explicitement")
		}
	}
	if !cfg.AdaptiveContext {
		return nil
	}
	if cfg.ContextRunnerSHA != qualifiedContextRunnerSHA || cfg.QwenProfile != "tarjama-tts-qwen-4cpu-v1" {
		return errors.New("Profil de découpage non qualifié")
	}
	if mode == "production" {
		// Reuse only the already qualified private mTLS transport. Do not turn
		// promotion of the context adapter into a general endpoint override.
		if !((cfg.Address == "https://10.42.0.1:40007" && cfg.Socket == "") ||
			(cfg.Address == "" && cfg.Socket == "/run/vps-tts-relay/proxy.sock")) {
			return errors.New("Transport de découpage de production non qualifié")
		}
	}
	return nil
}

func candidateDirectory(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return errors.New("Répertoire de doublage invalide")
	}
	st, err := os.Lstat(path)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("Répertoire de doublage indisponible")
	}
	return nil
}

// NewDubbingWorkerCandidate reloads mTLS files on each call. The caller may
// use it as the factory of RunDubbingWorkerRefreshing; every adapter receives
// the same newly constructed client and no in-flight client is mutated.
func NewDubbingWorkerCandidate(s *Store, cfg DubbingRuntimeCandidate) (*DubbingWorker, error) {
	if err := validateDubbingRuntimeGate(cfg); err != nil {
		return nil, err
	}
	if s == nil || s.DB == nil {
		return nil, errors.New("Base de doublage indisponible")
	}
	for _, path := range []string{cfg.CheckpointRoot, cfg.SourceRoot, cfg.ComposeRoot, cfg.VADRoot, cfg.RenderInputRoot, cfg.QuarantineRoot, cfg.AudioDeliveryRoot} {
		if err := candidateDirectory(path); err != nil {
			return nil, err
		}
	}
	if !dubbingReadOnlyMount(cfg.QuarantineRoot) || !dubbingReadOnlyMount(cfg.AudioDeliveryRoot) {
		return nil, errors.New("Les remises de doublage doivent être montées en lecture seule")
	}
	if cfg.AdaptiveContext {
		if err := candidateDirectory(cfg.ContextRoot); err != nil {
			return nil, err
		}
	}
	identity := qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}
	client, err := identity.client()
	if err != nil {
		return nil, err
	}
	return newDubbingWorkerCandidateWithClient(s, cfg, client), nil
}

func newDubbingWorkerCandidateWithClient(s *Store, cfg DubbingRuntimeCandidate, client *IsolatedClient) *DubbingWorker {
	pins := &SourcePinCoordinator{Store: s, Client: client, SafeRetirement: cfg.SafePinRetirement}
	source := &brokerSourceAudio{Store: s, Client: client, Root: cfg.SourceRoot, AllowWindowQualification: true}
	vad := &BrokerDubbingVAD{Store: s, Client: client, Root: cfg.VADRoot}
	compose := &brokerComposeAudio{Store: s, Client: client, Root: cfg.ComposeRoot, AudioDeliveryRoot: cfg.AudioDeliveryRoot}
	models := &BrokerDubbingExecutor{Operations: s, Client: client, Root: cfg.CheckpointRoot, LoadCheckpoint: s.LoadDubbingCheckpoint, QwenProfile: cfg.QwenProfile}
	var vocal DubbingUnitExecutor = models
	if cfg.AdaptiveContext {
		counter := &brokerContextCounter{Client: client, Root: cfg.ContextRoot}
		services := &brokerContextServices{Counter: counter, Models: models, RunnerSHA256: cfg.ContextRunnerSHA}
		vocal = adaptiveDubbingModels{Base: models, Adaptive: &adaptiveDubbingExecutor{Journal: s, Services: services, SafetyPositions: 32}}
	}

	renderer := &brokerDirectRenderer{Store: s, Client: client, Source: source, VAD: vad, ComposeRoot: cfg.ComposeRoot, CheckpointRoot: cfg.CheckpointRoot, OutputRoot: cfg.RenderInputRoot, Quarantine: cfg.QuarantineRoot, AudioDeliveryRoot: cfg.AudioDeliveryRoot}
	return &DubbingWorker{Store: s, Broker: client, Pins: pins, CancelByKey: cfg.CancelByKey, SourceAudio: source, ComposeAudio: compose, VADRoot: cfg.VADRoot, DirectQuarantine: cfg.QuarantineRoot, Executor: DubbingExecutorRouter{Models: pinnedDubbingModels{Pins: pins, Models: vocal}, Media: PinnedDubbingExecutor{Pins: pins, Renderer: renderer}}}
}
