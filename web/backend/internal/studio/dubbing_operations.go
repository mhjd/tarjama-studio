package studio

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

// Persist intent before create, so cleanup can find a job even after a crash
// between the broker accepting a request and returning its identifier.
func (s *Store) recordDubbingOperation(ctx context.Context, w DubbingWork, key, profile string) error {
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation {
			return ErrConflict
		}
		var valid bool
		if err := tx.QueryRow(ctx, "SELECT state='running' AND lease=$2 AND lease_until>now() FROM dubbing_jobs WHERE id=$1 FOR UPDATE", w.ID, w.Lease).Scan(&valid); err != nil || !valid {
			return ErrConflict
		}
		if _, err := tx.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, w.Phase, profile, w.Voice); err != nil {
			return err
		}
		var same bool
		if err := tx.QueryRow(ctx, `SELECT NOT retired AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND ordinal=$5 AND phase=$6 AND profile=$7 AND voice_id=$8 FROM dubbing_operations WHERE key=$1`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, w.Phase, profile, w.Voice).Scan(&same); err != nil || !same {
			return ErrConflict
		}
		return nil
	})
	return err
}
func (s *Store) recordDubbingRemote(ctx context.Context, w DubbingWork, key, remote string) error {
	if _, err := operationPath(remote); err != nil {
		return err
	}
	// A response can arrive after cancellation. Persist its identity so the
	// tombstone reconciler can cancel it; this never starts or resumes a job.
	tag, err := s.DB.Exec(ctx, `UPDATE dubbing_operations SET remote_id=$7,next_reconcile_at=now(),updated_at=now() WHERE key=$1 AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND ordinal=$5 AND phase=$6 AND remote_id IN ('',$7) AND NOT retired`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, w.Phase, remote)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Store) allowDubbingCreate(ctx context.Context, w DubbingWork, key string) error {
	var allowed bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_operations o JOIN dubbing_jobs d ON d.id=o.job_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE o.key=$1 AND o.job_id=$2 AND NOT o.retired AND NOT o.cancel_requested AND d.state='running' AND d.lease=$3 AND d.lease_until>now() AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint)`, key, w.ID, w.Lease).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrConflict
	}
	return nil
}

// ReconcileDubbingOperations is deliberately separate from the production
// worker. Call only with the isolated TTS broker assigned to these operations.
func (s *Store) ReconcileDubbingOperations(ctx context.Context, client *IsolatedClient) error {
	return s.reconcileDubbingOperations(ctx, client, false)
}

// The key fence is opt-in until the candidate broker is qualified. A closed
// fence alone is not proof that an existing remote job has reached terminal.
func (s *Store) reconcileDubbingOperations(ctx context.Context, client *IsolatedClient, keyFence bool) error {
	if client == nil {
		return errors.New("Courtier de doublage indisponible")
	}
	rows, err := s.DB.Query(ctx, `SELECT o.key,o.remote_id,o.profile,o.voice_id,(d.id IS NULL OR d.state IN ('cancelled','failed','expired') OR p.id IS NULL OR d.source_version<>(p.document->>'version')::bigint OR d.generation<>(p.document->>'generation')::bigint),EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id=o.job_id AND u.ordinal=o.ordinal AND u.phase=o.phase) FROM dubbing_operations o LEFT JOIN dubbing_jobs d ON d.id=o.job_id LEFT JOIN projects p ON p.id=o.project_id AND p.owner_id=o.owner_id WHERE NOT o.retired AND o.next_reconcile_at<=now() AND NOT EXISTS(SELECT 1 FROM dubbing_second_private_retries protected WHERE protected.old_key=o.key) AND NOT EXISTS(SELECT 1 FROM dubbing_context_failures cf WHERE cf.operation_key=o.key AND cf.remote_id=o.remote_id) ORDER BY o.updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	type pending struct {
		key, remote, profile, voice string
		obsolete, committed         bool
	}
	items := []pending{}
	for rows.Next() {
		var p pending
		if err = rows.Scan(&p.key, &p.remote, &p.profile, &p.voice, &p.obsolete, &p.committed); err != nil {
			break
		}
		items = append(items, p)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, item := range items {
		if err = ctx.Err(); err != nil {
			return err
		}
		// Direct renders have a separate durable handoff, tombstone and ACK
		// protocol. The generic short-unit reconciler must never delete one.
		if item.profile == directDubbingProfile || item.profile == legacyDirectDubbingProfile || item.profile == "tarjama-direct-stream-v1" || item.profile == sourceFlacProfile || item.profile == sourceWindowProfile || item.profile == sourceInfoProfile || isComposeProfile(item.profile) || item.profile == joinAudioProfile || item.profile == onepassTwoAudioProfile || item.profile == onepassFIFOTwoAudioProfile || item.profile == tarAudioProfile {
			continue
		}
		_, _ = s.DB.Exec(ctx, "UPDATE dubbing_operations SET updated_at=now() WHERE key=$1", item.key)
		if !item.obsolete && !item.committed {
			continue
		}
		if item.remote == "" {
			if keyFence && item.obsolete {
				receipt, fenceErr := client.cancelDubbingByKey(ctx, item.key)
				if fenceErr == nil {
					if receipt.JobID == "" {
						_, fenceErr = s.DB.Exec(ctx, `UPDATE dubbing_operations SET cancel_requested=true,retired=true,reconcile_error='',updated_at=now() WHERE key=$1 AND remote_id='' AND NOT retired`, item.key)
					} else {
						_, fenceErr = s.DB.Exec(ctx, `UPDATE dubbing_operations SET cancel_requested=true,remote_id=$2,reconcile_error='',next_reconcile_at=now(),updated_at=now() WHERE key=$1 AND remote_id IN ('',$2) AND NOT retired`, item.key, receipt.JobID)
					}
					if fenceErr == nil {
						continue
					}
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
			}
			// Creation may have succeeded before a response was lost. Never
			// create an obsolete operation merely to discover its identity.
			// Keep the intent for a broker tombstone/lookup by key.
			if _, err = s.DB.Exec(ctx, `UPDATE dubbing_operations SET cancel_requested=true,reconcile_error='remote_identity_unresolved',next_reconcile_at=now()+interval '5 minutes',updated_at=now() WHERE key=$1 AND remote_id='' AND NOT retired`, item.key); err != nil {
				return err
			}
			continue
		}

		operationErr := func() error {
			op, err := client.status(ctx, item.remote)
			if err != nil {
				return err
			}
			if !remoteTerminal(op.State) {
				if item.obsolete {
					if err = client.action(ctx, item.remote, "cancel"); err != nil {
						return err
					}
				}
				return nil
			}
			if item.profile == dubbingVADProfile && op.State == "failed" {
				// Diagnostics must be retrieved and preserved privately before ACK;
				// this generic reconciler has no qualified diagnostic storage.
				return errors.New("Diagnostics VAD requis avant acquittement")
			}
			qwenFailure := validDubbingQwenProfile(item.profile) && (op.State == "failed" || (op.State == "acknowledged" && (op.FinalState == "failed" || (op.FinalState == "" && !item.committed))))
			if qwenFailure {
				// Never let an already-ACKed receipt with missing final state be
				// reclassified as a known failure from a different operation.
				if op.State == "acknowledged" && op.FinalState == "" {
					_, err = s.DB.Exec(ctx, `INSERT INTO dubbing_qwen_failure_diagnostics(operation_key,remote_id,category) VALUES($1,$2,'unavailable') ON CONFLICT DO NOTHING`, item.key, item.remote)
					if err != nil {
						return err
					}
					return errQwenDiagnosticReview
				}
				if err = s.prepareQwenFailureDiagnostic(ctx, client, item.key, item.remote); err != nil {
					return err
				}
			}
			if op.State != "acknowledged" {
				if err = client.action(ctx, item.remote, "ack"); err != nil {
					return err
				}
			}
			if qwenFailure {
				marked, markErr := s.DB.Exec(ctx, `UPDATE dubbing_qwen_failure_diagnostics SET ack_confirmed=true,updated_at=now() WHERE operation_key=$1 AND remote_id=$2 AND category NOT IN ('unknown','unavailable')`, item.key, item.remote)
				if markErr != nil {
					return markErr
				}
				if marked.RowsAffected() != 1 {
					return ErrConflict
				}
			}
			if _, err = s.DB.Exec(ctx, "UPDATE dubbing_operations SET retired=true,updated_at=$2 WHERE key=$1", item.key, time.Now()); err != nil {
				return err
			}
			return nil
		}()
		if operationErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			label := "reconciliation_pending"
			if errors.Is(operationErr, errQwenDiagnosticReview) {
				label = "diagnostic_review_required"
			}
			if _, err = s.DB.Exec(ctx, `UPDATE dubbing_operations SET reconcile_error=$2,next_reconcile_at=now()+interval '1 minute',updated_at=now() WHERE key=$1 AND NOT retired`, item.key, label); err != nil {
				return err
			}
		}

	}
	return nil
}
