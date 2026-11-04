package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
)

type directSourceInfo struct {
	Version      int    `json:"version"`
	SourceSHA256 string `json:"source_sha256"`
	DurationMS   int64  `json:"duration_ms"`
	FPS          string `json:"fps"`
}

type directWindowInfo struct {
	Version      int    `json:"version"`
	SourceSHA256 string `json:"source_sha256"`
	StartSample  int64  `json:"start_sample"`
	Samples      int64  `json:"samples"`
	DurationMS   int64  `json:"duration_ms"`
	FPS          string `json:"fps"`
}

func validateDirectWindowInfo(raw []byte, p Project, window sourceWindowManifest) (directWindowInfo, error) {
	var info directWindowInfo
	bad := func(reason string) error { return errors.New("Métadonnées fenêtre invalides : " + reason) }
	if len(raw) == 0 || len(raw) > 2048 || !currentMediaIdentity(p) {
		return info, bad("taille ou identité source")
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if uniqueJSON(check, 0) != nil {
		return info, bad("JSON non unique")
	}
	if _, e := check.Token(); e != io.EOF {
		return info, bad("contenu après JSON")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&info) != nil {
		return directWindowInfo{}, bad("schéma")
	}
	if info.Version != 1 {
		return directWindowInfo{}, bad("version")
	}
	if info.SourceSHA256 != p.MediaIdentity.SHA256 {
		return directWindowInfo{}, bad("empreinte source")
	}
	if info.StartSample != window.StartSample {
		return directWindowInfo{}, bad("début")
	}
	if info.Samples != window.WindowSamples {
		return directWindowInfo{}, bad("nombre d'échantillons")
	}
	if info.DurationMS != window.WindowSamples/48 {
		return directWindowInfo{}, bad("durée")
	}
	if _, ok := parseDirectFPS(info.FPS); !ok {
		return directWindowInfo{}, bad("cadence hors limites")
	}
	return info, nil
}

func validateDirectSourceInfo(raw []byte, p Project) (directSourceInfo, error) {
	var info directSourceInfo
	bad := errors.New("Métadonnées source invalides")
	if len(raw) == 0 || len(raw) > 2048 || !currentMediaIdentity(p) {
		return info, bad
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if uniqueJSON(check, 0) != nil {
		return info, bad
	}
	if _, e := check.Token(); e != io.EOF {
		return info, bad
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&info) != nil || info.Version != 1 || info.SourceSHA256 != p.MediaIdentity.SHA256 || info.DurationMS < p.Duration-100 || info.DurationMS > p.Duration+100 {
		return directSourceInfo{}, bad
	}
	if _, ok := parseDirectFPS(info.FPS); !ok {
		return directSourceInfo{}, bad
	}
	return info, nil
}

// directAudioServices are provided by qualified broker adapters, never user
// commands. Compose must verify decoded duration and hash, and hold its remote
// result until the caller has persisted a durable checkpoint.
type directAudioServices interface {
	SourceVAD(context.Context, string, int64) (VADResult, error)
	Compose(context.Context, audioComposeManifest, []directTakeCheckpoint) (string, inputFingerprint, error)
	VoiceVAD(context.Context, string, int64) (VADResult, error)
}

// Compose is injected only by an explicitly constructed qualification worker.
// The VAD adapter records its durable checkpoint before acknowledging it.
type brokerDirectAudioServices struct {
	VAD         *BrokerDubbingVAD
	Work        DubbingWork
	PinID       string
	ComposeTake func(context.Context, audioComposeManifest, []directTakeCheckpoint) (string, inputFingerprint, error)
}

func (s brokerDirectAudioServices) vad(ctx context.Context, role, path string, duration int64) (VADResult, error) {
	if s.VAD == nil {
		return VADResult{}, ErrConflict
	}
	p, err := s.VAD.Prepare(ctx, s.Work, s.PinID, role, path, duration)
	if err != nil {
		return VADResult{}, err
	}
	if err = p.Acknowledge(ctx); err != nil {
		return VADResult{}, err
	}
	return p.Result, nil
}
func (s brokerDirectAudioServices) SourceVAD(ctx context.Context, path string, duration int64) (VADResult, error) {
	return s.vad(ctx, "source", path, duration)
}
func (s brokerDirectAudioServices) VoiceVAD(ctx context.Context, path string, duration int64) (VADResult, error) {
	return s.vad(ctx, "voice", path, duration)
}
func (s brokerDirectAudioServices) Compose(ctx context.Context, m audioComposeManifest, t []directTakeCheckpoint) (string, inputFingerprint, error) {
	if s.ComposeTake == nil {
		return "", inputFingerprint{}, ErrConflict
	}
	return s.ComposeTake(ctx, m, t)
}

type directBuiltAudio struct {
	Pieces     []directPiece
	Placements []directPlacement
	Windows    [][]int64
	OutputMS   int64
	VoicePath  string
	Voice      inputFingerprint
	ASS        string
}

// buildDirectAudioPlan is intentionally inactive until the extraction and
// composition implementations have been installed and qualified separately.
func buildDirectAudioPlan(ctx context.Context, p Project, groups []DubbingParagraph, checkpoints []directTakeCheckpoint, sourceInfo []byte, sourcePath string, sourceFP inputFingerprint, services directAudioServices) (directBuiltAudio, error) {
	var out directBuiltAudio
	if services == nil || len(groups) == 0 || len(groups) > 3 || len(checkpoints) != len(groups) {
		return out, ErrConflict
	}
	info, err := validateDirectSourceInfo(sourceInfo, p)
	if err != nil {
		return out, err
	}
	st, err := os.Lstat(sourcePath)
	if err != nil || !st.Mode().IsRegular() {
		return out, ErrConflict
	}
	actual, err := fingerprint(sourcePath, 16<<20)
	if err != nil || actual != sourceFP || !validSHA(actual.SHA256) {
		return out, ErrConflict
	}
	source, err := services.SourceVAD(ctx, sourcePath, p.Duration)
	if err != nil {
		return out, err
	}
	sourceJSON, e := json.Marshal(source)
	if e != nil {
		return out, e
	}
	if _, e = validateVAD(sourceJSON, actual.SHA256, p.Duration); e != nil {
		return out, ErrConflict
	}
	// WebRTC windows may extend by one 30 ms frame beyond the media end.
	// Clip this documented rounding before constructing the video timeline.
	var sourceRegions [][]int64
	for _, r := range source.Regions {
		a, b := min(r[0], p.Duration), min(r[1], p.Duration)
		if b > a {
			sourceRegions = append(sourceRegions, []int64{a, b})
		}
	}
	takes := make([]directVoiceTake, len(checkpoints))
	aligns := make([][]byte, len(checkpoints))
	for i, c := range checkpoints {
		if c.Audio.AudioMS <= 0 || c.Align.AudioMS != c.Audio.AudioMS {
			return out, ErrConflict
		}
		takes[i] = directVoiceTake{DurationMS: c.Audio.AudioMS, Regions: [][]int64{{0, c.Audio.AudioMS}}}
		aligns[i] = c.Alignment
	}
	pieces, placements, _, duration, err := directTimeline(groups, takes, p.Duration, info.FPS, sourceRegions)
	if err != nil {
		return out, err
	}
	manifest, err := buildAudioComposeManifest(checkpoints, placements, duration)
	if err != nil {
		return out, err
	}
	voicePath, voice, err := services.Compose(ctx, manifest, checkpoints)
	if err != nil {
		return out, err
	}
	st, err = os.Lstat(voicePath)
	if err != nil || !st.Mode().IsRegular() {
		return out, ErrConflict
	}
	actual, err = fingerprint(voicePath, 16<<20)
	if err != nil || actual != voice || !validSHA(voice.SHA256) {
		return out, ErrConflict
	}
	activity, err := services.VoiceVAD(ctx, voicePath, duration)
	if err != nil {
		return out, err
	}
	activityJSON, e := json.Marshal(activity)
	if e != nil {
		return out, e
	}
	if _, e = validateVAD(activityJSON, voice.SHA256, duration); e != nil {
		return out, ErrConflict
	}
	windows, err := directVoiceDuckingWindows(placements, takes, activity.Regions, duration)
	if err != nil {
		return out, err
	}
	ass, err := directAlignedASS(ctx, p, groups, takes, placements, aligns)
	if err != nil {
		return out, err
	}
	return directBuiltAudio{Pieces: pieces, Placements: placements, Windows: windows, OutputMS: duration, VoicePath: voicePath, Voice: voice, ASS: ass}, nil
}

// directVoiceDuckingWindows uses verified activity in the final voice clock.
// It is shared by short and prospective long builders; it does not obtain VAD.
func directVoiceDuckingWindows(placements []directPlacement, takes []directVoiceTake, regions [][]int64, duration int64) ([][]int64, error) {
	if len(placements) == 0 || len(placements) != len(takes) || duration <= 0 {
		return nil, ErrConflict
	}
	var previous int64
	for _, r := range regions {
		if len(r) != 2 || r[0] < previous || r[0] < 0 || r[1] <= r[0] || r[1] > duration+30 {
			return nil, ErrConflict
		}
		previous = r[1]
	}
	var windows [][]int64
	for i, place := range placements {
		if takes[i].DurationMS <= 0 || place.VoiceStart < 0 || place.VoiceStart+takes[i].DurationMS > duration {
			return nil, ErrConflict
		}
		var first, last int64
		found := false
		end := place.VoiceStart + takes[i].DurationMS
		for _, r := range regions {
			if len(r) != 2 || r[0] < 0 || r[1] <= r[0] || r[1] > duration+30 {
				return nil, ErrConflict
			}
			if r[0] < end && r[1] > place.VoiceStart {
				a, b := max(r[0], place.VoiceStart), min(r[1], end)
				if !found {
					first = a
					found = true
				}
				last = b
			}
		}
		if !found {
			return nil, errors.New("Parole française non détectée")
		}
		last = min(last+300, duration)
		if len(windows) > 0 && first-windows[len(windows)-1][1] <= 3000 {
			windows[len(windows)-1][1] = last
		} else {
			windows = append(windows, []int64{first, last})
		}
	}
	return windows, nil
}
