package studio

import (
	"context"
	"errors"
)

type dubbingHandoffReceipt struct {
	JobID  string `json:"job_id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (c *IsolatedClient) directHandoff(ctx context.Context, remote string, create bool) (dubbingHandoffReceipt, error) {
	var receipt dubbingHandoffReceipt
	path, err := operationPath(remote)
	if err != nil {
		return receipt, err
	}
	if create {
		if err = c.json(ctx, "POST", path+"/handoff", nil, nil); err != nil {
			return receipt, err
		}
	}
	if err = c.json(ctx, "GET", path+"/handoff", nil, &receipt); err != nil {
		return receipt, err
	}
	if receipt.JobID != remote || receipt.Name != remote+".mp4" || receipt.Size <= 0 || receipt.Size > 8<<30 || !validSHA(receipt.SHA256) {
		return dubbingHandoffReceipt{}, errors.New("Reçu de remise invalide")
	}
	return receipt, nil
}

// Handoff cancellation and deletion require the broker's terminal HTTP 200.
// In particular, a 202 must not be treated as a durable tombstone or removal.
func (c *IsolatedClient) confirmedHandoffAction(ctx context.Context, remote, method, suffix string) error {
	if (method != "POST" || suffix != "/handoff/cancel") && (method != "DELETE" || suffix != "/handoff") {
		return ErrConflict
	}
	path, err := operationPath(remote)
	if err != nil {
		return err
	}
	resp, err := c.do(ctx, method, path+suffix, nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("Opération de remise non confirmée")
	}
	return nil
}

// requestDirectHandoffAbort records the irrevocable decision before sending
// the broker tombstone. Replaying is safe after a lost response. A committed
// publication must never be cancelled by this operation.
func (s *Store) requestDirectHandoffAbort(ctx context.Context, c *IsolatedClient, publicationID string) error {
	if c == nil || !pinIDPattern.MatchString(publicationID) {
		return ErrConflict
	}
	var remote string
	err := s.DB.QueryRow(ctx, `UPDATE dubbing_publications SET state='abort_requested',updated_at=clock_timestamp() WHERE id=$1 AND state IN ('prepared','abort_requested') RETURNING remote_job_id`, publicationID).Scan(&remote)
	if err != nil {
		var state string
		if e := s.DB.QueryRow(ctx, `SELECT state FROM dubbing_publications WHERE id=$1`, publicationID).Scan(&state); e == nil && state == "aborted" {
			return nil
		}
		return ErrConflict
	}
	if err = c.confirmedHandoffAction(ctx, remote, "POST", "/handoff/cancel"); err != nil {
		return err
	}
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_publications SET state='aborted',updated_at=clock_timestamp() WHERE id=$1 AND state='abort_requested'`, publicationID)
	return err
}

// Expiry only records deletion intent; the broker is contacted separately, so
// neither a crash nor a read-only mount causes a partially published result.
func (s *Store) scheduleExpiredDirectPublications(ctx context.Context) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT p.id,p.dubbing_job_id FROM dubbing_publications p WHERE p.state='committed' AND (p.published_at <= clock_timestamp()-interval '7 days' OR NOT EXISTS(SELECT 1 FROM dubbing_jobs d WHERE d.id=p.dubbing_job_id)) ORDER BY p.published_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct{ id, job string }
	var items []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.id, &x.job); err != nil {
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
		if _, err = tx.Exec(ctx, `SELECT id FROM dubbing_jobs WHERE id=$1 FOR UPDATE`, x.job); err != nil {
			return err
		}
		tag, e := tx.Exec(ctx, `UPDATE dubbing_publications p SET state='delete_requested',updated_at=clock_timestamp() WHERE id=$1 AND state='committed' AND (published_at<=clock_timestamp()-interval '7 days' OR NOT EXISTS(SELECT 1 FROM dubbing_jobs d WHERE d.id=p.dubbing_job_id))`, x.id)
		if e != nil {
			return e
		}
		if tag.RowsAffected() == 1 {
			if _, err = tx.Exec(ctx, `UPDATE dubbing_jobs SET state='expired',message='Vidéo supprimée après une semaine',updated_at=clock_timestamp() WHERE id=$1 AND state='succeeded'`, x.job); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) reconcileDirectHandoffDeletes(ctx context.Context, c *IsolatedClient) error {
	if c == nil {
		return ErrConflict
	}
	rows, err := s.DB.Query(ctx, `SELECT id,remote_job_id FROM dubbing_publications WHERE state='delete_requested' AND acknowledged ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct{ id, remote string }
	var items []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.id, &x.remote); err != nil {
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
		if e := c.confirmedHandoffAction(ctx, x.remote, "DELETE", "/handoff"); e != nil {
			return e
		}
		if _, e := s.DB.Exec(ctx, `UPDATE dubbing_publications SET state='deleted',updated_at=clock_timestamp() WHERE id=$1 AND state='delete_requested'`, x.id); e != nil {
			return e
		}
	}
	return nil
}

func (s *Store) reconcileDirectHandoffAborts(ctx context.Context, c *IsolatedClient) error {
	rows, err := s.DB.Query(ctx, `SELECT id FROM dubbing_publications WHERE state='abort_requested' ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			break
		}
		ids = append(ids, id)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = s.requestDirectHandoffAbort(ctx, c, id); err != nil {
			return err
		}
	}
	return nil
}
