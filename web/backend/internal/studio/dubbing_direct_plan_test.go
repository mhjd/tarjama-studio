package studio

import "testing"

func TestDirectTimelinePreservesNaturalVoiceAndSourceIntro(t *testing.T) {
	p, placements, windows, duration, err := directTimeline([]DubbingParagraph{{Start: 0, End: 4000}}, []directVoiceTake{{DurationMS: 2000, Regions: [][]int64{{100, 1800}}}}, 4000, "24", [][]int64{{0, 3000}})
	if err != nil || len(p) != 2 || p[0].SourceEnd != 1500 || len(placements) != 1 || placements[0].VoiceStart < 1500 || duration < 4000 || len(windows) != 1 {
		t.Fatal(p, placements, windows, duration, err)
	}
	if _, _, _, _, err = directTimeline([]DubbingParagraph{{Start: 0, End: 4000}}, []directVoiceTake{{DurationMS: 2000, Regions: [][]int64{{0, 1000}}}}, 4000, "24", nil); err == nil {
		t.Fatal("missing source speech accepted")
	}
}
