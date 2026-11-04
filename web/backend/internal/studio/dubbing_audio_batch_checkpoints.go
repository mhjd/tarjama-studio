package studio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// saveAudioBatchCheckpoint records one verified, durable file only. The
// producer still owns ACK, cancellation, and cleanup; this is not wired into
// production and does not attest that an arbitrary hash matches a file.
func (s *Store) saveAudioBatchCheckpoint(ctx context.Context, w DubbingWork, pin, planSHA string, ordinal int, b audioBatch, remote string, output inputFingerprint) error {
	if s == nil || !pinIDPattern.MatchString(pin) || !validSHA(planSHA) || ordinal < 0 || ordinal >= 1000 || b.StartMS < 0 || b.EndMS <= b.StartMS || b.EndMS-b.StartMS > 60000 || !safeID.MatchString(remote) || !validSHA(output.SHA256) || output.Size <= 0 || output.Size > 16<<20 {
		return errors.New("Checkpoint de lot invalide")
	}
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		var pinOK bool
		e = tx.QueryRow(ctx, `SELECT state='committed' AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND source_version=$5 AND generation=$6 AND sha256=$7 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, pin, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, p.MediaIdentity.SHA256).Scan(&pinOK)
		if e != nil || !pinOK {
			return ErrConflict
		}
		if ordinal == 0 {
			if b.StartMS != 0 {
				return ErrConflict
			}
		} else {
			var previousEnd int64
			var previousPlan string
			e = tx.QueryRow(ctx, `SELECT end_ms,plan_sha256 FROM dubbing_audio_batch_checkpoints WHERE job_id=$1 AND ordinal=$2`, w.ID, ordinal-1).Scan(&previousEnd, &previousPlan)
			if e != nil || previousEnd != b.StartMS || previousPlan != planSHA {
				return ErrConflict
			}
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_audio_batch_checkpoints(job_id,ordinal,owner_id,project_id,source_version,generation,pin_id,plan_sha256,start_ms,end_ms,remote_id,output_sha256,output_size) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT DO NOTHING`, w.ID, ordinal, w.Owner, w.ProjectID, w.Version, w.Generation, pin, planSHA, b.StartMS, b.EndMS, remote, output.SHA256, output.Size)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT owner_id=$3 AND project_id=$4 AND source_version=$5 AND generation=$6 AND pin_id=$7 AND plan_sha256=$8 AND start_ms=$9 AND end_ms=$10 AND remote_id=$11 AND output_sha256=$12 AND output_size=$13 FROM dubbing_audio_batch_checkpoints WHERE job_id=$1 AND ordinal=$2`, w.ID, ordinal, w.Owner, w.ProjectID, w.Version, w.Generation, pin, planSHA, b.StartMS, b.EndMS, remote, output.SHA256, output.Size).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	return err
}
