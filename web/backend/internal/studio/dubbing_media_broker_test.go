package studio

import (
	"context"
	"testing"
)

func TestDubbingRenderMetadata(t *testing.T) {
	in := []byte(`{"segments":[{"id":"one"},{"id":"two"}]}`)
	valid := []byte(`{"version":1,"voice_id":"4482","duration_ms":1000,"segments":[{"id":"one","start_ms":0,"end_ms":400},{"id":"two","start_ms":400,"end_ms":900}]}`)
	if err := validateDubbingRenderMetadata(valid, in, "4482"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{[]byte(`{"version":1,"voice_id":"1770","duration_ms":1000,"segments":[{"id":"one","start_ms":0,"end_ms":400},{"id":"two","start_ms":400,"end_ms":900}]}`), []byte(`{"version":1,"voice_id":"4482","duration_ms":1000,"segments":[{"id":"two","start_ms":0,"end_ms":400},{"id":"one","start_ms":400,"end_ms":900}]}`), []byte(`{"version":1,"voice_id":"4482","duration_ms":1000,"segments":[{"id":"one","start_ms":0,"end_ms":600},{"id":"two","start_ms":400,"end_ms":900}]}`)} {
		if validateDubbingRenderMetadata(bad, in, "4482") == nil {
			t.Fatal("métadonnées invalides acceptées")
		}
	}
}

func TestDubbingAssemblerRejectsUnsupportedUnitCounts(t *testing.T) {
	exec := &BrokerDubbingMediaExecutor{Client: &IsolatedClient{}, Root: t.TempDir(), LoadInputs: func(context.Context, DubbingWork) (map[string][]byte, error) {
		t.Fatal("ne doit pas charger d'entrées")
		return nil, nil
	}}
	for _, count := range []int{0, 1, 2, 4} {
		work := DubbingWork{Voice: "4482", Phase: "assemble", Ordinal: count, Paragraphs: make([]DubbingParagraph, count)}
		if _, err := exec.Prepare(context.Background(), work); err == nil {
			t.Fatalf("%d unités acceptées", count)
		}
	}
}
