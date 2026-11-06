package studio

import (
	"context"
	"strings"
	"testing"
)

func TestLongDirectPlanUsesVerifiedVoiceActivity(t *testing.T) {
	sha := strings.Repeat("a", 64)
	p := Project{Media: "source.mp4", Generation: 1, Duration: 4000, Width: 640, Height: 360, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 100, SHA256: sha}, Segments: []Segment{{ID: "a", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour."}}}
	groups := []DubbingParagraph{{IDs: []string{"a"}, Start: 0, End: 4000, Text: "Bonjour."}}
	cp := directTakeCheckpoint{Audio: DubbingCheckpoint{AudioMS: 1000}, Align: DubbingCheckpoint{AudioMS: 1000}, Alignment: []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.9}]}`)}
	plan, err := planLongDirect(p, groups, []directTakeCheckpoint{cp}, "24/1", [][]int64{{0, 3900}})
	if err != nil {
		t.Fatal(err)
	}
	voice := inputFingerprint{Size: 100, SHA256: strings.Repeat("b", 64)}
	start := plan.Placements[0].VoiceStart
	activity := VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: voice.SHA256, DurationMS: plan.OutputMS, Regions: [][]int64{{start + 100, start + 900}}}
	built, err := finaliseLongDirect(context.Background(), p, groups, plan, "private/voice.flac", voice, activity)
	if err != nil || !strings.Contains(built.ASS, "Bonjour") || len(built.Windows) != 1 {
		t.Fatal("candidate", err)
	}
	activity.InputSHA256 = strings.Repeat("c", 64)
	if _, err = finaliseLongDirect(context.Background(), p, groups, plan, "private/voice.flac", voice, activity); err == nil {
		t.Fatal("wrong voice VAD accepted")
	}
	cp.Align.AudioMS++
	if _, err = planLongDirect(p, groups, []directTakeCheckpoint{cp}, "24/1", [][]int64{{0, 3900}}); err == nil {
		t.Fatal("wrong alignment duration accepted")
	}
}

// A two-hour input can grow while keeping the synthesized voice natural.
func TestTwoHourSourceMayProduceLongerOutput(t *testing.T) {
	sha := strings.Repeat("a", 64)
	p := Project{Media: "source.mp4", Generation: 1, Duration: 7200000, Width: 640, Height: 360, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 100, SHA256: sha}}
	groups := []DubbingParagraph{{IDs: []string{"a"}, Start: 0, End: 4000, Text: "Bonjour."}}
	take := directVoiceTake{DurationMS: 3000, Regions: [][]int64{{0, 3000}}}
	_, _, _, output, err := directTimeline(groups, []directVoiceTake{take}, p.Duration, "24/1", [][]int64{{0, 3900}})
	if err != nil || output <= p.Duration {
		t.Fatalf("expected a longer valid retimed timeline, got %d: %v", output, err)
	}
	cp := directTakeCheckpoint{Audio: DubbingCheckpoint{AudioMS: 3000}, Align: DubbingCheckpoint{AudioMS: 3000}, Alignment: []byte(`{"words":[]}`)}
	if plan, err := planLongDirect(p, groups, []directTakeCheckpoint{cp}, "24/1", [][]int64{{0, 3900}}); err != nil || plan.OutputMS != output {
		t.Fatalf("longer timeline was rejected: %d, %v", plan.OutputMS, err)
	}
}

func TestTwoHourSourceAtMinimumPlaybackSpeed(t *testing.T) {
	sha := strings.Repeat("a", 64)
	p := Project{Media: "source.mp4", Generation: 1, Duration: maxDubbingSourceMS, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 100, SHA256: sha}}
	groups := []DubbingParagraph{{IDs: []string{"a"}, Start: 0, End: p.Duration, Text: "Test."}}
	// After the 1.5 s introduction, this is exactly four output seconds
	// for each remaining source second, including the 550 ms voice margin.
	audioMS := (p.Duration-1500)*4 - 550
	cp := directTakeCheckpoint{Audio: DubbingCheckpoint{AudioMS: audioMS}, Align: DubbingCheckpoint{AudioMS: audioMS}, Alignment: []byte(`{"words":[]}`)}
	plan, err := planLongDirect(p, groups, []directTakeCheckpoint{cp}, "24/1", [][]int64{{0, p.Duration}})
	if err != nil || plan.OutputMS != 1500+(p.Duration-1500)*4 || plan.OutputMS > maxDubbingOutputMS {
		t.Fatalf("minimum-speed timeline: output=%d error=%v", plan.OutputMS, err)
	}
	cp.Audio.AudioMS += 1000
	cp.Align.AudioMS += 1000
	if _, err := planLongDirect(p, groups, []directTakeCheckpoint{cp}, "24/1", [][]int64{{0, p.Duration}}); err == nil {
		t.Fatal("accepted playback slower than 0.25x")
	}
}
