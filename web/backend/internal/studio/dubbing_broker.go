package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// BrokerDubbingExecutor implements the two model phases against a separately
// provisioned broker. It is not enabled by the web API or worker configuration.
// The render and assemble phases need their own administered profiles.
type BrokerDubbingExecutor struct {
	contextKey, contextText, contextRunnerSHA string
	Operations                                *Store
	Client                                    *IsolatedClient
	Root                                      string
	Poll                                      time.Duration
	LoadCheckpoint                            func(context.Context, DubbingWork) (DubbingCheckpoint, error)
	QwenProfile                               string
}

var dubbingQwenProfilePattern = regexp.MustCompile(`^tarjama-tts-qwen(?:-[a-z0-9]+)*-v[0-9]+$`)

func validDubbingQwenProfile(profile string) bool {
	return len(profile) <= 96 && dubbingQwenProfilePattern.MatchString(profile)
}

type dubbingRemote struct {
	ID, State, FinalState, Error string
	StartedAt                    int64 `json:"started_at"`
	Inputs, Outputs              map[string]inputFingerprint
}
type brokerDubbingResult struct {
	client       *IsolatedClient
	id           string
	checkpoint   DubbingCheckpoint
	artifactPath string
}

func (r *brokerDubbingResult) Checkpoint() DubbingCheckpoint { return r.checkpoint }
func (r *brokerDubbingResult) ArtifactPath() string          { return r.artifactPath }
func (r *brokerDubbingResult) Acknowledge(ctx context.Context) error {
	return r.client.action(ctx, r.id, "ack")
}

