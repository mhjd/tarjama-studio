package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

type directTakeCheckpoint struct {
	AudioPath string
	Audio     DubbingCheckpoint
	Alignment []byte
	Align     DubbingCheckpoint
}

// loadDirectTakeCheckpoints checks the durable identities, lease and pin for
// every take. It never accepts paths from the browser or executes media tools.
func (s *Store) loadDirectTakeCheckpoints(ctx context.Context, w DubbingWork, pinID, cache string) ([]directTakeCheckpoint, error) {
	if cache == "" || !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" || !pinIDPattern.MatchString(pinID) || len(w.Paragraphs) == 0 || len(w.Paragraphs) > 1000 {
		return nil, ErrConflict
	}
	if _, err := s.preparePinnedDirectRequest(ctx, w, pinID); err != nil {
		return nil, err
	}
	result := make([]directTakeCheckpoint, 0, len(w.Paragraphs))
	for i, g := range w.Paragraphs {
		var take directTakeCheckpoint
		for _, phase := range []string{"synthesize", "align"} {
			prev := w
			prev.Ordinal = i
			prev.Phase = phase
			cp, err := s.LoadDubbingCheckpoint(ctx, prev)
			if err != nil {
				return nil, err
			}
			if cp.SourcePinID != pinID && !s.recoveryAllowsHistoricalPin(ctx, w, cp.SourcePinID, pinID) {
				return nil, ErrConflict
			}
			if !validSHA(cp.ArtifactSHA256) || cp.AudioMS <= 0 {
				return nil, ErrConflict
			}
			key, err := dubbingOperationKey(prev)
			if err != nil {
				return nil, err
			}
			name, limit := "audio.wav", int64(16<<20)
			if phase == "align" {
				name, limit = "alignment.json", 1<<20
			}
			path := filepath.Join(cache, key, name)
			st, err := os.Lstat(path)
			if err != nil || !st.Mode().IsRegular() {
				return nil, errors.New("Checkpoint vocal indisponible")
			}
			fp, err := fingerprint(path, limit)
			if err != nil || fp.SHA256 != cp.ArtifactSHA256 {
				return nil, errors.New("Checkpoint vocal modifié")
			}
			if phase == "synthesize" {
				take.AudioPath = path
				take.Audio = cp
			} else {
				take.Alignment, err = os.ReadFile(path)
				hash := sha256.Sum256(take.Alignment)
				if err != nil || int64(len(take.Alignment)) != fp.Size || hex.EncodeToString(hash[:]) != cp.ArtifactSHA256 || validateBrokerAlignment(take.Alignment, g.Text, cp.AudioMS) != nil || cp.AudioMS != take.Audio.AudioMS {
					return nil, errors.New("Checkpoint d’alignement invalide")
				}
				take.Align = cp
			}
		}
		result = append(result, take)
	}
	if !s.HeartbeatDubbing(ctx, w) {
		return nil, errDubbingLeaseLost
	}
	return result, nil
}
