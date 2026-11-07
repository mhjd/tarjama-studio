package studio

import (
	"context"
	"encoding/json"
)

// VAD windows are a qualification candidate. Overlap gives the detector local
// context; it is not proof that independent WebRTC runs match one continuous
// run. Each core owns its own timeline, so no region is duplicated or stretched.
type vadWindow struct {
	StartMS, EndMS         int64
	CoreStartMS, CoreEndMS int64
}

func planLongVADWindows(durationMS int64) ([]vadWindow, error) {
	if durationMS <= 0 || durationMS > maxDubbingOutputMS {
		return nil, ErrConflict
	}
	const core int64 = 57000
	const overlap int64 = 1500
	var windows []vadWindow
	for start := int64(0); start < durationMS; {
		end := min(start+core, durationMS)
		windows = append(windows, vadWindow{StartMS: max(int64(0), start-overlap), EndMS: min(durationMS, end+overlap), CoreStartMS: start, CoreEndMS: end})
		start = end
	}
	return windows, nil
}

// Results are relative to each extracted window and must already have passed
// the broker's identity, ordering and sample-count validation. No false gap is
// bridged: only exactly touching positive regions are merged.
func mergeLongVADWindows(durationMS int64, windows []vadWindow, results []VADResult) ([][]int64, error) {
	if durationMS <= 0 || durationMS > maxDubbingOutputMS || len(windows) == 0 || len(windows) != len(results) || len(windows) > 1000 {
		return nil, ErrConflict
	}
	out := make([][]int64, 0)
	var cursor int64
	for i, w := range windows {
		if w.CoreStartMS != cursor || w.CoreEndMS <= w.CoreStartMS || w.StartMS < 0 || w.StartMS > w.CoreStartMS || w.EndMS < w.CoreEndMS || w.EndMS > durationMS || w.EndMS-w.StartMS > 60000 {
			return nil, ErrConflict
		}
		r := results[i]
		windowMS := w.EndMS - w.StartMS
		if r.DurationMS < windowMS-100 || r.DurationMS > windowMS+100 || r.Regions == nil {
			return nil, ErrConflict
		}
		var previous int64
		for _, region := range r.Regions {
			if len(region) != 2 || region[0] < previous || region[0] < 0 || region[1] <= region[0] || region[1] > r.DurationMS+30 {
				return nil, ErrConflict
			}
			previous = region[1]
			a := max(w.CoreStartMS, w.StartMS+min(region[0], windowMS))
			b := min(w.CoreEndMS, w.StartMS+min(region[1], windowMS))
			if b <= a {
				continue
			}
			if len(out) > 0 && a < out[len(out)-1][1] {
				return nil, ErrConflict
			}
			if len(out) > 0 && a == out[len(out)-1][1] {
				out[len(out)-1][1] = b
			} else {
				out = append(out, []int64{a, b})
			}
		}
		cursor = w.CoreEndMS
	}
	if cursor != durationMS {
		return nil, ErrConflict
	}
	return out, nil
}

// prepareLongSourceVAD is an explicit qualification-only path. The existing
// source and VAD adapters persist each result before ACK and replay completed
// windows. Independent WebRTC windows still require boundary qualification.
func prepareLongSourceVAD(ctx context.Context, source *brokerSourceAudio, vad *BrokerDubbingVAD, w DubbingWork, pin string) ([][]int64, error) {
	if source == nil || vad == nil || !source.AllowWindowQualification || w.Project.Duration <= 0 || w.Project.Duration > maxDubbingSourceMS {
		return nil, ErrConflict
	}
	windows, err := planLongVADWindows(w.Project.Duration)
	if err != nil {
		return nil, err
	}
	results := make([]VADResult, 0, len(windows))
	for _, window := range windows {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		m, e := buildSourceWindowManifest(w.Project, window.StartMS*48, (window.EndMS-window.StartMS)*48)
		if e != nil {
			return nil, e
		}
		_, absolute, e := prepareWindowSourceActivity(ctx, source, vad, w, pin, m)
		if e != nil {
			return nil, e
		}
		relative := make([][]int64, 0, len(absolute))
		for _, r := range absolute {
			if len(r) != 2 {
				return nil, ErrConflict
			}
			relative = append(relative, []int64{r[0] - window.StartMS, r[1] - window.StartMS})
		}
		results = append(results, VADResult{DurationMS: window.EndMS - window.StartMS, Regions: relative})
	}
	return mergeLongVADWindows(w.Project.Duration, windows, results)
}

// voiceWindowActivity must return the verified window fingerprint and a VAD
// checkpoint for precisely that window. The caller must bind the source to
// the sealed handoff receipt and persist each checkpoint before broker ACK.
// This interface does not authorize a broker operation or accept a path.
type voiceWindowActivity func(context.Context, inputFingerprint, int64, int64, int64) (inputFingerprint, VADResult, error)

func prepareLongVoiceVAD(ctx context.Context, voice inputFingerprint, durationMS int64, windowActivity voiceWindowActivity) (VADResult, error) {
	if voice.Size <= 0 || voice.Size > maxHandoffFLAC || !validSHA(voice.SHA256) || windowActivity == nil {
		return VADResult{}, ErrConflict
	}
	windows, err := planLongVADWindows(durationMS)
	if err != nil {
		return VADResult{}, err
	}
	results := make([]VADResult, 0, len(windows))
	for _, window := range windows {
		if err = ctx.Err(); err != nil {
			return VADResult{}, err
		}
		fp, result, e := windowActivity(ctx, voice, durationMS*48, window.StartMS*48, (window.EndMS-window.StartMS)*48)
		if e != nil {
			return VADResult{}, e
		}
		if fp.Size <= 0 || fp.Size > 16<<20 || !validSHA(fp.SHA256) {
			return VADResult{}, ErrConflict
		}
		raw, e := json.Marshal(result)
		if e != nil {
			return VADResult{}, e
		}
		verified, e := validateVAD(raw, fp.SHA256, window.EndMS-window.StartMS)
		if e != nil {
			return VADResult{}, e
		}
		results = append(results, verified)
	}
	regions, err := mergeLongVADWindows(durationMS, windows, results)
	if err != nil {
		return VADResult{}, err
	}
	return VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: voice.SHA256, DurationMS: durationMS, Regions: regions}, nil
}
