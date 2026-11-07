package studio

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A remote cancellation is only a hint until the persisted intent is
// reconciled against an authenticated final receipt.
type dubbingMemoryStop struct{ key, remote string }

func (*dubbingMemoryStop) Error() string { return "Attente de mémoire pour le doublage" }

const maxDubbingMemoryRetries = 3

func (s *Store) waitForDubbingMemory(ctx context.Context, w DubbingWork, stop *dubbingMemoryStop) error {
	if stop == nil || !safeID.MatchString(stop.remote) || (w.Phase != "synthesize" && w.Phase != "align") {
		return ErrConflict
	}
	key, err := dubbingOperationKey(w)
	if err != nil || key != stop.key {
		return ErrConflict
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var ok bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id JOIN dubbing_operations o ON o.job_id=d.id WHERE d.id=$1 AND d.lease=$2 AND d.state='running' AND d.lease_until>now() AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint AND o.key=$3 AND o.remote_id=$4 AND o.ordinal=$5 AND o.phase=$6 AND NOT o.retired AND NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id=d.id AND u.ordinal=$5 AND u.phase=$6))`, w.ID, w.Lease, key, stop.remote, w.Ordinal, w.Phase).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_memory_waits(job_id,ordinal,phase,old_key,remote_id,retry_token) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, w.ID, w.Ordinal, w.Phase, key, stop.remote, id())
	if err != nil {
		return err
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT ordinal=$2 AND phase=$3 AND old_key=$4 AND remote_id=$5 FROM dubbing_memory_waits WHERE job_id=$1`, w.ID, w.Ordinal, w.Phase, key, stop.remote).Scan(&same)
	if err != nil || !same {
		return ErrConflict
	}
	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',lease='',lease_until=NULL,message='En attente de mémoire ; reprise automatique.',next_attempt_at=now()+interval '1 minute',updated_at=now() WHERE id=$1 AND state='running' AND lease=$2 AND lease_until>now()`, w.ID, w.Lease)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

// Reconcile one intent at a time. ACK may be repeated after a crash; the new
// attempt is inserted only once while the project and queued job are locked.
func (s *Store) reconcileDubbingMemory(ctx context.Context, c *IsolatedClient) error {
	var job, key, remote, phase, token string
	var ordinal int
	err := s.DB.QueryRow(ctx, `SELECT m.job_id,m.old_key,m.remote_id,m.ordinal,m.phase,m.retry_token FROM dubbing_memory_waits m JOIN dubbing_jobs d ON d.id=m.job_id WHERE d.state='queued' AND d.next_attempt_at<=now() ORDER BY m.created_at LIMIT 1`).Scan(&job, &key, &remote, &ordinal, &phase, &token)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	postpone := func(e error) error {
		if !errors.Is(e, errIsolatedAdmissionWait) {
			return e
		}
		_, updateErr := s.DB.Exec(ctx, `UPDATE dubbing_jobs d SET next_attempt_at=now()+interval '1 minute',updated_at=now() WHERE d.id=$1 AND d.state='queued' AND EXISTS(SELECT 1 FROM dubbing_memory_waits m WHERE m.job_id=d.id AND m.retry_token=$2)`, job, token)
		return updateErr
	}
	receipt, err := c.status(ctx, remote)
	if err != nil {
		return postpone(err)
	}
	if receipt.ID != remote || len(receipt.Outputs) != 0 || receipt.Error != "memory_below_threshold" || !((receipt.State == "cancelled") || (receipt.State == "acknowledged" && receipt.FinalState == "cancelled")) {
		return errors.New("Reçu d'arrêt mémoire non confirmé")
	}
	if receipt.State != "acknowledged" {
		if err = c.action(ctx, remote, "ack"); err != nil {
			return postpone(err)
		}
		receipt, err = c.status(ctx, remote)
		if err != nil {
			return postpone(err)
		}
	}
	if receipt.ID != remote || receipt.State != "acknowledged" || receipt.FinalState != "cancelled" || receipt.Error != "memory_below_threshold" || len(receipt.Outputs) != 0 {
		return errors.New("Acquittement mémoire non confirmé")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var state string
	var valid bool
	var pin string
	var attempts int
	err = tx.QueryRow(ctx, `SELECT d.state,d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint,COALESCE((SELECT sp.key FROM source_pin_operations sp WHERE sp.job_id=d.id AND sp.owner_id=d.owner_id AND sp.project_id=d.project_id AND sp.generation=d.generation AND sp.source_version=d.source_version AND sp.media=p.document->>'media' AND sp.sha256=p.document->'media_identity'->>'sha256' AND sp.size=(p.document->'media_identity'->>'size')::bigint AND sp.state IN ('committed','retired') ORDER BY (sp.state='committed') DESC,sp.updated_at DESC LIMIT 1),''),(SELECT count(*) FROM dubbing_memory_retries r WHERE r.job_id=d.id AND r.ordinal=$2 AND r.phase=$3) FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 FOR UPDATE OF d,p`, job, ordinal, phase).Scan(&state, &valid, &pin, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if state != "queued" || !valid {
		return nil
	}
	if !pinIDPattern.MatchString(pin) {
		return errors.New("Source de reprise indisponible")
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_memory_waits WHERE job_id=$1 AND old_key=$2 AND remote_id=$3 AND retry_token=$4)`, job, key, remote, token).Scan(&same)
	if err != nil {
		return err
	}
	if !same {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE dubbing_operations SET retired=true,updated_at=now() WHERE key=$1 AND job_id=$2 AND remote_id=$3`, key, job, remote)
	if err != nil {
		return err
	}
	if attempts >= maxDubbingMemoryRetries {
		_, err = tx.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',message='Mémoire insuffisante après plusieurs tentatives.',updated_at=now() WHERE id=$1 AND state='queued'`, job)
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'memory_below_threshold')`, job, ordinal, phase, attempts+1, token, key, remote, pin)
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()+($2 * interval '1 minute'),message='En attente de mémoire ; reprise automatique.',updated_at=now() WHERE id=$1 AND state='queued'`, job, attempts+1)
		}
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM dubbing_memory_waits WHERE job_id=$1 AND retry_token=$2`, job, token)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) deferDubbingAdmission(ctx context.Context, w DubbingWork) error {
	tag, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs d SET state='queued',lease='',lease_until=NULL,next_attempt_at=now()+interval '1 minute',message='En attente de ressources ; reprise automatique.',updated_at=now() FROM projects p WHERE d.id=$1 AND d.lease=$2 AND d.state='running' AND d.lease_until>now() AND p.id=d.project_id AND p.owner_id=d.owner_id AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint`, w.ID, w.Lease)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
