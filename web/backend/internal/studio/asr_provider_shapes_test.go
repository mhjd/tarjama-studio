package studio

import (
	"strings"
	"testing"
)

// Public-corpus Groq responses can have number-only segment text (sometimes
// repeated), alongside a richer Arabic word stream. Equality or completeness
// checks against segment text must not turn these usable responses into errors
// or discard the Arabic words. Shapes reproduced without private user data.
func TestASRNumberOnlySegmentsKeepRicherWordAlignment(t *testing.T) {
	for _, text := range []string{"2021 2000 2500", "1300 1300", "30 30"} {
		words := []ASRWord{{Start: 0, End: 2, Word: "سوقها"}, {Start: 2, End: 4, Word: "2021"}, {Start: 4, End: 6, Word: "1300"}, {Start: 6, End: 8, Word: "2000"}, {Start: 8, End: 10, Word: "2500"}, {Start: 10, End: 12, Word: "30%"}}
		response := ASRResponse{Segments: []ASRSegment{{Start: 0, End: 12, Text: text}}, Words: words}
		got, err := MergeASR([]ASRChunk{{Duration: 12, Response: response}}, 12000)
		if err != nil {
			t.Fatalf("text %q: %v", text, err)
		}
		var parts []string
		for _, s := range got {
			parts = append(parts, s.Arabic)
		}
		if strings.Join(parts, " ") != "سوقها 2021 1300 2000 2500 30%" {
			t.Fatalf("richer alignment lost for %q: %#v", text, got)
		}
	}
}

// A real short-corpus response extended to 89.98 s for 61.2725 s of audio.
// This shape checks the existing conservative recovery, without claiming that
// text generated on music/silence is acoustically correct.
func TestASRShortPublicCorpusOutOfAudioRecovery(t *testing.T) {
	r := ASRResponse{Segments: []ASRSegment{{Start: 0, End: 89.98, Text: "مرحبا بكم اليوم خارج"}}, Words: []ASRWord{{Start: 1, End: 2, Word: "مرحبا"}, {Start: 62, End: 63, Word: "بكم"}, {Start: 80, End: 81, Word: "اليوم"}, {Start: 89, End: 89.98, Word: "خارج"}}}
	got, err := MergeASR([]ASRChunk{{Duration: 61.2725, Response: r}}, 61273)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Arabic != "مرحبا" || got[0].End > 61273 {
		t.Fatalf("unexpected recovery: %#v", got)
	}
}
