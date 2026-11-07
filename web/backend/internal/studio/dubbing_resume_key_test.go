package studio

import (
	"strings"
	"testing"
)

func TestResumeCheckpointVerifierKeyMatchesGo(t *testing.T) {
	w := DubbingWork{ID: "955d0ec1fa2ba59703cd6d166046e6af", Owner: strings.Repeat("a", 32), ProjectID: strings.Repeat("b", 32), Voice: "4482", Quality: "low", Recipe: "direct-v1", Phase: "synthesize", Version: 1, Generation: 1, Ordinal: 34, RecoveryOrdinal: 34, RecoveryPhase: "synthesize", RecoveryToken: strings.Repeat("c", 32)}
	key, err := dubbingOperationKey(w)
	if err != nil || key != "dub-de4fe569531c254b7d0859a74cb96c9bdd9fb29278cc3af12b74686162281835" {
		t.Fatal("resume verifier key differs", key, err)
	}
}
