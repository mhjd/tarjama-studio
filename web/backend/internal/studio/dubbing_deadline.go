package studio

import (
	"context"
	"time"
)

const dubbingDurationLimit = 24 * time.Hour

// Save only an authenticated engine start on the current lease. Subsequent
// remote operations and lease renewals cannot reset the video's clock.
func (s *Store) recordDubbingStarted(ctx context.Context, w DubbingWork, key, remote string, started int64) error {
	if started <= 0 {
		return ErrConflict
	}
	tag, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs d
SET started_at=GREATEST(d.created_at,LEAST(clock_timestamp(),to_timestamp($5))),
    lease_until=LEAST(d.lease_until,GREATEST(d.created_at,LEAST(clock_timestamp(),to_timestamp($5)))+interval '24 hours')
FROM dubbing_operations o
WHERE d.id=$1 AND d.lease=$2 AND d.state='running' AND d.lease_until>clock_timestamp()
  AND d.started_at IS NULL AND o.job_id=d.id AND o.key=$3 AND o.remote_id=$4
  AND NOT o.retired AND NOT o.cancel_requested`, w.ID, w.Lease, key, remote, started)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	var unchanged bool
	err = s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_jobs
WHERE id=$1 AND lease=$2 AND state='running' AND lease_until>clock_timestamp() AND started_at IS NOT NULL)`, w.ID, w.Lease).Scan(&unchanged)
	if err != nil {
		return err
	}
	if !unchanged {
		return errDubbingLeaseLost
	}
	return nil
}

// Leave committed checkpoints and their local artifacts under regular
// retention. Existing reconciliation stops any unfinished remote operation.
func (s *Store) expireDubbing(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `WITH expired AS (
    UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL,
        message='Délai de 24 heures dépassé. Les passages terminés sont conservés.',updated_at=now()
    WHERE state IN ('queued','running') AND started_at<=now()-interval '24 hours'
    RETURNING id
)
UPDATE dubbing_operations o SET cancel_requested=true,next_reconcile_at=now()
WHERE NOT o.retired AND o.job_id IN (SELECT id FROM expired)
  AND NOT EXISTS (SELECT 1 FROM dubbing_units u WHERE u.job_id=o.job_id AND u.ordinal=o.ordinal AND u.phase=o.phase)`)
	return err
}
