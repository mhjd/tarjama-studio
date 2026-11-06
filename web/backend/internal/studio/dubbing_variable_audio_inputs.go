package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

type variableAudioPart struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Samples int64  `json:"samples"`
}
type variableAudioManifest struct {
	Version       int                 `json:"version"`
	SampleRate    int                 `json:"sample_rate"`
	OutputSamples int64               `json:"output_samples"`
	Parts         []variableAudioPart `json:"parts"`
}

// Prepare only from server-owned planned intervals and checked checkpoints.
// This does not make paths immutable or submit to a broker.
func prepareVariableAudioInputs(batches []audioBatch, paths []string, fingerprints []inputFingerprint, outputMS int64) ([]byte, string, map[string]string, error) {
	if len(batches) == 0 || len(batches) > 1000 || len(paths) != len(batches) || len(fingerprints) != len(batches) || outputMS <= 0 || outputMS > maxDubbingOutputMS {
		return nil, "", nil, ErrConflict
	}
	m := variableAudioManifest{Version: 2, SampleRate: 48000, Parts: make([]variableAudioPart, 0, len(batches))}
	files := make(map[string]string)
	var cursor int64
	for i, b := range batches {
		if b.StartMS != cursor || b.EndMS <= b.StartMS || b.EndMS-b.StartMS > 60000 {
			return nil, "", nil, ErrConflict
		}
		samples := (b.EndMS - b.StartMS) * 48
		part := variableAudioPart{Samples: samples}
		if len(b.TakeIndices) == 0 {
			if paths[i] != "" || fingerprints[i] != (inputFingerprint{}) {
				return nil, "", nil, ErrConflict
			}
			part.Kind = "silence"
		} else {
			if len(b.TakeIndices) > 3 || paths[i] == "" || !validSHA(fingerprints[i].SHA256) {
				return nil, "", nil, ErrConflict
			}
			st, err := os.Lstat(paths[i])
			if err != nil || !st.Mode().IsRegular() {
				return nil, "", nil, ErrConflict
			}
			actual, err := fingerprint(paths[i], 16<<20)
			if err != nil || actual != fingerprints[i] {
				return nil, "", nil, ErrConflict
			}
			part.Kind, part.Name, part.Size, part.SHA256 = "audio", fmt.Sprintf("part-%04d.flac", i), actual.Size, actual.SHA256
			files[part.Name] = paths[i]
		}
		m.Parts = append(m.Parts, part)
		m.OutputSamples += samples
		cursor = b.EndMS
	}
	if cursor != outputMS {
		return nil, "", nil, ErrConflict
	}
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > 256<<10 {
		return nil, "", nil, ErrConflict
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), files, nil
}
