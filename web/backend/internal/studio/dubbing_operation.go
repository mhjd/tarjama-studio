package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// dubbingOperationKey binds a retry to the authorized snapshot and immutable
// execution recipe. The broker sees only a digest, not a user or project ID.
func dubbingOperationKey(w DubbingWork) (string, error) {
	if w.ID == "" || w.Owner == "" || w.ProjectID == "" || w.Version < 0 || w.Generation < 0 || w.Ordinal < 0 || !validVoice(w.Voice) || w.Recipe == "" || (w.Phase != "synthesize" && w.Phase != "align" && w.Phase != "render" && w.Phase != "assemble" && w.Phase != "extract") {
		return "", errors.New("Identité d'opération de doublage invalide")
	}
	identity := struct {
		Domain, Job, Owner, Project, Voice, Quality, Recipe, Phase string
		Version, Generation                                        int64
		Ordinal                                                    int
	}{"tarjama-dubbing-v1", w.ID, w.Owner, w.ProjectID, w.Voice, w.Quality, w.Recipe, w.Phase, w.Version, w.Generation, w.Ordinal}
	// Only the interrupted phase receives a new broker identity; old keys and
	// file paths for every completed phase are unchanged.
	token := ""
	if w.RecoveryToken != "" && w.Ordinal == w.RecoveryOrdinal && w.Phase == w.RecoveryPhase {
		token = w.RecoveryToken
	}
	if retry, ok := w.MemoryRetryTokens[recoveryUnit{w.Ordinal, w.Phase}]; ok {
		token = retry
	}
	if token != "" {
		if !pinIDPattern.MatchString(token) {
			return "", errors.New("Identité de reprise invalide")
		}
		identity.Domain += "/recovery/" + token
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return "dub-" + hex.EncodeToString(digest[:]), nil
}

// Compute input fingerprints once: a long extraction can otherwise hash tens
// of megabytes on every polling cycle while competing with the isolated job.
func dubbingInputFingerprints(local map[string][]byte) map[string]inputFingerprint {
	out := make(map[string]inputFingerprint, len(local))
	for name, data := range local {
		digest := sha256.Sum256(data)
		out[name] = inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}
	}
	return out
}
func currentInputsMismatch(local, remote map[string]inputFingerprint) bool {
	if len(local) != len(remote) {
		return true
	}
	for name, expected := range local {
		if remote[name] != expected {
			return true
		}
	}
	return false
}
