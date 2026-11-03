package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BrokerDubbingMediaExecutor is a bounded candidate for the administered test
// profiles. LoadInputs must reconstruct and verify the authorized snapshot,
// checkpoints and the normalized source clip; no worker currently supplies it.
type BrokerDubbingMediaExecutor struct {
	Operations *Store
	Client     *IsolatedClient
	Root       string
	Poll       time.Duration
	LoadInputs func(context.Context, DubbingWork) (map[string][]byte, error)
}

func (e *BrokerDubbingMediaExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.Client == nil || e.Root == "" || e.LoadInputs == nil || !validVoice(w.Voice) {
		return nil, errors.New("Exécuteur média indisponible")
	}
	profile := ""
	metadata := ""
	maxOutput := int64(0)
	limits := map[string]int{}
	params := map[string]string{"voice_id": w.Voice}
	switch w.Phase {
	case "extract":
		if w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) {
			return nil, errors.New("Unité invalide")
		}
		profile = "tarjama-tts-extract-window-v1"
		metadata = "result.json"
		maxOutput = 8 << 20
		limits = map[string]int{"source.mp4": 32 << 20, "manifest.json": 64 << 10}
		params = map[string]string{}
	case "render":
		if w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) {
			return nil, errors.New("Unité invalide")
		}
		profile = "tarjama-tts-render-unit-v1"
		metadata = "result.json"
		maxOutput = 16 << 20
		limits = map[string]int{"source.mp4": 8 << 20, "audio.wav": 8 << 20, "alignment.json": 1 << 20, "manifest.json": 64 << 10}
	case "assemble":
		count := len(w.Paragraphs)
		if w.Ordinal != count || count < 1 || count > 3 {
			return nil, errors.New("L’assemblage de ce nombre d’unités n’est pas encore pris en charge")
		}
		profile = fmt.Sprintf("tarjama-tts-assemble-%d-v1", count)
		metadata = "manifest.json"
		maxOutput = 8 << 20
		limits = map[string]int{"manifest.json": 64 << 10}
		for i := 0; i < count; i++ {
			limits[fmt.Sprintf("unit-%04d.mp4", i)] = 8 << 20
		}
	default:
		return nil, errors.New("Phase média invalide")
	}
	files, err := e.LoadInputs(ctx, w)
	if err != nil {
		return nil, err
	}
	if len(files) != len(limits) {
		return nil, errors.New("Entrées média incomplètes")
	}
	for name, limit := range limits {
		b, ok := files[name]
		if !ok || len(b) == 0 || len(b) > limit {
			return nil, errors.New("Entrée média hors limites")
		}
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	expectedInputs := dubbingInputFingerprints(files)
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
	var state dubbingRemote
	get := func() error {
		if err := e.Client.json(ctx, "GET", base, nil, &state); err != nil {
			return err
		}
		if state.ID != op.ID {
			return errors.New("Identité distante invalide")
		}
		return nil
	}
	if err = get(); err != nil {
		return nil, err
	}
	if state.ID != op.ID {
		return nil, errors.New("Identité distante invalide")
	}
	if state.State == "staging" {
		for name, data := range files {
			sum := sha256.Sum256(data)
			want := inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
			if prior, ok := state.Inputs[name]; ok {
				if prior != want {
					return nil, errors.New("Entrée distante différente")
				}
				continue
			}
			resp, err := e.Client.do(ctx, "PUT", base+"/inputs/"+name, bytes.NewReader(data), int64(len(data)), map[string]string{"X-Content-SHA256": want.SHA256})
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
		if currentInputsMismatch(expectedInputs, state.Inputs) {
			return nil, errors.New("Entrées distantes différentes")
		}
		if state.State == "succeeded" {
			break
		}
		if !dubbingRemotePending(state.State) {
			return nil, errors.New("Opération média interrompue ou état inconnu")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
	result := state.Outputs["result.mp4"]
	meta := state.Outputs[metadata]
	if result.Size <= 0 || result.Size > maxOutput || !validSHA(result.SHA256) || meta.Size <= 0 || meta.Size > 65536 || !validSHA(meta.SHA256) {
		return nil, errors.New("Identité de sortie invalide")
	}
	fetch := func(name string, want inputFingerprint, limit int64) (string, error) {
		final := filepath.Join(dir, name)
		if got, err := fingerprint(final, limit); err == nil {
			if got != want {
				return "", errors.New("Sortie locale différente")
			}
			return final, nil
		}
		partial := final + ".partial"
		got, err := e.Client.download(ctx, op.ID, name, partial, limit, want, func(inputFingerprint) error { return nil })
		if err != nil {
			return "", err
		}
		if got != want {
			return "", errors.New("Empreinte différente")
		}
		if err = os.Rename(partial, final); err != nil {
			return "", err
		}
		if err = syncDirectory(dir); err != nil {
			return "", err
		}
		return final, nil
	}
	if _, err = fetch("result.mp4", result, maxOutput); err != nil {
		return nil, err
	}
	metaPath, err := fetch(metadata, meta, 65536)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Size int64  `json:"size"`
		SHA  string `json:"sha256"`
	}
	if json.Unmarshal(raw, &manifest) != nil || manifest.Size != result.Size || manifest.SHA != result.SHA256 {
		return nil, errors.New("Manifeste de résultat incohérent")
	}
	if w.Phase == "extract" && validateDubbingWindowMetadata(raw, files["manifest.json"]) != nil {
		return nil, errors.New("Repères de fenêtre incohérents")
	}
	var sourceMS int64
	if w.Phase == "extract" {
		var bounds struct {
			Start int64 `json:"start_ms"`
			End   int64 `json:"end_ms"`
		}
		if json.Unmarshal(files["manifest.json"], &bounds) != nil {
			return nil, errors.New("Fenêtre invalide")
		}
		sourceMS = bounds.End - bounds.Start
	}

	if w.Phase == "render" && validateDubbingRenderMetadata(raw, files["manifest.json"], w.Voice) != nil {
		return nil, errors.New("Repères de rendu incohérents")
	}
	return &brokerDubbingResult{client: e.Client, id: op.ID, artifactPath: filepath.Join(dir, "result.mp4"), checkpoint: DubbingCheckpoint{ArtifactSHA256: result.SHA256, RemoteID: op.ID, SourceMS: sourceMS}}, nil
}

func validateDubbingRenderMetadata(output, input []byte, voice string) error {
	var original struct {
		Segments []struct {
			ID string `json:"id"`
		} `json:"segments"`
	}
	var result struct {
		Version  int    `json:"version"`
		Voice    string `json:"voice_id"`
		Duration int64  `json:"duration_ms"`
		Segments []struct {
			ID    string `json:"id"`
			Start int64  `json:"start_ms"`
			End   int64  `json:"end_ms"`
		} `json:"segments"`
	}
	if json.Unmarshal(input, &original) != nil || json.Unmarshal(output, &result) != nil || result.Version != 1 || result.Voice != voice || result.Duration <= 0 || len(original.Segments) == 0 || len(original.Segments) != len(result.Segments) {
		return errors.New("métadonnées de rendu invalides")
	}
	var last int64
	for i, segment := range result.Segments {
		if segment.ID != original.Segments[i].ID || segment.Start < last || segment.End <= segment.Start || segment.End > result.Duration {
			return errors.New("segments de rendu invalides")
		}
		last = segment.End
	}
	return nil
}

// Validate the short window manifest before its lease-checked checkpoint.
func validateDubbingWindowMetadata(output, input []byte) error {
	var req struct {
		Version int   `json:"version"`
		Start   int64 `json:"start_ms"`
		End     int64 `json:"end_ms"`
	}
	var res struct {
		Version  int   `json:"version"`
		Start    int64 `json:"start_ms"`
		End      int64 `json:"end_ms"`
		Duration int64 `json:"duration_ms"`
	}
	if json.Unmarshal(input, &req) != nil || json.Unmarshal(output, &res) != nil || req.Version != 1 || res.Version != 1 || req.Start < 0 || req.End <= req.Start || req.End-req.Start > 60000 || res.Start != req.Start || res.End != req.End || res.Duration <= 0 || res.Duration-(req.End-req.Start) > 150 || (req.End-req.Start)-res.Duration > 150 {
		return errors.New("fenêtre incohérente")
	}
	return nil
}
