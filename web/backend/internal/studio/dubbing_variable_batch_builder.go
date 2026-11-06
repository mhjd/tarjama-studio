package studio

import (
	"context"
	"encoding/json"
	"path/filepath"
)

// prepareVariableBatches reconstructs the final track from the already durable
// syntheses and the composer's durable checkpoints. Empty batches are explicit
// silence, not remote jobs. It remains qualification-only and is not selected
// by the public worker.
func (b *brokerComposeAudio) prepareVariableBatches(ctx context.Context, takes []directTakeCheckpoint, placements []directPlacement, outputMS int64) (variableAudioManifest, map[string]string, error) {
	var empty variableAudioManifest
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" || outputMS > maxDubbingOutputMS {
		return empty, nil, ErrConflict
	}
	if _, err := b.Store.preparePinnedDirectRequest(ctx, b.Work, b.PinID); err != nil {
		return empty, nil, err
	}
	batches, err := planAudioBatches(takes, placements, outputMS)
	if err != nil {
		return empty, nil, err
	}
	paths := make([]string, len(batches))
	fps := make([]inputFingerprint, len(batches))
	for i, batch := range batches {
		if err = ctx.Err(); err != nil {
			return empty, nil, err
		}
		if !b.Store.HeartbeatDubbing(ctx, b.Work) {
			return empty, nil, errDubbingLeaseLost
		}
		if len(batch.TakeIndices) == 0 {
			continue
		}
		m, e := batchComposeManifest(batch, takes, placements)
		if e != nil {
			return empty, nil, e
		}
		selected := make([]directTakeCheckpoint, 0, len(batch.TakeIndices))
		for _, idx := range batch.TakeIndices {
			selected = append(selected, takes[idx])
		}
		path, fp, e := b.Compose(ctx, m, selected)
		if e != nil {
			return empty, nil, e
		}
		key := filepath.Base(filepath.Dir(path))
		if !safeID.MatchString(key) || filepath.Clean(path) != filepath.Join(b.Root, key, "voice.flac") {
			return empty, nil, ErrConflict
		}
		var ok bool
		e = b.Store.DB.QueryRow(ctx, `SELECT acknowledged AND output_sha256=$4 AND output_size=$5 FROM dubbing_composed_audio_checkpoints WHERE operation_key=$1 AND job_id=$2 AND pin_id=$3`, key, b.Work.ID, b.PinID, fp.SHA256, fp.Size).Scan(&ok)
		if e != nil || !ok {
			return empty, nil, ErrConflict
		}
		paths[i], fps[i] = path, fp
	}
	raw, _, files, err := prepareVariableAudioInputs(batches, paths, fps, outputMS)
	if err != nil {
		return empty, nil, err
	}
	if err = json.Unmarshal(raw, &empty); err != nil {
		return variableAudioManifest{}, nil, err
	}
	if !b.Store.HeartbeatDubbing(ctx, b.Work) {
		return variableAudioManifest{}, nil, errDubbingLeaseLost
	}
	return empty, files, nil
}
