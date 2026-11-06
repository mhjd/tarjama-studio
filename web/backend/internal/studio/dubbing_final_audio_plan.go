package studio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type finalAudioPart struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Samples int64  `json:"samples"`
}
type finalAudioPlan struct {
	Version       int              `json:"version"`
	SampleRate    int              `json:"sample_rate"`
	OutputSamples int64            `json:"output_samples"`
	Parts         []finalAudioPart `json:"parts"`
}

// loadFinalAudioPlan uses only durable, contiguous checkpoints belonging to
// the current pinned job. Paths are internal cache paths, never client input.
// It prepares metadata only: it neither decodes nor starts an encoder.
func (s *Store) loadFinalAudioPlan(ctx context.Context, w DubbingWork, pinID, planSHA, cache string, outputMS int64) (finalAudioPlan, []string, error) {
	var plan finalAudioPlan
	if cache == "" || !validSHA(planSHA) || outputMS <= 0 || outputMS > maxDubbingOutputMS {
		return plan, nil, ErrConflict
	}
	if _, err := s.preparePinnedDirectRequest(ctx, w, pinID); err != nil {
		return plan, nil, err
	}
	rows, err := s.DB.Query(ctx, `SELECT b.ordinal,b.start_ms,b.end_ms,b.output_size,b.output_sha256,c.operation_key FROM dubbing_audio_batch_checkpoints b JOIN dubbing_composed_audio_checkpoints c ON c.job_id=b.job_id AND c.remote_id=b.remote_id AND c.pin_id=b.pin_id AND c.output_sha256=b.output_sha256 AND c.output_size=b.output_size WHERE b.job_id=$1 AND b.owner_id=$2 AND b.project_id=$3 AND b.source_version=$4 AND b.generation=$5 AND b.pin_id=$6 AND b.plan_sha256=$7 AND c.acknowledged ORDER BY b.ordinal`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pinID, planSHA)
	if err != nil {
		return plan, nil, err
	}
	type row struct {
		ordinal    int
		start, end int64
		fp         inputFingerprint
		key        string
	}
	var all []row
	for rows.Next() {
		var r row
		if err = rows.Scan(&r.ordinal, &r.start, &r.end, &r.fp.Size, &r.fp.SHA256, &r.key); err != nil {
			break
		}
		all = append(all, r)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return plan, nil, err
	}
	if len(all) == 0 || len(all) > 1000 {
		return plan, nil, errors.New("Lots audio incomplets")
	}
	plan = finalAudioPlan{Version: 1, SampleRate: 48000, Parts: make([]finalAudioPart, 0, len(all))}
	var paths []string
	var cursor int64
	for i, r := range all {
		if r.ordinal != i || r.start != cursor || r.end <= r.start || r.end-r.start > 60000 || !safeID.MatchString(r.key) || !validSHA(r.fp.SHA256) {
			return finalAudioPlan{}, nil, ErrConflict
		}
		path := filepath.Join(cache, r.key, "voice.flac")
		st, e := os.Lstat(path)
		if e != nil || !st.Mode().IsRegular() {
			return finalAudioPlan{}, nil, errors.New("Lot audio indisponible")
		}
		fp, e := fingerprint(path, 16<<20)
		if e != nil || fp != r.fp {
			return finalAudioPlan{}, nil, errors.New("Lot audio modifié")
		}
		samples := (r.end - r.start) * 48
		plan.OutputSamples += samples
		plan.Parts = append(plan.Parts, finalAudioPart{Name: fmt.Sprintf("part-%04d.flac", i), Size: fp.Size, SHA256: fp.SHA256, Samples: samples})
		paths = append(paths, path)
		cursor = r.end
	}
	if cursor != outputMS || !s.HeartbeatDubbing(ctx, w) {
		return finalAudioPlan{}, nil, ErrConflict
	}
	return plan, paths, nil
}
