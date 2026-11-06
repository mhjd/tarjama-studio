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
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation {
			return ErrConflict
		}
		var valid bool
		if err := tx.QueryRow(ctx, "SELECT state='running' AND lease=$2 AND lease_until>now() FROM dubbing_jobs WHERE id=$1 FOR UPDATE", w.ID, w.Lease).Scan(&valid); err != nil || !valid {
			return ErrConflict
		}
		tag, err := tx.Exec(ctx, "UPDATE dubbing_operations SET remote_id=$2,updated_at=now() WHERE key=$1 AND remote_id IN ('',$2) AND NOT retired", key, remote)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		return nil
	})
	return err
}

// ReconcileDubbingOperations is deliberately separate from the production
// worker. Call only with the isolated TTS broker assigned to these operations.
func (s *Store) ReconcileDubbingOperations(ctx context.Context, client *IsolatedClient) error {
	if client == nil {
		return errors.New("Courtier de doublage indisponible")
	}
	rows, err := s.DB.Query(ctx, `SELECT o.key,o.remote_id,o.profile,o.voice_id,(d.id IS NULL OR d.state IN ('cancelled','failed','expired') OR p.id IS NULL OR d.source_version<>(p.document->>'version')::bigint OR d.generation<>(p.document->>'generation')::bigint),EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id=o.job_id AND u.ordinal=o.ordinal AND u.phase=o.phase) FROM dubbing_operations o LEFT JOIN dubbing_jobs d ON d.id=o.job_id LEFT JOIN projects p ON p.id=o.project_id AND p.owner_id=o.owner_id WHERE NOT o.retired ORDER BY o.updated_at LIMIT 32`)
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
		if item.profile == directDubbingProfile || item.profile == legacyDirectDubbingProfile || item.profile == "tarjama-direct-stream-v1" || item.profile == sourceFlacProfile || item.profile == sourceWindowProfile || isComposeProfile(item.profile) || item.profile == joinAudioProfile || item.profile == onepassTwoAudioProfile || item.profile == onepassFIFOTwoAudioProfile || item.profile == tarAudioProfile {
			continue
		}
		_, _ = s.DB.Exec(ctx, "UPDATE dubbing_operations SET updated_at=now() WHERE key=$1", item.key)
		if !item.obsolete && !item.committed {
			continue
		}
		if item.remote == "" {
			switch {
			case validDubbingQwenProfile(item.profile):
			case item.profile == "tarjama-tts-vad-test-v1", item.profile == dubbingVADProfile, item.profile == "tarjama-tts-whisper-v1", item.profile == "tarjama-tts-extract-window-v1", item.profile == "tarjama-tts-render-unit-v1", item.profile == "tarjama-tts-assemble-1-v1", item.profile == "tarjama-tts-assemble-2-v1", item.profile == "tarjama-tts-assemble-3-v1":
			default:
				return errors.New("Profil de doublage inconnu")
			}
			if !validVoice(item.voice) {
				return errors.New("Voix de doublage inconnue")
			}
			params := map[string]string{}
			if item.profile != "tarjama-tts-whisper-v1" && item.profile != "tarjama-tts-extract-window-v1" && item.profile != "tarjama-tts-vad-test-v1" && item.profile != dubbingVADProfile {
				params["voice_id"] = item.voice
			}
			op, err := client.create(ctx, operationRequest{Key: item.key, Profile: item.profile, Params: params})
			if err != nil {
				return err
			}
			item.remote = op.ID
			if _, err = s.DB.Exec(ctx, "UPDATE dubbing_operations SET remote_id=$2 WHERE key=$1 AND remote_id=''", item.key, item.remote); err != nil {
				return err
			}
		}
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
			continue
		}
		if item.profile == dubbingVADProfile && op.State == "failed" {
			// Diagnostics must be retrieved and preserved privately before ACK;
			// this generic reconciler has no qualified diagnostic storage.
			return errors.New("Diagnostics VAD requis avant acquittement")
		}
		if op.State != "acknowledged" {
			if err = client.action(ctx, item.remote, "ack"); err != nil {
				return err
			}
		}
		if _, err = s.DB.Exec(ctx, "UPDATE dubbing_operations SET retired=true,updated_at=$2 WHERE key=$1", item.key, time.Now()); err != nil {
			return err
		}
	}
	return nil
}
