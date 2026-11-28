package studio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// RetryDubbing creates a fresh broker namespace for a failed attempt while
// preserving both the original export and the previous attempt's receipts.
func (s *Store) RetryDubbing(ctx context.Context, owner, pid, failedID string) (string, error) {
	var jobID string
	_, err := s.Mutate(ctx, owner, pid, func(p *Project, tx pgx.Tx) error {
		var state, original, originalState, recipe, voice, quality string
		var version, generation int64
		err := tx.QueryRow(ctx, `
SELECT d.state,d.original_job,j.state,d.recipe,d.voice_id,d.quality,d.source_version,d.generation
FROM dubbing_jobs d JOIN jobs j ON j.id=d.original_job AND j.project_id=d.project_id AND j.owner_id=d.owner_id
WHERE d.id=$1 AND d.owner_id=$2 AND d.project_id=$3 FOR UPDATE OF d`, failedID, owner, pid).Scan(
			&state, &original, &originalState, &recipe, &voice, &quality, &version, &generation)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMissing
		}
		if err != nil {
			return err
		}
		if state != "failed" || originalState != "succeeded" || p.Version != version || p.Generation != generation {
			return ErrConflict
		}
		if _, err := dubbingPhases(recipe); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE retry_of=$1 AND owner_id=$2 AND project_id=$3`, failedID, owner, pid).Scan(&jobID)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `
INSERT INTO dubbing_jobs(id,project_id,owner_id,original_job,source_version,generation,voice_id,quality,recipe,input,retry_of)
SELECT $2,project_id,owner_id,original_job,source_version,generation,voice_id,quality,recipe,input,id
FROM dubbing_jobs WHERE id=$1 AND owner_id=$3 AND project_id=$4
ON CONFLICT DO NOTHING RETURNING id`, failedID, id(), owner, pid).Scan(&jobID)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// Another click may already have queued this attempt. Return that job,
		// preserving its lease, rather than applying the retry twice.
		err = tx.QueryRow(ctx, `
SELECT id FROM dubbing_jobs
WHERE project_id=$1 AND owner_id=$2 AND original_job=$3 AND recipe=$4
  AND voice_id=$5 AND quality=$6 AND source_version=$7 AND generation=$8
  AND state IN ('queued','running','succeeded')`, pid, owner, original, recipe, voice, quality, version, generation).Scan(&jobID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrConflict
		}
		return err
	})
	return jobID, err
}