func (e *BrokerDubbingExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.Client == nil || e.Root == "" || w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) || (w.Phase != "synthesize" && w.Phase != "align") {
		return nil, errors.New("Phase de doublage non disponible")
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	p := w.Paragraphs[w.Ordinal]
	if err := validateDubbingSpeechParagraph(p); err != nil {
		return nil, err
	}
	text := []byte(strings.TrimSpace(p.Text) + "\n")
	if e.contextKey != "" {
		if w.Phase != "synthesize" || e.QwenProfile != "tarjama-tts-qwen-4cpu-v1" || e.contextRunnerSHA != qualifiedContextRunnerSHA || !strings.HasPrefix(e.contextKey, "dub-") || !validSHA(strings.TrimPrefix(e.contextKey, "dub-")) {
			return nil, ErrConflict
		}
		key = e.contextKey
		p.Text = e.contextText
		text, err = contextRunnerPayload(p.Text)
		if err != nil {
			return nil, err
		}
	}
	if len(text) <= 1 || len(text) > 16000 || utf8.RuneCount(text) > 4000 {
		return nil, errors.New("Texte de doublage hors limites")
	}
	var inputAudioMS int64
	profile := "tarjama-tts-qwen-v1"
	if e.QwenProfile != "" {
		if !validDubbingQwenProfile(e.QwenProfile) {
			return nil, errors.New("Profil vocal invalide")
		}
		profile = e.QwenProfile
	}
	params := map[string]string{"voice_id": w.Voice}
	inputs := map[string][]byte{"text.txt": text}
	output := "audio.wav"
	maxOutput := int64(8 << 20)
	if w.Phase == "align" {
		profile = "tarjama-tts-whisper-v1"
		params = map[string]string{}
		output = "alignment.json"
		maxOutput = 1 << 20
		previous := w
		previous.Phase = "synthesize"
		previousKey, err := dubbingOperationKey(previous)
		if err != nil {
			return nil, err
		}
		audioPath := filepath.Join(e.Root, previousKey, "audio.wav")
		b, err := os.ReadFile(audioPath)
		if err != nil || len(b) == 0 || len(b) > 16<<20 {
			return nil, errors.New("Audio source de l’alignement indisponible")
		}
		if e.LoadCheckpoint == nil {
			return nil, errors.New("Checkpoint audio indisponible")
		}
		checkpoint, err := e.LoadCheckpoint(ctx, previous)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(b)
		if checkpoint.ArtifactSHA256 != hex.EncodeToString(digest[:]) {
			return nil, errors.New("Checkpoint audio incohérent")
		}
		inputAudioMS = checkpoint.AudioMS
		if inputAudioMS <= 0 {
			return nil, errors.New("Durée audio du checkpoint absente")
		}
		inputs["audio.wav"] = b
	}
	expectedInputs := dubbingInputFingerprints(inputs)
	dir := filepath.Join(e.Root, key)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if e.Operations != nil {
		if err = e.Operations.recordDubbingOperation(ctx, w, key, profile); err != nil {
			return nil, err
		}
		if err = e.Operations.allowDubbingCreate(ctx, w, key); err != nil {
			return nil, err
		}
	}
	op, err := e.Client.create(ctx, operationRequest{Key: key, Profile: profile, Params: params})
	if err != nil {
		return nil, err
	}
	if e.Operations != nil {
		if err = e.Operations.recordDubbingRemote(ctx, w, key, op.ID); err != nil {
			return nil, err
		}
	}
	base, err := operationPath(op.ID)
	if err != nil {
		return nil, err
	}
	var current dubbingRemote
	get := func() error {
		if err := e.Client.json(ctx, "GET", base, nil, &current); err != nil {
			return err
		}
		if current.ID != op.ID {
			return errors.New("Identité distante invalide")
		}
		return nil
	}
	if err = get(); err != nil {
		return nil, err
	}
	if current.ID != op.ID {
		return nil, errors.New("Identité du travail incohérente")
	}
	if current.State == "staging" {
		for name, data := range inputs {
			sum := sha256.Sum256(data)
			digest := hex.EncodeToString(sum[:])
			expected := inputFingerprint{Size: int64(len(data)), SHA256: digest}
			if prior, ok := current.Inputs[name]; ok {
				if prior != expected {
					return nil, errors.New("Entrée distante incohérente")
				}
				continue
			}
			resp, err := e.Client.do(ctx, "PUT", base+"/inputs/"+name, bytes.NewReader(data), int64(len(data)), map[string]string{"X-Content-SHA256": digest, "Content-Type": "application/octet-stream"})
			if err != nil {
				return nil, err
			}
			resp.Body.Close()
		}
		if err = e.Client.action(ctx, op.ID, "start"); err != nil {
			return nil, err
		}
	}
	interval := e.Poll
	if interval <= 0 {
		interval = 2 * time.Second
	}
	for {
		if err = get(); err != nil {
			return nil, err
		}
		if currentInputsMismatch(expectedInputs, current.Inputs) {
			return nil, errors.New("Entrées distantes différentes")
		}
		if e.Operations != nil && w.StartedAt == nil && current.StartedAt > 0 {
			if err = e.Operations.recordDubbingStarted(ctx, w, key, op.ID, current.StartedAt); err != nil {
				return nil, err
			}
			started := time.Unix(current.StartedAt, 0)
			w.StartedAt = &started
		}
		switch current.State {
		case "succeeded":
			goto ready
		case "failed", "cancelled", "expired", "acknowledged":
			if e.contextKey != "" && current.State == "failed" && len(current.Outputs) == 0 {
				stop, x := readContextFailure(ctx, e.Client, op.ID)
				if x != nil {
					return nil, x
				}
				if stop != nil {
					if e.Operations == nil {
						return nil, ErrConflict
					}
					if x = e.Operations.recordContextFailure(ctx, w, key, op.ID, profile, expectedInputs["text.txt"].SHA256, stop.Category); x != nil {
						return nil, x
					}
					return nil, stop
				}
			}
			if dubbingRetryTerminal(current.Error) != "" && current.State == dubbingRetryTerminal(current.Error) && len(current.Outputs) == 0 {
				return nil, &dubbingMemoryStop{key: key, remote: op.ID, reason: current.Error}
			}
			return nil, errors.New("Travail de doublage arrêté ou déjà acquitté")
		default:
			if dubbingRemotePending(current.State) {
				break
			}
			state := current.State
			if len(state) > 24 || strings.Trim(state, "abcdefghijklmnopqrstuvwxyz_") != "" {
				state = "invalide"
			}
			return nil, errors.New("État de doublage inconnu: " + state)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
ready:
	expected, ok := current.Outputs[output]
	if !ok || expected.Size <= 0 || expected.Size > maxOutput || !validSHA(expected.SHA256) {
		return nil, errors.New("Identité de résultat invalide")
	}
	partial := filepath.Join(dir, output+".partial")
	final := filepath.Join(dir, output)
	if got, err := fingerprint(final, maxOutput); err != nil || got != expected {
		if err == nil {
			return nil, errors.New("Résultat local incohérent")
		}
		got, err := e.Client.download(ctx, op.ID, output, partial, maxOutput, expected, func(inputFingerprint) error { return nil })
		if err != nil {
			return nil, err
		}
		if got != expected {
			return nil, errors.New("Résultat distant incohérent")
		}
		if err = os.Rename(partial, final); err != nil {
			return nil, err
		}
		if err = syncDirectory(dir); err != nil {
			return nil, err
		}
	}
	audioMS := int64(0)
	if w.Phase == "synthesize" {
		meta := current.Outputs["manifest.json"]
		if meta.Size <= 0 || meta.Size > 65536 || !validSHA(meta.SHA256) {
			return nil, errors.New("Manifeste de voix invalide")
		}
		path := filepath.Join(dir, "manifest.partial")
		_, err = e.Client.download(ctx, op.ID, "manifest.json", path, 65536, meta, func(inputFingerprint) error { return nil })
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if e.contextKey != "" {
			tokens := json.NewDecoder(bytes.NewReader(raw))
			tokens.UseNumber()
			if uniqueJSON(tokens, 0) != nil {
				return nil, ErrConflict
			}
			if _, x := tokens.Token(); x != io.EOF {
				return nil, ErrConflict
			}
		}
		var m struct {
			Voice     string  `json:"voice_id"`
			SHA       string  `json:"audio_sha256"`
			Reference string  `json:"voice_sha256"`
			Recipe    string  `json:"recipe"`
			Seconds   float64 `json:"audio_seconds"`
		}
		references := map[string]string{
			"4482": "93fc6d6cfaf93382c9a841fd16f30130ac8051e1e273251aa3e89ec184494792",
			"1770": "24d23f816680e118b9c11595bcf190b673e1bb1874f5a09720cf4b15247a437b",
			"6318": "99998d7cb5591b7e3d54166e1e8ecaf341b3ced2ad833ae2c3df3548d66dd924",
		}
		if json.Unmarshal(raw, &m) != nil || m.Voice != w.Voice || m.SHA != expected.SHA256 || m.Reference != references[w.Voice] || m.Recipe != "qwen-b11669-q4-v1" || math.IsNaN(m.Seconds) || math.IsInf(m.Seconds, 0) || m.Seconds <= 0 || m.Seconds >= 766.0/12.0 {
			return nil, errors.New("Manifeste de voix incohérent")
		}
		audioMS = int64(math.Round(m.Seconds * 1000))
		if err = os.Rename(path, filepath.Join(dir, "manifest.json")); err != nil {
			return nil, err
		}
		if err = syncDirectory(dir); err != nil {
			return nil, err
		}
	} else {
		f, err := os.Open(final)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(f, maxOutput+1))
		f.Close()
		if err != nil || int64(len(b)) > maxOutput || validateBrokerAlignment(b, p.Text, inputAudioMS) != nil {
			return nil, errors.New("Alignement invalide")
		}
		audioMS = inputAudioMS
	}
	return &brokerDubbingResult{client: e.Client, id: op.ID, artifactPath: final, checkpoint: DubbingCheckpoint{ArtifactSHA256: expected.SHA256, RemoteID: op.ID, AudioMS: audioMS, SourceMS: p.End - p.Start, TextChars: utf8.RuneCountInString(p.Text)}}, nil
}

var dubbingWords = regexp.MustCompile(`[a-z0-9]+`)

func dubbingTokens(text string) []string {
	normalized := norm.NFKD.String(cases.Fold().String(text))
	withoutMarks := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, normalized)
	return dubbingWords.FindAllString(withoutMarks, -1)
}
func validateBrokerAlignment(raw []byte, text string, audioMS int64) error {
	var result struct {
		Words []struct {
			Word  string  `json:"word"`
			Start float64 `json:"start"`
			End   float64 `json:"end"`
		} `json:"words"`
	}
	if audioMS <= 0 || json.Unmarshal(raw, &result) != nil || len(result.Words) == 0 {
		return errors.New("alignement invalide")
	}
	var got []string
	previous := float64(0)
	for _, word := range result.Words {
		if math.IsNaN(word.Start) || math.IsNaN(word.End) || math.IsInf(word.Start, 0) || math.IsInf(word.End, 0) || word.Start < 0 || word.End < word.Start || word.Start < previous-.001 || word.End > float64(audioMS)/1000+.1 {
			return errors.New("horodatage invalide")
		}
		got = append(got, dubbingTokens(word.Word)...)
		previous = word.Start
	}
	expected := dubbingTokens(text)
	if len(expected) == 0 || !reflect.DeepEqual(got, expected) {
		return errors.New("texte aligné incohérent")
	}
	return nil
}

// Nonterminal broker states include collection and container cleanup; neither
// may be treated as a failed job or acknowledged before terminal success.
func dubbingRemotePending(state string) bool {
	switch state {
	case "staging", "queued", "starting", "running", "cancelling", "collecting", "cleaning":
		return true
	default:
		return false
	}
}
