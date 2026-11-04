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
