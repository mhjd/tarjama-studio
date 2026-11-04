package studio

import (
	"context"
	"errors"
)

// ReconcileDirectPublicationAcks handles only already committed results,
// including those whose projects were later edited or deleted. ACK preserves
// the handoff; deletion is a distinct, durable operation.
func (s *Store) ReconcileDirectPublicationAcks(ctx context.Context, client *IsolatedClient, root string) error {
	if client == nil || root == "" {
		return errors.New("Récupération du doublage indisponible")
	}
	rows, err := s.DB.Query(ctx, `SELECT remote_job_id,output_size,output_sha256 FROM dubbing_publications WHERE state IN ('committed','delete_requested') AND NOT acknowledged ORDER BY published_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct {
		remote string
		fp     inputFingerprint
	}
	var items []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.remote, &x.fp.Size, &x.fp.SHA256); err != nil {
			break
		}
		items = append(items, x)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range items {
		receipt, e := client.directHandoff(ctx, x.remote, false)
		if e != nil {
			return e
		}
		if receipt.Size != x.fp.Size || receipt.SHA256 != x.fp.SHA256 {
			return ErrConflict
		}
		if err = verifyQuarantinedRender(root, x.remote, x.fp); err != nil {
			return err
		}
		op, e := client.status(ctx, x.remote)
		if e != nil {
			return e
		}
		switch op.State {
		case "succeeded":
			if e = client.action(ctx, x.remote, "ack"); e != nil {
				return e
			}
		case "acknowledged":
		default:
			return errors.New("État distant incompatible avec la publication")
		}
		if e = s.MarkDirectPublicationAcknowledged(ctx, x.remote); e != nil {
			return e
		}
	}
	return nil
}

func (s *Store) MarkDirectPublicationAcknowledged(ctx context.Context, remote string) error {
	if _, err := operationPath(remote); err != nil {
		return err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE dubbing_publications SET acknowledged=true,updated_at=clock_timestamp() WHERE remote_job_id=$1 AND state IN ('committed','delete_requested')`, remote)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	_, err = tx.Exec(ctx, `UPDATE dubbing_units SET checkpoint=jsonb_set(checkpoint,'{acknowledged}','true'::jsonb) WHERE phase='assemble' AND checkpoint->>'remote_id'=$1`, remote)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
