package studio

// Explicit qualification-only recovery. This is not exposed by the API or
// called at startup. The caller must ensure the checkpoint directory is an
// immutable private copy throughout the audit and until the worker consumes it.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"

	"github.com/jackc/pgx/v5"
)

var recoverySchemaPattern = regexp.MustCompile(`^test_[0-9a-f]{32}$`)

// prepareCancelledRecovery atomically records a new identity for exactly the
// unfinished operation and queues the original job. A duplicate token is an
// idempotent no-op. The old job, checkpoints, pin and remote operation remain.
func (s *Store) prepareCancelledRecovery(ctx context.Context, client *IsolatedClient, job, token, root string) (recoveryAudit, error) {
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
	var state string
	var snapshotRaw, currentRaw []byte
	err = tx.QueryRow(ctx, `SELECT d.id,d.owner_id,d.project_id,d.source_version,d.generation,d.voice_id,d.quality,d.recipe,d.state,d.input,p.document FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 FOR UPDATE OF d,p`, job).Scan(&w.ID, &w.Owner, &w.ProjectID, &w.Version, &w.Generation, &w.Voice, &w.Quality, &w.Recipe, &state, &snapshotRaw, &currentRaw)
	if err != nil {
		return empty, err
	}
	var current Project
	if json.Unmarshal(currentRaw, &current) != nil || current.ID != w.ProjectID || current.Version != w.Version || current.Generation != w.Generation || !currentMediaIdentity(current) {
		return empty, ErrConflict
	}
	var snapshot struct {
		Project    Project            `json:"project"`
		Paragraphs []DubbingParagraph `json:"paragraphs"`
	}
	if json.Unmarshal(snapshotRaw, &snapshot) != nil {
		return empty, ErrConflict
	}
	paragraphs, err := dubbingParagraphs(current.Segments)
	if err != nil || !reflect.DeepEqual(snapshot.Paragraphs, paragraphs) || snapshot.Project.ID != w.ProjectID || snapshot.Project.Version != w.Version || snapshot.Project.Generation != w.Generation || snapshot.Project.Media != current.Media || !reflect.DeepEqual(snapshot.Project.MediaIdentity, current.MediaIdentity) {
		return empty, ErrConflict
	}
	w.Project, w.Paragraphs = current, snapshot.Paragraphs
	var previousToken string
	var previousOrdinal int
	var previousPhase string
	err = tx.QueryRow(ctx, `SELECT retry_token,retry_ordinal,retry_phase FROM dubbing_recoveries WHERE job_id=$1`, job).Scan(&previousToken, &previousOrdinal, &previousPhase)
	if err == nil {
		if previousToken != token || (state != "queued" && state != "running") {
			return empty, ErrConflict
		}
		result := recoveryAudit{Synthesized: previousOrdinal, Aligned: previousOrdinal, NextOrdinal: previousOrdinal, NextPhase: previousPhase}
		if previousPhase == "align" {
			result.Synthesized++
		}
		return result, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return empty, err
	}
	if state != "cancelled" || !isDirectDubbingRecipe(w.Recipe) {
		return empty, ErrConflict
	}
	var originalReady bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_jobs d JOIN jobs j ON j.id=d.original_job WHERE d.id=$1 AND j.owner_id=d.owner_id AND j.project_id=d.project_id AND j.source_version=d.source_version AND j.generation=d.generation AND j.state='succeeded')`, w.ID).Scan(&originalReady); err != nil || !originalReady {
		return empty, errors.New("Export original indisponible pour la reprise")
	}
	var oldPin, oldSHA, oldMedia string
	var oldSize, oldGeneration, oldVersion int64
	err = tx.QueryRow(ctx, `SELECT key,sha256,media,size,generation,source_version FROM source_pin_operations WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND state='retired'`, w.ID, w.Owner, w.ProjectID).Scan(&oldPin, &oldSHA, &oldMedia, &oldSize, &oldGeneration, &oldVersion)
	if err != nil {
		return empty, err
	}
	if oldSHA != current.MediaIdentity.SHA256 || oldMedia != current.Media || oldSize != current.MediaIdentity.Size || oldGeneration != w.Generation || oldVersion != w.Version {
		return empty, ErrConflict
	}
	rows, err := tx.Query(ctx, `SELECT ordinal,phase,checkpoint FROM dubbing_units WHERE job_id=$1 ORDER BY ordinal,CASE phase WHEN 'synthesize' THEN 0 WHEN 'align' THEN 1 ELSE 2 END`, w.ID)
	if err != nil {
		return empty, err
	}
	var checkpoints []recoveryCheckpoint
	for rows.Next() {
		var r recoveryCheckpoint
		var raw []byte
		if err = rows.Scan(&r.Ordinal, &r.Phase, &raw); err != nil {
			break
		}
		if json.Unmarshal(raw, &r.Checkpoint) != nil || !r.Checkpoint.Acknowledged {
			err = ErrConflict
			break
		}
		checkpoints = append(checkpoints, r)
	}
	rows.Close()
	if err != nil {
		return empty, err
	}
	if err = rows.Err(); err != nil {
		return empty, err
	}
	audit, err := auditCancelledTakes(w, oldPin, root, checkpoints)
	if err != nil {
		return empty, err
	}
	if audit.NextPhase == "assemble" {
		return empty, errors.New("Reprise de rendu non qualifiée")
	}
	w.Ordinal, w.Phase = audit.NextOrdinal, audit.NextPhase
	oldKey, err := dubbingOperationKey(w)
	if err != nil {
		return empty, err
	}
	var remote string
	var retired bool
	err = tx.QueryRow(ctx, `SELECT remote_id,retired FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND ordinal=$3 AND phase=$4`, oldKey, w.ID, w.Ordinal, w.Phase).Scan(&remote, &retired)
	if err != nil || !retired || !safeID.MatchString(remote) {
		return empty, errors.New("Opération interrompue non réconciliée")
	}
	status, err := client.status(ctx, remote)
	if err != nil {
		return empty, fmt.Errorf("État distant de reprise indisponible: %w", err)
	}
	if status.State != "cancelled" && status.State != "acknowledged" {
		return empty, errors.New("Opération distante non terminée")
	}
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_recoveries(job_id,owner_id,project_id,source_version,generation,original_pin,source_sha256,retry_ordinal,retry_phase,retry_token) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, oldPin, oldSHA, w.Ordinal, w.Phase, token)
	if err != nil {
		return empty, err
	}
	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',message='',updated_at=now() WHERE id=$1 AND state='cancelled' AND lease='' AND lease_until IS NULL`, w.ID)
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

