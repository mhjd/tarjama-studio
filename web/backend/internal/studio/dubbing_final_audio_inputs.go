package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
)

// twoLotFinalInputs is preparation only: it does not call or enable a broker.
// Local paths come from loadFinalAudioPlan, not an HTTP request. Recheck the
// exact broker contract and actual input immutability before any submission.
type twoLotFinalInputs struct {
	Manifest []byte
	Paths    map[string]string
	Identity map[string]inputFingerprint
}

func prepareTwoLotFinalInputs(plan finalAudioPlan, paths []string) (twoLotFinalInputs, error) {
	var result twoLotFinalInputs
	if plan.Version != 1 || plan.SampleRate != 48000 || len(plan.Parts) != 2 || len(paths) != 2 || plan.OutputSamples <= 0 || plan.OutputSamples > 2*60*48000 {
		return result, ErrConflict
	}
	var samples int64
	result.Paths = make(map[string]string, 2)
	result.Identity = make(map[string]inputFingerprint, 3)
	for i, part := range plan.Parts {
		name := []string{"part-0000.flac", "part-0001.flac"}[i]
		if part.Name != name || part.Samples <= 0 || part.Samples > 60*48000 || part.Size <= 0 || part.Size > 16<<20 || !validSHA(part.SHA256) || paths[i] == "" {
			return twoLotFinalInputs{}, ErrConflict
		}
		st, err := os.Lstat(paths[i])
		if err != nil || !st.Mode().IsRegular() {
			return twoLotFinalInputs{}, ErrConflict
		}
		fp, err := fingerprint(paths[i], 16<<20)
		if err != nil || fp.Size != part.Size || fp.SHA256 != part.SHA256 {
			return twoLotFinalInputs{}, ErrConflict
		}
		samples += part.Samples
		result.Paths[name] = paths[i]
		result.Identity[name] = fp
	}
	if samples != plan.OutputSamples {
		return twoLotFinalInputs{}, ErrConflict
	}
	manifest, err := json.Marshal(plan)
	if err != nil || len(manifest) > 256<<10 {
		return twoLotFinalInputs{}, ErrConflict
	}
	result.Manifest = manifest
	sum := sha256.Sum256(manifest)
	result.Identity["manifest.json"] = inputFingerprint{Size: int64(len(manifest)), SHA256: hex.EncodeToString(sum[:])}
	return result, nil
}
