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
	if w.ID == "" || w.Owner == "" || w.ProjectID == "" || w.Version < 0 || w.Generation < 0 || w.Ordinal < 0 || !validVoice(w.Voice) || w.Recipe == "" || (w.Phase != "synthesize" && w.Phase != "align" && w.Phase != "render" && w.Phase != "assemble") {
		return "", errors.New("Identité d'opération de doublage invalide")
	}
	identity := struct {
		Domain, Job, Owner, Project, Voice, Quality, Recipe, Phase string
		Version, Generation                                        int64
		Ordinal                                                    int
	}{"tarjama-dubbing-v1", w.ID, w.Owner, w.ProjectID, w.Voice, w.Quality, w.Recipe, w.Phase, w.Version, w.Generation, w.Ordinal}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return "dub-" + hex.EncodeToString(digest[:]), nil
}