// Old takes can be consumed only if both the historic retired pin and the new
// committed pin belong to this exact recovered job and attest identical bytes.
func (s *Store) recoveryAllowsHistoricalPin(ctx context.Context, w DubbingWork, oldPin, newPin string) bool {
	if !pinIDPattern.MatchString(oldPin) || !pinIDPattern.MatchString(newPin) {
		return false
	}
	var ok bool
	err := s.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id JOIN source_pin_operations old ON old.key=$2 JOIN source_pin_operations fresh ON fresh.key=$3 WHERE d.id=$1 AND (EXISTS(SELECT 1 FROM dubbing_recoveries r WHERE r.job_id=d.id AND r.original_pin=old.key AND r.owner_id=d.owner_id AND r.project_id=d.project_id AND r.source_version=d.source_version AND r.generation=d.generation AND r.source_sha256=old.sha256) OR EXISTS(SELECT 1 FROM dubbing_memory_retries mr WHERE mr.job_id=d.id AND mr.pin_id=old.key)) AND d.owner_id=$4 AND d.project_id=$5 AND d.source_version=$6 AND d.generation=$7 AND d.state='running' AND d.lease=$8 AND d.lease_until>now() AND old.state='retired' AND fresh.state='committed' AND old.job_id=d.id AND fresh.job_id=d.id AND old.owner_id=d.owner_id AND fresh.owner_id=d.owner_id AND old.project_id=d.project_id AND fresh.project_id=d.project_id AND old.media=fresh.media AND old.size=fresh.size AND old.sha256=fresh.sha256 AND fresh.sha256=p.document->'media_identity'->>'sha256' AND old.source_version=d.source_version AND fresh.source_version=d.source_version AND old.generation=d.generation AND fresh.generation=d.generation AND (p.document->>'version')::bigint=d.source_version AND (p.document->>'generation')::bigint=d.generation)`, w.ID, oldPin, newPin, w.Owner, w.ProjectID, w.Version, w.Generation, w.Lease).Scan(&ok)
	return err == nil && ok
}

// DubbingRecoveryQualificationCommand is deliberately unavailable to API and
// production mode. It prepares one explicitly named job but does not start a
// worker or perform any synthesis. Run with workers gated and broker read-only.
func DubbingRecoveryQualificationCommand(ctx context.Context, s *Store, args []string) error {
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
	result, err := s.prepareCancelledRecovery(ctx, client, args[1], args[2], args[3])
	if err != nil {
		return err
	}
	fmt.Printf("Reprise privée préparée : %d synthèses, %d alignements ; prochaine unité %d/%s. Aucun traitement lancé.\n", result.Synthesized, result.Aligned, result.NextOrdinal, result.NextPhase)
	return nil
}
