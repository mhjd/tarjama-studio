package studio

import "testing"

func TestAudioBatchPlanPreservesTakesAndSilence(t *testing.T) {
	takes := make([]directTakeCheckpoint, 5)
	places := make([]directPlacement, 5)
	for i, start := range []int64{1000, 2000, 3000, 59000, 125000} {
		takes[i].Audio.AudioMS = 1000
		places[i] = directPlacement{VoiceStart: start, End: start + 1000}
	}
	batches, err := planAudioBatches(takes, places, 190000)
	if err != nil {
		t.Fatal(err)
	}
	var cursor int64
	var seen []int
	silence := false
	for _, b := range batches {
		if b.StartMS != cursor || b.EndMS-b.StartMS > 60000 || len(b.TakeIndices) > 3 {
			t.Fatal("discontinuity", b)
		}
		cursor = b.EndMS
		if len(b.TakeIndices) == 0 {
			silence = true
		}
		seen = append(seen, b.TakeIndices...)
	}
	if cursor != 190000 || len(seen) != 5 || !silence {
		t.Fatal("lost take or silence", batches)
	}
	places[1].VoiceStart = 1500
	if _, err = planAudioBatches(takes, places, 190000); err == nil {
		t.Fatal("overlap accepted")
	}
}

func TestAudioBatchRejectsTakeLongerThanLimit(t *testing.T) {
	takes := []directTakeCheckpoint{{Audio: DubbingCheckpoint{AudioMS: 60001}}}
	places := []directPlacement{{VoiceStart: 0, End: 70000}}
	if _, err := planAudioBatches(takes, places, 70000); err == nil {
		t.Fatal("oversize take accepted")
	}
}
