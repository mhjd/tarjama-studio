package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ShortDubbingInputs constructs only the bounded qualification recipe. It is
// not enabled by the application. Long sources and gaps need a separate plan.
type ShortDubbingInputs struct {
	Store          *Store
	Storage, Cache string
}

func (l *ShortDubbingInputs) Load(ctx context.Context, w DubbingWork) (map[string][]byte, error) {
	if l.Store == nil || l.Storage == "" || l.Cache == "" || w.Recipe != dubbingRecipe || !l.Store.HeartbeatDubbing(ctx, w) {
		return nil, ErrConflict
	}
	p, err := l.Store.Get(ctx, w.Owner, w.ProjectID)
	if err != nil {
		return nil, err
	}
	if p.Version != w.Version || p.Generation != w.Generation || p.Media == "" || p.Media != w.Project.Media {
		return nil, ErrConflict
	}
	// Keep the current test profile honest: only a contiguous plan covering
	// the complete source is accepted; gaps require a separate media plan.
	count := len(w.Paragraphs)
	if !validShortDubbingPlan(w.Paragraphs, p.Duration) {
		return nil, errors.New("Ce projet nécessite un plan de fenêtres non encore disponible")
	}

	readCheckpoint := func(phase, name string, ordinal int, limit int64) ([]byte, DubbingCheckpoint, error) {
		prev := w
		prev.Phase = phase
		prev.Ordinal = ordinal
		cp, err := l.Store.LoadDubbingCheckpoint(ctx, prev)
		if err != nil {
			return nil, cp, err
		}
		key, err := dubbingOperationKey(prev)
		if err != nil {
			return nil, cp, err
		}
		path := filepath.Join(l.Cache, key, name)
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
			return nil, cp, errors.New("Fichier de checkpoint indisponible")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, cp, err
		}
		got := dubbingInputFingerprints(map[string][]byte{name: b})[name]
		if got.SHA256 != cp.ArtifactSHA256 {
			return nil, cp, errors.New("Fichier de checkpoint modifié")
		}
		return b, cp, nil
	}
	switch w.Phase {
	case "extract":
		if w.Ordinal < 0 || w.Ordinal >= count || !strings.HasSuffix(p.Media, ".mp4") || !safeID.MatchString(strings.TrimSuffix(p.Media, ".mp4")) {
			return nil, errors.New("Média invalide")
		}
		path := storagePath(l.Storage, p.Media)
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > 32<<20 {
			return nil, errors.New("Source indisponible ou trop volumineuse pour le profil de test")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if int64(len(data)) != st.Size() {
			return nil, ErrConflict
		}
		fp := dubbingInputFingerprints(map[string][]byte{"source.mp4": data})["source.mp4"]
		if p.MediaIdentity != nil && (!currentMediaIdentity(p) || p.MediaIdentity.Size != fp.Size || p.MediaIdentity.SHA256 != fp.SHA256) {
			return nil, ErrConflict
		}
		manifest, err := json.Marshal(map[string]any{"version": 1, "start_ms": w.Paragraphs[w.Ordinal].Start, "end_ms": w.Paragraphs[w.Ordinal].End, "source": map[string]any{"size": fp.Size, "sha256": fp.SHA256}})
		if err != nil {
			return nil, err
		}
		latest, err := l.Store.Get(ctx, w.Owner, w.ProjectID)
		if err != nil || latest.Media != p.Media || latest.Version != w.Version || latest.Generation != w.Generation || !l.Store.HeartbeatDubbing(ctx, w) {
			return nil, ErrConflict
		}
		return map[string][]byte{"source.mp4": data, "manifest.json": manifest}, nil
	case "render":
		if w.Ordinal < 0 || w.Ordinal >= count {
			return nil, ErrConflict
		}
		paragraph := w.Paragraphs[w.Ordinal]
		source, sourceCP, err := readCheckpoint("extract", "result.mp4", w.Ordinal, 8<<20)
		if err != nil {
			return nil, err
		}
		audio, audioCP, err := readCheckpoint("synthesize", "audio.wav", w.Ordinal, 8<<20)
		if err != nil {
			return nil, err
		}
		alignment, _, err := readCheckpoint("align", "alignment.json", w.Ordinal, 1<<20)
		if err != nil {
			return nil, err
		}
		if sourceCP.SourceMS != paragraph.End-paragraph.Start || audioCP.AudioMS <= 0 {
			return nil, ErrConflict
		}
		segments := make([]map[string]any, 0, len(paragraph.IDs))
		j := 0
		for _, segment := range w.Project.Segments {
			if j < len(paragraph.IDs) && segment.ID == paragraph.IDs[j] {
				segments = append(segments, map[string]any{"id": segment.ID, "start_ms": segment.Start - paragraph.Start, "end_ms": segment.End - paragraph.Start, "french": segment.French})
				j++
			}
		}
		if j != len(paragraph.IDs) {
			return nil, errors.New("Segments de rendu incohérents")
		}
		inputs := map[string][]byte{"source.mp4": source, "audio.wav": audio, "alignment.json": alignment}
		manifest, err := json.Marshal(map[string]any{"version": 1, "source_ms": sourceCP.SourceMS, "voice_seconds": float64(audioCP.AudioMS) / 1000, "inputs": jsonFingerprints(dubbingInputFingerprints(inputs)), "segments": segments})
		if err != nil {
			return nil, err
		}
		inputs["manifest.json"] = manifest
		if !l.Store.HeartbeatDubbing(ctx, w) {
			return nil, ErrConflict
		}
		return inputs, nil
	case "assemble":
		if w.Ordinal != count {
			return nil, ErrConflict
		}
		inputs := make(map[string][]byte, count+1)
		units := make([]map[string]any, 0, count)
		for i := 0; i < count; i++ {
			data, _, err := readCheckpoint("render", "result.mp4", i, 8<<20)
			if err != nil {
				return nil, err
			}
			name := fmt.Sprintf("unit-%04d.mp4", i)
			inputs[name] = data
			fp := dubbingInputFingerprints(map[string][]byte{name: data})[name]
			units = append(units, map[string]any{"size": fp.Size, "sha256": fp.SHA256})
		}
		manifest, err := json.Marshal(map[string]any{"version": 1, "units": units})
		if err != nil {
			return nil, err
		}
		if !l.Store.HeartbeatDubbing(ctx, w) {
			return nil, ErrConflict
		}
		inputs["manifest.json"] = manifest
		return inputs, nil
	default:
		return nil, errors.New("Phase média invalide")
	}
}

func jsonFingerprints(in map[string]inputFingerprint) map[string]any {
	out := make(map[string]any, len(in))
	for name, fp := range in {
		out[name] = map[string]any{"size": fp.Size, "sha256": fp.SHA256}
	}
	return out
}

func validShortDubbingPlan(parts []DubbingParagraph, duration int64) bool {
	if len(parts) < 1 || len(parts) > 3 || parts[0].Start != 0 || parts[len(parts)-1].End != duration {
		return false
	}
	for i, part := range parts {
		if part.End <= part.Start || part.End-part.Start > 60000 || (i > 0 && parts[i-1].End != part.Start) {
			return false
		}
	}
	return true
}
