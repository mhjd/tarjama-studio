package studio

// Explicit private-copy repair. Never called by the public API or a worker.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/jackc/pgx/v5"
)

func (s *Store) prepareMemoryRecovery(ctx context.Context, client *IsolatedClient, job, token, root string) (recoveryAudit, error) {
	return s.prepareMemoryRecoveryMode(ctx, client, job, token, root, false)
}

func (s *Store) prepareMemoryRecoveryMode(ctx context.Context, client *IsolatedClient, job, token, root string, validateOnly bool) (recoveryAudit, error) {
	var empty recoveryAudit
	if s == nil || s.DB == nil || client == nil || !pinIDPattern.MatchString(job) || !pinIDPattern.MatchString(token) || root == "" {
		return empty, ErrConflict
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.Serializable})
	if err != nil {
		return empty, err
	}
	defer tx.Rollback(ctx)
	var db, schema string
	if err = tx.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&db, &schema); err != nil {
		return empty, err
	}
	if db != "qualification" || !recoverySchemaPattern.MatchString(schema) {
		return empty, errors.New("Reprise réservée à la base de qualification")
	}
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(91372619)`); err != nil {
		return empty, err
	}
	var w DubbingWork
	var state, lease, message string
	var leaseEmpty, originalReady bool
	var snapshotRaw, currentRaw []byte
	err = tx.QueryRow(ctx, `SELECT d.id,d.owner_id,d.project_id,d.source_version,d.generation,d.voice_id,d.quality,d.recipe,d.state,d.lease,d.message,d.lease_until IS NULL,d.input,p.document,EXISTS(SELECT 1 FROM jobs j WHERE j.id=d.original_job AND j.owner_id=d.owner_id AND j.project_id=d.project_id AND j.source_version=d.source_version AND j.generation=d.generation AND j.state='succeeded') FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 FOR UPDATE OF d,p`, job).Scan(&w.ID, &w.Owner, &w.ProjectID, &w.Version, &w.Generation, &w.Voice, &w.Quality, &w.Recipe, &state, &lease, &message, &leaseEmpty, &snapshotRaw, &currentRaw, &originalReady)
	if err != nil {
		return empty, err
	}
	var current Project
	var snapshot struct {
		Project    Project            `json:"project"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}
	if json.Unmarshal(currentRaw, &current) != nil || json.Unmarshal(snapshotRaw, &snapshot) != nil || !currentMediaIdentity(current) || current.ID != w.ProjectID || current.Version != w.Version || current.Generation != w.Generation || !isDirectDubbingRecipe(w.Recipe) || !originalReady {
		return empty, ErrConflict
	}
	paragraphs, err := dubbingParagraphs(current.Segments)
	if err != nil || !reflect.DeepEqual(snapshot.Paragraphs, paragraphs) || snapshot.Project.ID != w.ProjectID || snapshot.Project.Version != w.Version || snapshot.Project.Generation != w.Generation || snapshot.Project.Media != current.Media || !reflect.DeepEqual(snapshot.Project.MediaIdentity, current.MediaIdentity) {
		return empty, ErrConflict
	}
	w.Project, w.Paragraphs = current, snapshot.Paragraphs
	err = tx.QueryRow(ctx, `SELECT retry_ordinal,retry_phase,retry_token FROM dubbing_recoveries WHERE job_id=$1`, job).Scan(&w.RecoveryOrdinal, &w.RecoveryPhase, &w.RecoveryToken)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return empty, err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (ordinal,phase) ordinal,phase,retry_token FROM (
 SELECT ordinal,phase,retry_token,created_at,1 AS priority FROM dubbing_memory_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,0 AS priority FROM dubbing_exit1_private_retries WHERE job_id=$1
 UNION ALL SELECT ordinal,phase,retry_token,created_at,2 AS priority FROM dubbing_second_private_retries WHERE job_id=$1
 ) retries ORDER BY ordinal,phase,priority DESC,created_at DESC`, job)
	if err != nil {
		return empty, err
	}
	w.MemoryRetryTokens = make(map[recoveryUnit]string)
	for rows.Next() {
		var unit recoveryUnit
		var t string
		if err = rows.Scan(&unit.Ordinal, &unit.Phase, &t); err != nil {
			break
		}
		if unit.Ordinal < 0 || unit.Ordinal >= len(paragraphs) || (unit.Phase != "synthesize" && unit.Phase != "align") || !pinIDPattern.MatchString(t) {
			err = ErrConflict
			break
		}
		w.MemoryRetryTokens[unit] = t
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return empty, err
	}
	// Every referenced pin must describe the exact project media and belong to
	// this job. The current committed pin or any retired historical pin may be
	// referenced by a checkpoint; no unverified media is accepted.
	rows, err = tx.Query(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND size=$7 AND sha256=$8 AND state IN ('retired','committed') FOR SHARE`, job, w.Owner, w.ProjectID, w.Version, w.Generation, current.Media, current.MediaIdentity.Size, current.MediaIdentity.SHA256)
	if err != nil {
		return empty, err
	}
	pins := make(map[string]bool)
	for rows.Next() {
		var pin string
		if err = rows.Scan(&pin); err != nil {
			break
		}
		pins[pin] = true
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return empty, err
	}
	rows, err = tx.Query(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 WHEN 'align' THEN 1 ELSE 2 END FOR SHARE`, job)
	if err != nil {
		return empty, err
	}
	var checkpoints []recoveryCheckpoint
	for rows.Next() {
		var cp recoveryCheckpoint
		var raw []byte
		if err = rows.Scan(&cp.Ordinal, &cp.Phase, &raw); err != nil {
			break
		}
		if json.Unmarshal(raw, &cp.Checkpoint) != nil || !cp.Checkpoint.Acknowledged {
			err = ErrConflict
			break
		}
		checkpoints = append(checkpoints, cp)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return empty, err
	}
	audit, err := auditRecoveryTakes(w, pins, root, checkpoints)
	if err != nil {
		return empty, err
	}
	if audit.NextPhase == "assemble" {
		return empty, errors.New("Reprise de rendu non qualifiée")
	}
	if validateOnly {
		if (state != "failed" && state != "cancelled") || lease != "" || !leaseEmpty || (state == "cancelled" && message != "Garde mémoire confirmé") {
			return empty, ErrConflict
		}
		w.Ordinal, w.Phase = audit.NextOrdinal, audit.NextPhase
		key, e := dubbingOperationKey(w)
		if e != nil {
			return empty, e
		}
		var remote string
		var retired bool
		if e = tx.QueryRow(ctx, `SELECT remote_id,retired FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND ordinal=$3 AND phase=$4 FOR SHARE`, key, job, w.Ordinal, w.Phase).Scan(&remote, &retired); e != nil || !retired || !safeID.MatchString(remote) {
			return empty, errors.New("Opération interrompue non réconciliée")
		}
		receipt, e := client.status(ctx, remote)
		if e != nil {
			return empty, e
		}
		if receipt.State != "acknowledged" || receipt.FinalState != "cancelled" || receipt.Error != "memory_below_threshold" || len(receipt.Outputs) != 0 {
			return empty, errors.New("La cause de l'arrêt n'est pas le garde mémoire confirmé")
		}
		return audit, nil
	}
	var pin string
	err = tx.QueryRow(ctx, `SELECT key FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND media=$6 AND size=$7 AND sha256=$8 AND state='committed' FOR SHARE`, job, w.Owner, w.ProjectID, w.Version, w.Generation, current.Media, current.MediaIdentity.Size, current.MediaIdentity.SHA256).Scan(&pin)
	if err != nil {
		return empty, errors.New("Pin engagé indisponible pour la reprise")
	}
	var pinReceipt struct {
		ID         string `json:"id"`
		Owner      string `json:"owner"`
		Project    string `json:"project"`
		Media      string `json:"media"`
		Generation int64  `json:"generation"`
		Size       int64  `json:"size"`
		SHA256     string `json:"sha256"`
		Stage      string `json:"stage"`
	}
	if err = client.json(ctx, "GET", "/v1/pins/"+pin, nil, &pinReceipt); err != nil {
		return empty, err
	}
	if pinReceipt.ID != pin || pinReceipt.Owner != w.Owner || pinReceipt.Project != w.ProjectID || pinReceipt.Media != current.Media || pinReceipt.Generation != w.Generation || pinReceipt.Size != current.MediaIdentity.Size || pinReceipt.SHA256 != current.MediaIdentity.SHA256 || pinReceipt.Stage != "committed" {
		return empty, errors.New("Identité distante du pin non confirmée")
	}
	var existingOrdinal int
	var existingPhase string
	err = tx.QueryRow(ctx, `SELECT ordinal,phase FROM dubbing_memory_retries WHERE job_id=$1 AND retry_token=$2`, job, token).Scan(&existingOrdinal, &existingPhase)
	if err == nil {
		alreadyCompleted := false
		for _, cp := range checkpoints {
			if cp.Ordinal == existingOrdinal && cp.Phase == existingPhase {
				alreadyCompleted = true
				break
			}
		}
		if (state != "queued" && state != "running" && state != "succeeded") || (!alreadyCompleted && (existingOrdinal != audit.NextOrdinal || existingPhase != audit.NextPhase)) {
			return empty, ErrConflict
		}
		return audit, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return empty, err
	}
	if (state != "failed" && state != "cancelled") || lease != "" || !leaseEmpty {
		return empty, ErrConflict
	}
	// A user cancellation must never be undone merely because a remote memory
	// cancellation happened nearby. Only an explicit memory marker can make a
	// locally cancelled job eligible; older ambiguous cancellations fail closed.
	if state == "cancelled" && message != "Garde mémoire confirmé" {
		return empty, ErrConflict
	}
	w.Ordinal, w.Phase = audit.NextOrdinal, audit.NextPhase
	oldKey, err := dubbingOperationKey(w)
	if err != nil {
		return empty, err
	}
	var remote string
	var retired bool
	if err = tx.QueryRow(ctx, `SELECT remote_id,retired FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND ordinal=$3 AND phase=$4 FOR SHARE`, oldKey, job, w.Ordinal, w.Phase).Scan(&remote, &retired); err != nil || !retired || !safeID.MatchString(remote) {
		return empty, errors.New("Opération interrompue non réconciliée")
	}
	receipt, err := client.status(ctx, remote)
	if err != nil {
		return empty, err
	}
	if receipt.State != "acknowledged" || receipt.FinalState != "cancelled" || receipt.Error != "memory_below_threshold" || len(receipt.Outputs) != 0 {
		return empty, errors.New("La cause de l'arrêt n'est pas le garde mémoire confirmé")
	}

	_, err = tx.Exec(ctx, `INSERT INTO dubbing_memory_retries(job_id,ordinal,phase,attempt,retry_token,old_key,remote_id,pin_id,reason) SELECT $1,$2,$3,COALESCE(MAX(attempt),0)+1,$4,$5,$6,$7,'memory_below_threshold' FROM dubbing_memory_retries WHERE job_id=$1 AND ordinal=$2 AND phase=$3`, job, w.Ordinal, w.Phase, token, oldKey, remote, pin)
	if err != nil {
		return empty, err
	}
	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',message='',updated_at=now() WHERE id=$1 AND state IN ('failed','cancelled') AND lease='' AND lease_until IS NULL`, job)
	if err != nil {
		return empty, err
	}
	if tag.RowsAffected() != 1 {
		return empty, ErrConflict
	}
	if err = tx.Commit(ctx); err != nil {
		return empty, err
	}
	return audit, nil
}

