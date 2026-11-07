package studio

import (
	"encoding/json"
	"os"
	"testing"
)

func TestPrivateRepeatParagraphPreflight(t *testing.T) {
	path := os.Getenv("TARJAMA_PRIVATE_REPEAT_SEGMENTS")
	if path == "" {
		t.Skip("private repeated fixture not supplied")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("private fixture unavailable")
	}
	var document struct {
		Segments []Segment `json:"segments"`
	}
	if len(raw) > 8<<20 || json.Unmarshal(raw, &document) != nil {
		t.Fatal("invalid private fixture")
	}
	parts, err := dubbingParagraphs(document.Segments)
	if err != nil {
		t.Fatal("cannot group private fixture", err)
	}
	if len(parts) == 0 || len(parts) > 1000 {
		t.Fatalf("paragraph limit exceeded: %d", len(parts))
	}
	t.Logf("private repeated fixture: segments=%d paragraphs=%d; no model invoked", len(document.Segments), len(parts))
}
