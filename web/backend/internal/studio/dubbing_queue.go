package studio

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

// Prepared scheduler contract. It is deliberately not started by RunWorker:
// the administrator must qualify and register a separate isolated engine first.
// It never occupies an ordinary media/text job lease.
type DubbingWork struct {
	ID, Owner, ProjectID, Lease, Voice, Quality, Recipe string
	Version, Generation                                 int64
	Project                                             Project
	Paragraphs                                          []DubbingParagraph
	Ordinal                                             int
	Phase                                               string
	StartedAt                                           *time.Time
	RecoveryOrdinal                                     int
	RecoveryPhase, RecoveryToken                        string
	MemoryRetryTokens                                   map[recoveryUnit]string
	MemoryRetryChains                                   map[recoveryUnit][]recoveryAttempt
}
type recoveryUnit struct {
	Ordinal int
	Phase   string
}
type recoveryAttempt struct{ OldKey, Token string }
type DubbingCheckpoint struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	SourcePinID    string `json:"source_pin_id,omitempty"`
	AudioMS        int64  `json:"audio_ms"`
	SourceMS       int64  `json:"source_ms"`
	TextChars      int    `json:"text_chars"`
	RemoteID       string `json:"remote_id,omitempty"`
	Acknowledged   bool   `json:"acknowledged,omitempty"`
}

