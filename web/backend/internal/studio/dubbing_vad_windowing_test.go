package studio

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestLongVADWindowsPreserveBoundariesAndSilence(t *testing.T) {
	w, err := planLongVADWindows(120000)
	if err != nil || len(w) != 3 {
		t.Fatal(w, err)
	}
	r := []VADResult{
		{DurationMS: w[0].EndMS - w[0].StartMS, Regions: [][]int64{{55000, 58000}}},
		{DurationMS: w[1].EndMS - w[1].StartMS, Regions: [][]int64{{0, 2500}, {4500, 5500}}},
		{DurationMS: w[2].EndMS - w[2].StartMS, Regions: [][]int64{}},
	}
	got, err := mergeLongVADWindows(120000, w, r)
	if err != nil || !reflect.DeepEqual(got, [][]int64{{55000, 58000}, {60000, 61000}}) {
		t.Fatal(got, err)
	}
	bad := append([]vadWindow(nil), w...)
	bad[1].CoreStartMS++
	if _, err = mergeLongVADWindows(120000, bad, r); err == nil {
		t.Fatal("gap accepted")
	}
	r[1].Regions = [][]int64{{0, 2500}, {2000, 3000}}
	if _, err = mergeLongVADWindows(120000, w, r); err == nil {
		t.Fatal("overlap accepted")
	}
	if _, err = planLongVADWindows(maxDubbingOutputMS + 1); err == nil {
		t.Fatal("above 4 hours")
	}
	fourHours, err := planLongVADWindows(maxDubbingOutputMS)
	if err != nil || len(fourHours) == 0 || fourHours[len(fourHours)-1].CoreEndMS != maxDubbingOutputMS {
		t.Fatal("four-hour voice not covered", err)
	}
	long, err := planLongVADWindows(7200000)
	if err != nil {
		t.Fatal(err)
	}
	for _, window := range long {
		if window.EndMS-window.StartMS > 60000 {
			t.Fatal("window too long")
		}
	}
}

func TestLongVoiceVADVerifiesWindowAndPreservesSilence(t *testing.T) {
	voice := inputFingerprint{Size: 123, SHA256: strings.Repeat("a", 64)}
	windowFP := inputFingerprint{Size: 22, SHA256: strings.Repeat("b", 64)}
	var starts []int64
	callback := func(ctx context.Context, source inputFingerprint, samples, start, length int64) (inputFingerprint, VADResult, error) {
		if source != voice || samples != 120000*48 {
			t.Fatal("source identity changed")
		}
		starts = append(starts, start)
		regions := [][]int64{}
		if start == 0 {
			regions = [][]int64{{55000, 58000}}
		}
		if start == 55500*48 {
			regions = [][]int64{{0, 2500}, {4500, 5500}}
		}
		return windowFP, VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: windowFP.SHA256, DurationMS: length / 48, Regions: regions}, nil
	}
	result, err := prepareLongVoiceVAD(context.Background(), voice, 120000, callback)
	if err != nil || result.InputSHA256 != voice.SHA256 || !reflect.DeepEqual(result.Regions, [][]int64{{55000, 58000}, {60000, 61000}}) || len(starts) != 3 {
		t.Fatal(result, starts, err)
	}
	bad := func(ctx context.Context, source inputFingerprint, samples, start, length int64) (inputFingerprint, VADResult, error) {
		fp, v, e := callback(ctx, source, samples, start, length)
		v.InputSHA256 = strings.Repeat("c", 64)
		return fp, v, e
	}
	if _, err = prepareLongVoiceVAD(context.Background(), voice, 120000, bad); err == nil {
		t.Fatal("wrong window identity accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = prepareLongVoiceVAD(ctx, voice, 120000, callback); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
}
