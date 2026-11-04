package studio

import (
	"context"
	"strings"
	"testing"
)

func TestDirectAlignedASSChecksWordsAndPreservesS1(t *testing.T) {
	p := Project{Width: 640, Height: 360, Segments: []Segment{{ID: "a", Start: 0, End: 1000, Arabic: "نص", French: "Bonjour"}, {ID: "b", Start: 1000, End: 2000, Arabic: "نص", French: "le monde."}}}
	g := []DubbingParagraph{{IDs: []string{"a", "b"}, Text: "Bonjour le monde."}}
	takes := []directVoiceTake{{DurationMS: 1500}}
	placement := []directPlacement{{Start: 0, End: 2000, VoiceStart: 300}}
	align := [][]byte{[]byte(`{"words":[{"word":"Bonjour","start":0,"end":0.4},{"word":"le","start":0.4,"end":0.6},{"word":"monde","start":0.6,"end":1.1}]}`)}
	ass, err := directAlignedASS(context.Background(), p, g, takes, placement, align)
	if err != nil || !strings.Contains(ass, "Bonjour le monde.") || p.Segments[0].Start != 0 {
		t.Fatal("S1 ou snapshot invalide", err)
	}
	align[0] = []byte(`{"words":[{"word":"erreur","start":0,"end":1}]}`)
	if _, err = directAlignedASS(context.Background(), p, g, takes, placement, align); err == nil {
		t.Fatal("texte différent accepté")
	}
}