func (s *Store) ClaimDubbing(ctx context.Context) (DubbingWork, error) {
	var work DubbingWork
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return work, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(91372619)"); err != nil {
		return work, err
	}
	_, err = tx.Exec(ctx, `UPDATE dubbing_jobs d SET state='cancelled',lease='',lease_until=NULL,message='Les textes ont changé ; le doublage précédent est écarté.' FROM projects p WHERE d.project_id=p.id AND d.state IN ('queued','running') AND (d.source_version<>(p.document->>'version')::bigint OR d.generation<>(p.document->>'generation')::bigint)`)
	if err != nil {
		return work, err
	}
	var input, currentIdentity []byte
	var currentMedia, currentSHA string
	err = tx.QueryRow(ctx, `SELECT d.id,d.owner_id,d.project_id,d.source_version,d.generation,d.voice_id,d.quality,d.recipe,d.input,COALESCE(p.document->>'media',''),COALESCE(p.document->>'source_sha256',''),COALESCE(p.document->'media_identity','null'::jsonb),d.started_at FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id JOIN jobs original ON original.id=d.original_job WHERE ((d.state='queued' AND d.next_attempt_at<=now() AND NOT EXISTS(SELECT 1 FROM dubbing_memory_waits mw WHERE mw.job_id=d.id)) OR (d.state='running' AND d.lease_until<now())) AND (d.started_at IS NULL OR d.started_at > now()-interval '24 hours') AND original.state='succeeded' AND NOT EXISTS(SELECT 1 FROM dubbing_jobs active WHERE active.state='running' AND active.lease_until>now()) ORDER BY d.updated_at,d.created_at LIMIT 1 FOR UPDATE OF d SKIP LOCKED`).Scan(&work.ID, &work.Owner, &work.ProjectID, &work.Version, &work.Generation, &work.Voice, &work.Quality, &work.Recipe, &input, &currentMedia, &currentSHA, &currentIdentity, &work.StartedAt)
	if err != nil {
		return work, err
	}
	var snapshot struct {
		Project    Project            `json:"project"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}
	if json.Unmarshal(input, &snapshot) != nil || len(snapshot.Paragraphs) == 0 {
		return work, errors.New("Plan de doublage invalide")
	}
	work.Project = snapshot.Project
	work.Project.Media = currentMedia
	work.Project.SourceSHA256 = currentSHA
	work.Project.MediaIdentity = nil
	if err = json.Unmarshal(currentIdentity, &work.Project.MediaIdentity); err != nil {
		return work, errors.New("Identité média invalide")
	}
	work.Paragraphs = snapshot.Paragraphs
	var completed int
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM dubbing_units WHERE job_id=$1", work.ID).Scan(&completed); err != nil {
		return work, err
	}
	phases, err := dubbingPhases(work.Recipe)
	if err != nil {
		return work, err
	}
	if completed < len(work.Paragraphs)*len(phases) {
		work.Ordinal = completed / len(phases)
		work.Phase = phases[completed%len(phases)]
	} else if completed == len(work.Paragraphs)*len(phases) {
		work.Ordinal = len(work.Paragraphs)
		work.Phase = "assemble"
	} else {
		return work, errors.New("Checkpoints de doublage incohérents")
	}
	// Recovery is explicit and durable; completed units retain their original keys.
	err = tx.QueryRow(ctx, `SELECT retry_ordinal,retry_phase,retry_token FROM dubbing_recoveries WHERE job_id=$1`, work.ID).Scan(&work.RecoveryOrdinal, &work.RecoveryPhase, &work.RecoveryToken)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return work, err
	}
	if err == nil && (!pinIDPattern.MatchString(work.RecoveryToken) || work.RecoveryOrdinal < 0 || work.RecoveryOrdinal >= len(work.Paragraphs) || (work.RecoveryPhase != "synthesize" && work.RecoveryPhase != "align")) {
		return work, ErrConflict
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (ordinal,phase) ordinal,phase,retry_token FROM (
 SELECT ordinal,phase,retry_token,created_at,1 AS priority FROM dubbing_memory_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,0 AS priority FROM dubbing_exit1_private_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,2 AS priority FROM dubbing_second_private_retries WHERE job_id=$1
 ) retries ORDER BY ordinal,phase,priority DESC,created_at DESC`, work.ID)
	if err != nil {
		return work, err
	}
	work.MemoryRetryTokens = make(map[recoveryUnit]string)
	for rows.Next() {
		var unit recoveryUnit
		var token string
		if err = rows.Scan(&unit.Ordinal, &unit.Phase, &token); err != nil {
			break
		}
		if unit.Ordinal < 0 || unit.Ordinal >= len(work.Paragraphs) || (unit.Phase != "synthesize" && unit.Phase != "align") || !pinIDPattern.MatchString(token) {
			err = ErrConflict
			break
		}
		work.MemoryRetryTokens[unit] = token
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return work, err
	}
	// The adaptive context uses the full ordered chain to replace only the
	// interrupted fragment. Completed siblings retain their persisted keys.
	rows, err = tx.Query(ctx, `SELECT ordinal,phase,old_key,retry_token FROM (
 SELECT ordinal,phase,old_key,retry_token,created_at,1 AS priority FROM dubbing_memory_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,old_key,retry_token,created_at,0 AS priority FROM dubbing_exit1_private_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,old_key,retry_token,created_at,2 AS priority FROM dubbing_second_private_retries WHERE job_id=$1
 ) retries ORDER BY ordinal,phase,created_at,priority`, work.ID)
	if err != nil {
		return work, err
	}
	work.MemoryRetryChains = make(map[recoveryUnit][]recoveryAttempt)
	for rows.Next() {
		var unit recoveryUnit
		var a recoveryAttempt
		if err = rows.Scan(&unit.Ordinal, &unit.Phase, &a.OldKey, &a.Token); err != nil {
			break
		}
		if unit.Ordinal < 0 || unit.Ordinal >= len(work.Paragraphs) || (unit.Phase != "synthesize" && unit.Phase != "align") || (!strings.HasPrefix(a.OldKey, "dub-") || !validSHA(strings.TrimPrefix(a.OldKey, "dub-"))) || !pinIDPattern.MatchString(a.Token) {
			err = ErrConflict
			break
		}
		work.MemoryRetryChains[unit] = append(work.MemoryRetryChains[unit], a)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return work, err
	}
	work.Lease = id()
	_, err = tx.Exec(ctx, "UPDATE dubbing_jobs SET state='running',lease=$2,lease_until=LEAST(now()+interval '2 minutes',started_at+interval '24 hours'),message='',updated_at=now() WHERE id=$1", work.ID, work.Lease)
	if err != nil {
		return work, err
	}
	return work, tx.Commit(ctx)
}
func (s *Store) HeartbeatDubbing(ctx context.Context, w DubbingWork) bool {
	tag, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs d SET lease_until=LEAST(now()+interval '2 minutes',d.started_at+interval '24 hours') FROM projects p WHERE d.id=$1 AND d.lease=$2 AND d.state='running' AND d.lease_until>now() AND p.id=d.project_id AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint`, w.ID, w.Lease)
	return err == nil && tag.RowsAffected() == 1
}
func (s *Store) RecordDubbingUnit(ctx context.Context, w DubbingWork, c DubbingCheckpoint, elapsed time.Duration) error {
	// A long direct render is published only by the fenced quarantine commit.
	// The ordinary short-render checkpoint must never make it visible or ACK it.
	if isDirectDubbingRecipe(w.Recipe) && w.Phase == "assemble" {
		return errors.New("Publication longue non qualifiée")
	}
	if len(c.ArtifactSHA256) != 64 || strings.Trim(c.ArtifactSHA256, "0123456789abcdef") != "" || c.AudioMS < 0 || c.SourceMS < 0 || c.TextChars < 0 || elapsed < 0 {
		return errors.New("Checkpoint de doublage invalide")
	}
	if w.Phase != "synthesize" && w.Phase != "align" && w.Phase != "extract" && w.Phase != "render" && w.Phase != "assemble" {
		return errors.New("Phase de doublage invalide")
	}
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation {
			return ErrConflict
		}
		var valid bool
		if e := tx.QueryRow(ctx, "SELECT state='running' AND lease=$2 AND lease_until>now() FROM dubbing_jobs WHERE id=$1 FOR UPDATE", w.ID, w.Lease).Scan(&valid); e != nil || !valid {
			return ErrConflict
		}
		if c.SourcePinID != "" {
			if !pinIDPattern.MatchString(c.SourcePinID) || !currentMediaIdentity(*p) {
				return ErrConflict
			}
			var matches bool
			e := tx.QueryRow(ctx, `SELECT state='committed' AND owner_id=$2 AND project_id=$3 AND job_id=$4 AND source_version=$5 AND generation=$6 AND media=$7 AND sha256=$8 AND size=$9 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, c.SourcePinID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, p.Media, p.MediaIdentity.SHA256, p.MediaIdentity.Size).Scan(&matches)
			if e != nil || !matches {
				return ErrConflict
			}
		}
		phases, e := dubbingPhases(w.Recipe)
		if e != nil || len(w.Paragraphs) == 0 {
			return ErrConflict
		}
		var recipe string
		var completed int
		if e = tx.QueryRow(ctx, "SELECT recipe,(SELECT count(*) FROM dubbing_units WHERE job_id=$1) FROM dubbing_jobs WHERE id=$1", w.ID).Scan(&recipe, &completed); e != nil || recipe != w.Recipe {
			return ErrConflict
		}
		expectedOrdinal := completed / len(phases)
		expectedPhase := "assemble"
		if completed < len(w.Paragraphs)*len(phases) {
			expectedPhase = phases[completed%len(phases)]
		} else if completed != len(w.Paragraphs)*len(phases) {
			return ErrConflict
		}
		if w.Ordinal != expectedOrdinal || w.Phase != expectedPhase {
			return ErrConflict
		}
		b, e := json.Marshal(c)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", w.ID, w.Ordinal, w.Phase, b, elapsed.Milliseconds(), c.AudioMS, c.TextChars, c.SourceMS); e != nil {
			return e
		}
		state := "queued"
		if w.Phase == "assemble" {
			state = "succeeded"
		}
		_, e = tx.Exec(ctx, "UPDATE dubbing_jobs SET state=$2,lease='',lease_until=NULL,updated_at=now() WHERE id=$1", w.ID, state)
		return e
	})
	return err
}
func (s *Store) CancelDubbing(ctx context.Context, owner, pid, jid string) error {
	var count int
	err := s.DB.QueryRow(ctx, `WITH cancelled AS (UPDATE dubbing_jobs SET state='cancelled',lease='',lease_until=NULL,message='Doublage annulé',updated_at=now() WHERE id=$1 AND owner_id=$2 AND project_id=$3 AND state IN ('queued','running') RETURNING id), marked AS (UPDATE dubbing_operations SET cancel_requested=true,next_reconcile_at=now(),updated_at=now() WHERE job_id IN (SELECT id FROM cancelled) AND NOT retired RETURNING key) SELECT count(*) FROM cancelled`, jid, owner, pid).Scan(&count)
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrMissing
	}
	return nil
}

