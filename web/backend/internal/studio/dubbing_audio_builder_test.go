package studio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type audioServicesFixture struct {
	sourceSHA, voicePath string
	voice                inputFingerprint
	manifest             audioComposeManifest
	calls                []string
}

func TestDirectVoiceDuckingWindowsDoNotBridgeLongPause(t *testing.T) {
	places := []directPlacement{{VoiceStart: 1000}, {VoiceStart: 10000}}
	takes := []directVoiceTake{{DurationMS: 2000}, {DurationMS: 2000}}
	windows, err := directVoiceDuckingWindows(places, takes, [][]int64{{1200, 2500}, {10200, 11500}}, 13000)
	if err != nil || len(windows) != 2 || windows[0][0] != 1200 || windows[0][1] != 2800 || windows[1][0] != 10200 || windows[1][1] != 11800 {
		t.Fatal(windows, err)
	}
	if _, err = directVoiceDuckingWindows(places, takes, [][]int64{{10200, 11500}, {1200, 2500}}, 13000); err == nil {
		t.Fatal("unordered activity accepted")
	}
	if _, err = directVoiceDuckingWindows(places, takes, [][]int64{{1200, 2500}}, 13000); err == nil {
		t.Fatal("missing voice accepted")
	}
}

func (s *audioServicesFixture) SourceVAD(_ context.Context, _ string, d int64) (VADResult, error) {
	s.calls = append(s.calls, "source-vad")
	return VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: s.sourceSHA, DurationMS: d, Regions: [][]int64{{0, d - 100}}}, nil
}
func (s *audioServicesFixture) Compose(_ context.Context, m audioComposeManifest, _ []directTakeCheckpoint) (string, inputFingerprint, error) {
	s.calls = append(s.calls, "compose")
	s.manifest = m
	return s.voicePath, s.voice, nil
}
func (s *audioServicesFixture) VoiceVAD(_ context.Context, _ string, d int64) (VADResult, error) {
	s.calls = append(s.calls, "voice-vad")
	start := s.manifest.Takes[0].StartSample / 48
	return VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: s.voice.SHA256, DurationMS: d, Regions: [][]int64{{start + 100, start + 900}}}, nil
}

func TestBuildDirectAudioPlanShortSynthetic(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "source.flac")
	voicePath := filepath.Join(root, "voice.flac")
	takePath := filepath.Join(root, "take.wav")
	for _, p := range []string{sourcePath, voicePath, takePath} {
		if err := os.WriteFile(p, []byte(p), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source, _ := fingerprint(sourcePath, 16<<20)
	voice, _ := fingerprint(voicePath, 16<<20)
	take, _ := fingerprint(takePath, 16<<20)
	sha := strings.Repeat("a", 64)
	p := Project{Media: "source.mp4", Generation: 1, Duration: 4000, Width: 640, Height: 360, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 100, SHA256: sha}, Segments: []Segment{{ID: "a", Start: 0, End: 4000, Arabic: "نص", French: "Bonjour."}}}
	groups := []DubbingParagraph{{IDs: []string{"a"}, Start: 0, End: 4000, Text: "Bonjour."}}
	cp := directTakeCheckpoint{AudioPath: takePath, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: take.SHA256}, Align: DubbingCheckpoint{AudioMS: 1000}, Alignment: []byte(`{"words":[{"word":"Bonjour","start":0.1,"end":0.9}]}`)}
	svc := &audioServicesFixture{sourceSHA: source.SHA256, voicePath: voicePath, voice: voice}
	info := []byte(`{"version":1,"source_sha256":"` + sha + `","duration_ms":4000,"fps":"24/1"}`)
	result, err := buildDirectAudioPlan(context.Background(), p, groups, []directTakeCheckpoint{cp}, info, sourcePath, source, svc)
	if err != nil || len(result.Windows) != 1 || !strings.Contains(result.ASS, "Bonjour") || strings.Join(svc.calls, ",") != "source-vad,compose,voice-vad" {
		t.Fatal("orchestration", svc.calls, err)
	}
	info = []byte(`{"version":1,"source_sha256":"` + strings.Repeat("b", 64) + `","duration_ms":4000,"fps":"24/1"}`)
	if _, err = buildDirectAudioPlan(context.Background(), p, groups, []directTakeCheckpoint{cp}, info, sourcePath, source, svc); err == nil {
		t.Fatal("wrong source accepted")
	}
}
