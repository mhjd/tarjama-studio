package studio

import (
	"errors"
	"fmt"
)

// Contract candidate for the administrator's qualification-only profiles.
// It deliberately caps each composition at three takes and 64 MiB total;
// it does not claim that long videos or chained compositions are supported.
type audioComposeTake struct {
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	DurationMS  int64  `json:"duration_ms"`
	StartSample int64  `json:"start_sample"`
}
type audioComposeManifest struct {
	Version       int                `json:"version"`
	SampleRate    int                `json:"sample_rate"`
	OutputSamples int64              `json:"output_samples"`
	Takes         []audioComposeTake `json:"takes"`
}

func buildAudioComposeManifest(checkpoints []directTakeCheckpoint, placements []directPlacement, outputMS int64) (audioComposeManifest, error) {
	var m audioComposeManifest
	if len(checkpoints) == 0 || len(checkpoints) > 3 || len(checkpoints) != len(placements) || outputMS <= 0 || outputMS > 60000 {
		return m, errors.New("Plan de composition invalide")
	}
	m = audioComposeManifest{Version: 1, SampleRate: 48000, OutputSamples: outputMS * 48, Takes: make([]audioComposeTake, 0, len(checkpoints))}
	var lastEnd, total int64
	for i, cp := range checkpoints {
		if cp.AudioPath == "" || cp.Audio.AudioMS <= 0 || cp.Audio.AudioMS > 90000 || !validSHA(cp.Audio.ArtifactSHA256) {
			return audioComposeManifest{}, ErrConflict
		}
		fp, err := fingerprint(cp.AudioPath, 16<<20)
		if err != nil || fp.SHA256 != cp.Audio.ArtifactSHA256 {
			return audioComposeManifest{}, ErrConflict
		}
		start := placements[i].VoiceStart * 48
		expectedEnd := start + cp.Audio.AudioMS*48
		if start < lastEnd || expectedEnd > m.OutputSamples || expectedEnd > placements[i].End*48 {
			return audioComposeManifest{}, ErrConflict
		}
		lastEnd = expectedEnd
		total += fp.Size
		if total > 64<<20 {
			return audioComposeManifest{}, errors.New("Prises trop volumineuses pour le profil de test")
		}
		m.Takes = append(m.Takes, audioComposeTake{Name: fmt.Sprintf("take-%04d.wav", i), Size: fp.Size, SHA256: fp.SHA256, DurationMS: cp.Audio.AudioMS, StartSample: start})
	}
	return m, nil
}

type sourceAudioManifest struct {
	Version    int              `json:"version"`
	Source     inputFingerprint `json:"source"`
	SourceMS   int64            `json:"source_ms"`
	SampleRate int              `json:"sample_rate"`
}

type sourceWindowManifest struct {
	Version       int              `json:"version"`
	Source        inputFingerprint `json:"source"`
	SourceMS      int64            `json:"source_ms"`
	SampleRate    int              `json:"sample_rate"`
	StartSample   int64            `json:"start_sample"`
	WindowSamples int64            `json:"window_samples"`
}

func buildSourceWindowManifest(p Project, startSample, windowSamples int64) (sourceWindowManifest, error) {
	if !currentMediaIdentity(p) || p.Duration <= 0 || p.Duration > 7200000 || startSample < 0 || startSample%48 != 0 || windowSamples <= 0 || windowSamples%48 != 0 || windowSamples > 2880000 || startSample+windowSamples > p.Duration*48 {
		return sourceWindowManifest{}, ErrConflict
	}
	return sourceWindowManifest{Version: 1, Source: inputFingerprint{Size: p.MediaIdentity.Size, SHA256: p.MediaIdentity.SHA256}, SourceMS: p.Duration, SampleRate: 48000, StartSample: startSample, WindowSamples: windowSamples}, nil
}

func planSourceWindows(p Project) ([]sourceWindowManifest, error) {
	if !currentMediaIdentity(p) || p.Duration <= 0 || p.Duration > 7200000 {
		return nil, ErrConflict
	}
	var windows []sourceWindowManifest
	for start := int64(0); start < p.Duration*48; {
		n := min(int64(2880000), p.Duration*48-start)
		m, e := buildSourceWindowManifest(p, start, n)
		if e != nil {
			return nil, e
		}
		windows = append(windows, m)
		start += n
	}
	return windows, nil
}

func buildSourceAudioManifest(p Project) (sourceAudioManifest, error) {
	if !currentMediaIdentity(p) || p.Duration <= 0 || p.Duration > 60000 {
		return sourceAudioManifest{}, ErrConflict
	}
	return sourceAudioManifest{Version: 1, Source: inputFingerprint{Size: p.MediaIdentity.Size, SHA256: p.MediaIdentity.SHA256}, SourceMS: p.Duration, SampleRate: 48000}, nil
}
