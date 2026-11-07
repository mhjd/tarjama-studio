package studio

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestDubbingOperationKeyBindsSnapshot(t *testing.T) {
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Voice: "4482", Quality: "high", Recipe: "recipe", Version: 2, Generation: 3, Phase: "align", Ordinal: 1}
	first, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	again, err := dubbingOperationKey(w)
	if err != nil || first != again {
		t.Fatal("unstable key")
	}
	changes := []func(*DubbingWork){func(v *DubbingWork) { v.Owner = "other" }, func(v *DubbingWork) { v.ProjectID = "other" }, func(v *DubbingWork) { v.ID = "other" }, func(v *DubbingWork) { v.Version++ }, func(v *DubbingWork) { v.Generation++ }, func(v *DubbingWork) { v.Voice = "1770" }, func(v *DubbingWork) { v.Quality = "low" }, func(v *DubbingWork) { v.Recipe = "updated" }, func(v *DubbingWork) { v.Phase = "render" }, func(v *DubbingWork) { v.Ordinal++ }}
	for _, change := range changes {
		v := w
		change(&v)
		k, e := dubbingOperationKey(v)
		if e != nil || k == first {
			t.Fatal("identity change did not change key", e)
		}
	}
	w.Phase = "arbitrary"
	if _, err := dubbingOperationKey(w); err == nil {
		t.Fatal("invalid phase accepted")
	}
}

func TestDubbingRecoveryKeyChangesOnlyInterruptedPhase(t *testing.T) {
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Version: 1, Generation: 1, Phase: "synthesize", Ordinal: 34}
	old, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	w.RecoveryOrdinal, w.RecoveryPhase, w.RecoveryToken = 34, "synthesize", strings.Repeat("a", 32)
	retry, err := dubbingOperationKey(w)
	if err != nil || retry == old {
		t.Fatal("interrupted phase did not receive a new key", err)
	}
	w.Ordinal = 33
	before, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	w.RecoveryToken = ""
	after, err := dubbingOperationKey(w)
	if err != nil || before != after {
		t.Fatal("completed key changed", err)
	}
	w.Ordinal = 34
	w.RecoveryToken = "invalid"
	if _, err = dubbingOperationKey(w); err == nil {
		t.Fatal("invalid recovery token accepted")
	}
}

// A second failure cannot be recovered by overwriting migration 018's single
// retry row: ordinal 34 already has a checkpoint at its first retry key.
func TestSecondRecoveryMustPreservePriorRetryKey(t *testing.T) {
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Version: 1, Generation: 1, Phase: "synthesize", Ordinal: 34, RecoveryOrdinal: 34, RecoveryPhase: "synthesize", RecoveryToken: strings.Repeat("a", 32)}
	priorKey, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	w.RecoveryOrdinal, w.RecoveryToken = 39, strings.Repeat("b", 32)
	keyAfterOverwrite, err := dubbingOperationKey(w)
	if err != nil {
		t.Fatal(err)
	}
	if priorKey == keyAfterOverwrite {
		t.Fatal("test does not expose loss of first retry key")
	}
}

func TestDubbingRejectsDifferentRecoveredInputs(t *testing.T) {
	data := []byte("ancien")
	sum := sha256.Sum256(data)
	remote := map[string]inputFingerprint{"text.txt": {Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}}
	if currentInputsMismatch(dubbingInputFingerprints(map[string][]byte{"text.txt": data}), remote) {
		t.Fatal("same input rejected")
	}
	if !currentInputsMismatch(dubbingInputFingerprints(map[string][]byte{"text.txt": []byte("autre")}), remote) {
		t.Fatal("changed input accepted")
	}
	if !currentInputsMismatch(dubbingInputFingerprints(map[string][]byte{"text.txt": data, "audio.wav": data}), remote) {
		t.Fatal("missing input accepted")
	}
}