// LoadDubbingCheckpoint retrieves a previously committed unit only while the
// calling worker still owns the current job and the source snapshot is valid.
func (s *Store) LoadDubbingCheckpoint(ctx context.Context, w DubbingWork) (DubbingCheckpoint, error) {
	var checkpoint DubbingCheckpoint
	var raw []byte
	err := s.DB.QueryRow(ctx, `SELECT u.checkpoint FROM dubbing_units u JOIN dubbing_jobs d ON d.id=u.job_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 AND d.owner_id=$2 AND d.project_id=$3 AND d.state='running' AND d.lease=$4 AND d.lease_until>now() AND d.source_version=$5 AND d.generation=$6 AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint AND u.ordinal=$7 AND u.phase=$8`, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation, w.Ordinal, w.Phase).Scan(&raw)
	if err != nil {
		return checkpoint, err
	}
	if json.Unmarshal(raw, &checkpoint) != nil || !validSHA(checkpoint.ArtifactSHA256) {
		return DubbingCheckpoint{}, errors.New("Checkpoint de doublage invalide")
	}
	return checkpoint, nil
}

func dubbingPhases(recipe string) ([]string, error) {
	switch recipe {
	case legacyDubbingRecipe:
		return []string{"synthesize", "align", "render"}, nil
	case dubbingRecipe:
		return []string{"synthesize", "align", "extract", "render"}, nil
	case directDubbingRecipe, legacyDirectDubbingRecipe:
		return []string{"synthesize", "align"}, nil
	default:
		return nil, errors.New("Recette de doublage inconnue")
	}
}

