package studio

import "testing"

func TestBrokerAlignmentValidation(t *testing.T) {
	text := "À l’école, c’est déjà fini."
	valid := []byte(`{"words":[{"word":"À","start":0,"end":0.2},{"word":"l’école,","start":0.2,"end":0.5},{"word":"c’est","start":0.5,"end":0.8},{"word":"déjà","start":0.8,"end":1},{"word":"fini.","start":1,"end":1.2}]}`)
	if err := validateBrokerAlignment(valid, text, 1200); err != nil {
		t.Fatal(err)
	}
	cases := [][]byte{[]byte(`{"words":[]}`), []byte(`{"words":[{"word":"autre","start":0,"end":0.2}]}`), []byte(`{"words":[{"word":"À","start":0,"end":20}]}`), []byte(`null`)}
	for _, raw := range cases {
		if validateBrokerAlignment(raw, text, 1200) == nil {
			t.Fatal("alignement invalide accepté")
		}
	}
}

func TestDubbingPendingRemoteStates(t *testing.T) {
	for _, state := range []string{"staging", "queued", "starting", "running", "cancelling", "collecting", "cleaning"} {
		if !dubbingRemotePending(state) {
			t.Fatal("état rejeté", state)
		}
	}
	for _, state := range []string{"succeeded", "failed", "cancelled", "expired", "unknown"} {
		if dubbingRemotePending(state) {
			t.Fatal("état accepté", state)
		}
	}
}
