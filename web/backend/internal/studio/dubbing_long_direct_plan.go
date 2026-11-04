package studio

import (
	"context"
	"encoding/json"
)

// longDirectPlan is a bounded calculation, not a publication authorization.
// Checkpoints and source VAD must already have been verified under the lease.
type longDirectPlan struct {
	Pieces     []directPiece
	Placements []directPlacement
	Takes      []directVoiceTake
	Alignments [][]byte
	OutputMS   int64
}

func planLongDirect(p Project, groups []DubbingParagraph, checkpoints []directTakeCheckpoint, fps string, sourceRegions [][]int64) (longDirectPlan, error) {
	var out longDirectPlan
	if !currentMediaIdentity(p) || p.Duration <= 0 || p.Duration > 7200000 || len(groups) == 0 || len(groups) != len(checkpoints) || len(groups) > 1000 {
		return out, ErrConflict
	}
	for _, cp := range checkpoints {
		if cp.Audio.AudioMS <= 0 || cp.Align.AudioMS != cp.Audio.AudioMS || len(cp.Alignment) == 0 {
			return longDirectPlan{}, ErrConflict
		}
		out.Takes = append(out.Takes, directVoiceTake{DurationMS: cp.Audio.AudioMS, Regions: [][]int64{{0, cp.Audio.AudioMS}}})
		out.Alignments = append(out.Alignments, cp.Alignment)
	}
	var err error
	out.Pieces, out.Placements, _, out.OutputMS, err = directTimeline(groups, out.Takes, p.Duration, fps, sourceRegions)
	if err != nil {
		return longDirectPlan{}, err
	}
	// The currently qualified voice profile bounds the retimed audio itself,
	// not merely the original source, to two hours.
	if out.OutputMS > 7200000 {
		return longDirectPlan{}, ErrConflict
	}
	return out, nil
}

// finaliseLongDirect takes activity derived from the verified final audio, not
// a VAD guess from raw takes. Rendering/publication remains a separate fenced
// operation and the current direct profile still limits voice input to 256 MiB.
func finaliseLongDirect(ctx context.Context, p Project, groups []DubbingParagraph, plan longDirectPlan, voicePath string, voice inputFingerprint, activity VADResult) (directBuiltAudio, error) {
	var out directBuiltAudio
	if voicePath == "" || voice.Size <= 0 || voice.Size > maxHandoffFLAC || !validSHA(voice.SHA256) || activity.InputSHA256 != voice.SHA256 || activity.DurationMS < plan.OutputMS-100 || activity.DurationMS > plan.OutputMS+100 {
		return out, ErrConflict
	}
	raw, err := json.Marshal(activity)
	if err != nil {
		return out, err
	}
	if _, err = validateVAD(raw, voice.SHA256, plan.OutputMS); err != nil {
		return out, ErrConflict
	}
	windows, err := directVoiceDuckingWindows(plan.Placements, plan.Takes, activity.Regions, plan.OutputMS)
	if err != nil {
		return out, err
	}
	ass, err := directAlignedASS(ctx, p, groups, plan.Takes, plan.Placements, plan.Alignments)
	if err != nil {
		return out, err
	}
	return directBuiltAudio{Pieces: plan.Pieces, Placements: plan.Placements, Windows: windows, OutputMS: plan.OutputMS, VoicePath: voicePath, Voice: voice, ASS: ass}, nil
}