// MarkDubbingAcknowledged records cleanup after a committed checkpoint. This
// is independent of a later project edit: no result is published by this call.
func (s *Store) MarkDubbingAcknowledged(ctx context.Context, w DubbingWork, remoteID string) error {
	if _, err := operationPath(remoteID); err != nil {
		return err
	}
	tag, err := s.DB.Exec(ctx, `UPDATE dubbing_units u SET checkpoint=jsonb_set(u.checkpoint,'{acknowledged}','true'::jsonb) FROM dubbing_jobs d WHERE u.job_id=d.id AND d.id=$1 AND d.owner_id=$2 AND d.project_id=$3 AND u.ordinal=$4 AND u.phase=$5 AND u.checkpoint->>'remote_id'=$6`, w.ID, w.Owner, w.ProjectID, w.Ordinal, w.Phase, remoteID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// ReconcileDubbingAcknowledgements handles the narrow crash window after a
// committed checkpoint and before ACK. Deletion tombstones and cancellation of
// operations without a checkpoint require a separate durable lifecycle.
func (s *Store) ReconcileDubbingAcknowledgements(ctx context.Context, client *IsolatedClient) error {
	if client == nil {
		return errors.New("Courtier de doublage indisponible")
	}
	rows, err := s.DB.Query(ctx, `SELECT d.id,d.owner_id,d.project_id,u.ordinal,u.phase,u.checkpoint->>'remote_id' FROM dubbing_units u JOIN dubbing_jobs d ON d.id=u.job_id WHERE COALESCE(u.checkpoint->>'remote_id','')<>'' AND COALESCE((u.checkpoint->>'acknowledged')::boolean,false)=false AND NOT (d.recipe IN ($1,$2) AND u.phase='assemble') AND u.next_ack_attempt_at<=now() ORDER BY d.updated_at LIMIT 32`, directDubbingRecipe, legacyDirectDubbingRecipe)
	if err != nil {
		return err
	}
	type pending struct {
		work   DubbingWork
		remote string
	}
	var items []pending
	for rows.Next() {
		var item pending
		if err = rows.Scan(&item.work.ID, &item.work.Owner, &item.work.ProjectID, &item.work.Ordinal, &item.work.Phase, &item.remote); err != nil {
			break
		}
		items = append(items, item)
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
		ackErr := func() error {
			remote, err := client.status(ctx, item.remote)
			if err != nil {
				return err
			}
			switch remote.State {
			case "succeeded":
				if err = client.action(ctx, item.remote, "ack"); err != nil {
					return err
				}
			case "acknowledged":
			default:
				return errors.New("État distant incompatible avec le checkpoint")
			}
			if err = s.MarkDubbingAcknowledged(ctx, item.work, item.remote); err != nil {
				return err
			}
			return nil
		}()
		if ackErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if _, err = s.DB.Exec(ctx, `UPDATE dubbing_units SET ack_error='ack_unconfirmed',next_ack_attempt_at=now()+interval '1 minute' WHERE job_id=$1 AND ordinal=$2 AND phase=$3 AND COALESCE((checkpoint->>'acknowledged')::boolean,false)=false`, item.work.ID, item.work.Ordinal, item.work.Phase); err != nil {
				return err
			}
		}

	}
	return nil
}

// FailDubbing prevents an unbounded expensive retry loop. No change is made
// when a checkpoint was already committed, the lease was lost or cancelled.
func (s *Store) FailDubbing(ctx context.Context, w DubbingWork) error {
	return s.failDubbing(ctx, w, "Le doublage a été interrompu.")
}

func (s *Store) failDubbing(ctx context.Context, w DubbingWork, message string) error {
	_, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL,message=$5,updated_at=now() WHERE id=$1 AND owner_id=$2 AND project_id=$3 AND state='running' AND lease=$4`, w.ID, w.Owner, w.ProjectID, w.Lease, message)
	return err
}
