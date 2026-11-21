package studio

import (
	"encoding/json"
	"testing"
)

func TestTranslationChunkFiveMinutesPreservesSubtitleBoundaries(t *testing.T) {
	s := []Segment{
		{ID: "a", Start: 0, End: 150000, Arabic: "أ"},
		{ID: "b", Start: 150000, End: 300000, Arabic: "ب"},
		{ID: "c", Start: 300000, End: 455000, Arabic: "ج"},
		{ID: "d", Start: 455000, End: 600000, Arabic: "د"},
		{ID: "e", Start: 600000, End: 610000, Arabic: "هـ"},
	}
	groups, err := resumeTextChunks(s, nil, "translate")
	if err != nil || len(groups) != 3 || len(groups[0]) != 2 || len(groups[1]) != 2 || groups[2][0].ID != "e" {
		t.Fatalf("translation boundaries: %v %v", groups, err)
	}
	if len(textChunksForKind(s, "cleanup")) != 2 || len(textChunksForKind(s, "cleanup")[0]) != 4 {
		t.Fatal("correction boundaries changed")
	}
	raw := json.RawMessage(`{"segments":[{"id":"a","text":"a"},{"id":"b","text":"b"},{"id":"c","text":"c"}]}`)
	resumed, err := resumeTextChunks(s, []json.RawMessage{raw}, "translate")
	if err != nil || len(resumed) != 2 || len(resumed[0]) != 3 || resumed[1][0].ID != "d" {
		t.Fatalf("previous checkpoint not preserved: %v %v", resumed, err)
	}
}
