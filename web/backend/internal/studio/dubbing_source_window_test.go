package studio

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSourceWindowPlanIsContiguousAndBounded(t *testing.T) {
	p := Project{Media: "source.mp4", Generation: 1, Duration: 66000, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 123, SHA256: strings.Repeat("a", 64)}}
	w, err := planSourceWindows(p)
	if err != nil || len(w) != 2 || w[0].StartSample != 0 || w[0].WindowSamples != 2880000 || w[1].StartSample != 2880000 || w[1].WindowSamples != 288000 {
		t.Fatal("fenêtres", w, err)
	}
	if _, err = buildSourceWindowManifest(p, 1, 48000); err == nil {
		t.Fatal("fraction de milliseconde acceptée")
	}
	if _, err = buildSourceWindowManifest(p, 64*48000, 3*48000); err == nil {
		t.Fatal("dépassement source accepté")
	}
	info := directWindowInfo{Version: 1, SourceSHA256: p.MediaIdentity.SHA256, StartSample: w[1].StartSample, Samples: w[1].WindowSamples, DurationMS: 6000, FPS: "24/1"}
	raw, _ := json.Marshal(info)
	if _, err = validateDirectWindowInfo(raw, p, w[1]); err != nil {
		t.Fatal(err)
	}
	info.Samples--
	raw, _ = json.Marshal(info)
	if _, err = validateDirectWindowInfo(raw, p, w[1]); err == nil {
		t.Fatal("sample mismatch accepted")
	}
}
