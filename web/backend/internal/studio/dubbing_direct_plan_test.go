package studio

import (
	"errors"
	"math"
	"testing"
)

func TestDirectTimelineRejectsExcessiveSlowdownWithoutChangingVoice(t *testing.T) {
	groups := []DubbingParagraph{{Start: 0, End: 4000}}
	takes := []directVoiceTake{{DurationMS: 4500, Regions: [][]int64{{0, 4500}}}}
	_, _, _, _, err := directTimeline(groups, takes, 4000, "24", [][]int64{{0, 3000}})
	if !errors.Is(err, errDubbingExcessiveSlowdown) || takes[0].DurationMS != 4500 {
		t.Fatal("slowdown should fail explicitly without modifying voice", err)
	}
}

func TestDirectTimelinePreservesNaturalVoiceAndSourceIntro(t *testing.T) {
	p, placements, windows, duration, err := directTimeline([]DubbingParagraph{{Start: 0, End: 4000}}, []directVoiceTake{{DurationMS: 2000, Regions: [][]int64{{100, 1800}}}}, 4000, "24", [][]int64{{0, 3000}})
	if err != nil || len(p) != 2 || p[0].SourceEnd != 1500 || len(placements) != 1 || placements[0].VoiceStart < 1500 || duration < 4000 || len(windows) != 1 {
		t.Fatal(p, placements, windows, duration, err)
	}
	if _, _, _, _, err = directTimeline([]DubbingParagraph{{Start: 0, End: 4000}}, []directVoiceTake{{DurationMS: 2000, Regions: [][]int64{{0, 1000}}}}, 4000, "24", nil); err == nil {
		t.Fatal("missing source speech accepted")
	}
}

func TestDirectTimelineLongFractionalCadence(t *testing.T) {
	pieces, _, _, duration, err := directTimeline([]DubbingParagraph{{Start: 0, End: 4000}}, []directVoiceTake{{DurationMS: 2000, Regions: [][]int64{{100, 1800}}}}, 7200000, "24168000/1008263", [][]int64{{0, 3000}})
	if err != nil || len(pieces) < 2 || duration < 7199000 || duration > 7201000 {
		t.Fatal("invalid long plan", duration, err)
	}
	// Bound error against the exact measured fraction, not a rounded 24 fps.
	fps := float64(24168000) / 1008263
	frames := math.Round(float64(duration) * fps / 1000)
	if math.Abs(float64(duration)-frames*1000/fps) > 0.51 {
		t.Fatal("output leaves frame grid")
	}
	if math.Abs(float64(duration)-frames*1000/24) < 1000 {
		t.Fatal("test does not distinguish rounded cadence over two hours")
	}
}
