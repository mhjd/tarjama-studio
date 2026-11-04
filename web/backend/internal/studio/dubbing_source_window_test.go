package studio

import (
	"encoding/json"
	"math/big"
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

func TestRealConferenceWindowFractionalCadence(t *testing.T) {
	sha := "04dc19fdbdaf1c21e525e3f014583fb3654693e37866630bd67d9048a5253ce4"
	p := Project{Media: "sirat-62-146-qualification.mp4", Generation: 1, Duration: 84000, MediaIdentity: &MediaIdentity{Name: "sirat-62-146-qualification.mp4", Generation: 1, Size: 26159673, SHA256: sha}}
	w, err := buildSourceWindowManifest(p, 0, 96000)
	if err != nil {
		t.Fatal(err)
	}
	info := directWindowInfo{Version: 1, SourceSHA256: sha, StartSample: 0, Samples: 96000, DurationMS: 2000, FPS: "24168000/1008263"}
	raw, _ := json.Marshal(info)
	got, err := validateDirectWindowInfo(raw, p, w)
	if err != nil || got.FPS != info.FPS {
		t.Fatal("real metadata rejected or cadence changed", err)
	}
	fps, ok := parseDirectFPS(got.FPS)
	if !ok || fps.Cmp(big.NewRat(24168000, 1008263)) != 0 {
		t.Fatal("cadence was rounded")
	}
	// Compare the exact number of frames in two hours, not an integer FPS.
	exact := new(big.Rat).Mul(fps, big.NewRat(7200, 1))
	want := new(big.Rat).SetFrac(big.NewInt(24168000*7200), big.NewInt(1008263))
	if exact.Cmp(want) != 0 {
		t.Fatal("cadence drift")
	}
	for _, invalid := range []string{"0/1", "1/0", "61/1", "2147483648/100000000", "24168000/1008263/1", "1e1", "-24/1", "99999999999/9999999999"} {
		info.FPS = invalid
		raw, _ = json.Marshal(info)
		if _, err = validateDirectWindowInfo(raw, p, w); err == nil {
			t.Fatalf("invalid cadence accepted: %s", invalid)
		}
	}
	info.FPS = "24168000/1008263"
	info.Samples--
	raw, _ = json.Marshal(info)
	if _, err = validateDirectWindowInfo(raw, p, w); err == nil {
		t.Fatal("mismatched samples accepted")
	}
}