// DubbingMemoryRecoveryQualificationCommand never starts a worker or mutates
// broker jobs. It is only available for an explicitly selected private copy.
func DubbingMemoryRecoveryQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || len(args) != 4 || args[0] != "--confirmed-private-copy" || !pinIDPattern.MatchString(args[1]) || !pinIDPattern.MatchString(args[2]) || !filepath.IsAbs(args[3]) || filepath.Clean(args[3]) != args[3] {
		return errors.New("Commande de reprise privée invalide")
	}
	cfg, err := LoadDubbingRuntimeCandidate()
	if err != nil {
		return err
	}
	client, err := (qualificationMTLSIdentity{Address: cfg.Address, Socket: cfg.Socket, TokenFile: cfg.TokenFile, CAFile: cfg.CAFile, CertFile: cfg.CertFile, KeyFile: cfg.KeyFile}).client()
	if err != nil {
		return err
	}
	defer client.HTTP.CloseIdleConnections()
	result, err := s.prepareMemoryRecovery(ctx, client, args[1], args[2], args[3])
	if err != nil {
		return err
	}
	fmt.Printf("Reprise mémoire privée préparée : %d synthèses, %d alignements ; prochaine unité %d/%s. Aucun traitement lancé.\n", result.Synthesized, result.Aligned, result.NextOrdinal, result.NextPhase)
	return nil
}
