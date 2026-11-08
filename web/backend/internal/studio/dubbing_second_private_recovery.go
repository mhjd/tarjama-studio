package studio

// Explicit second qualification-only retry; the failed remote diagnostic remains unacknowledged.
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

func (s *Store) prepareSecondPrivateRecovery(ctx context.Context, client *IsolatedClient, job, token, root string) (recoveryAudit, error) {
	return s.prepareSecondPrivateRecoveryMode(ctx, client, job, token, root, false)
}
func (s *Store) prepareSecondPrivateRecoveryMode(ctx context.Context, client *IsolatedClient, job, token, root string, validateOnly bool) (recoveryAudit, error) {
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

	if audit.Synthesized != 71 || audit.Aligned != 71 || audit.NextOrdinal != 71 || audit.NextPhase != "synthesize" || len(checkpoints) != 142 {
		return empty, errors.New("Copie à 142 checkpoints requise")
	}
	// A replay of the same committed preparation is harmless, including after a
	// crash between commit and the response. A different token is never accepted.
	var existingToken, existingPin string
	err = tx.QueryRow(ctx, `SELECT retry_token,pin_id FROM dubbing_second_private_retries WHERE job_id=$1`, job).Scan(&existingToken, &existingPin)
	alreadyPrepared := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return empty, err
	}
	if alreadyPrepared && (existingToken != token || (state != "queued" && state != "running" && state != "succeeded") || validateOnly) {
		return empty, ErrConflict
	}
	var oldKey, remote string
	var retired bool
	if !alreadyPrepared {

		// Never reverse a user cancellation or a live/expired worker lease here.
		if state != "failed" || lease != "" || !leaseEmpty {
			return empty, ErrConflict
		}
		var otherPending bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM media_operations mo JOIN dubbing_jobs d ON d.original_job=mo.job_id WHERE d.id=$1 AND NOT mo.retired)`, job).Scan(&otherPending); err != nil {
			return empty, err
		}
		if otherPending {
			return empty, errors.New("Annulation du média non réconciliée")
		}
		w.Ordinal, w.Phase = 71, "synthesize"
		oldKey, err = dubbingOperationKey(w)
		if err != nil {
			return empty, err
		}
		var profile string
		err = tx.QueryRow(ctx, `SELECT remote_id,profile,retired FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND ordinal=71 AND phase='synthesize' FOR UPDATE`, oldKey, job).Scan(&remote, &profile, &retired)
		if err != nil || !validDubbingQwenProfile(profile) || !safeID.MatchString(remote) {
			return empty, errors.New("Opération Qwen interrompue non identifiée")
		}
		var others bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_operations WHERE job_id=$1 AND NOT retired AND key<>$2)`, job, oldKey).Scan(&others); err != nil {
			return empty, err
		}
		if others {
			return empty, errors.New("Autres opérations non réconciliées")
		}
		receipt, err := client.status(ctx, remote)
		if err != nil {
			return empty, err
		}
		if receipt.State != "failed" || receipt.Error != "operation failed" || len(receipt.Outputs) != 0 {
			return empty, errors.New("Échec Qwen non acquitté non confirmé")
		}
		var category, diagnosticRemote string
		var acknowledged bool
		err = tx.QueryRow(ctx, `SELECT remote_id,category,ack_confirmed FROM dubbing_qwen_failure_diagnostics WHERE operation_key=$1 FOR SHARE`, oldKey).Scan(&diagnosticRemote, &category, &acknowledged)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return empty, err
		}
		if err == nil && (diagnosticRemote != remote || acknowledged || (category != "unknown" && category != "unavailable")) {
			return empty, errors.New("Diagnostic non acquitté à préserver")
		}
		if retired {
			return empty, errors.New("Opération échouée déjà retirée")
		}
		var previousToken string
		if err = tx.QueryRow(ctx, `SELECT retry_token FROM dubbing_exit1_private_retries WHERE job_id=$1 AND ordinal=71 AND phase='synthesize'`, job).Scan(&previousToken); err != nil || previousToken == token || w.MemoryRetryTokens[recoveryUnit{71, "synthesize"}] != previousToken {
			return empty, errors.New("Première reprise absente ou identité réutilisée")
		}
		if validateOnly {
			return audit, nil
		}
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

	if alreadyPrepared {
		if existingPin != pin {
			return empty, ErrConflict
		}
		var replayRemote string
		var unchanged bool
		err = tx.QueryRow(ctx, `SELECT r.remote_id,NOT o.retired AND (d.operation_key IS NULL OR (NOT d.ack_confirmed AND d.category IN ('unknown','unavailable') AND d.remote_id=r.remote_id)) FROM dubbing_second_private_retries r JOIN dubbing_operations o ON o.key=r.old_key LEFT JOIN dubbing_qwen_failure_diagnostics d ON d.operation_key=r.old_key WHERE r.job_id=$1`, job).Scan(&replayRemote, &unchanged)
		if err != nil || !unchanged {
			return empty, errors.New("Diagnostic précédent non préservé")
		}
		receipt, e := client.status(ctx, replayRemote)
		if e != nil || receipt.State != "failed" || receipt.Error != "operation failed" || len(receipt.Outputs) != 0 {
			return empty, errors.New("Échec précédent non acquitté non confirmé")
		}
		return audit, tx.Commit(ctx)
	}
	// Never ACK, retire or alter the prior failed operation or its diagnostic.
	_, err = tx.Exec(ctx, `INSERT INTO dubbing_second_private_retries(job_id,ordinal,phase,retry_token,old_key,remote_id,pin_id,reason) VALUES($1,71,'synthesize',$2,$3,$4,$5,'operator_review_unacknowledged')`, job, token, oldKey, remote, pin)
	if err != nil {
		return empty, err
	}

	tag, err := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='queued',message='',next_attempt_at=now(),updated_at=now() WHERE id=$1 AND state='failed' AND lease='' AND lease_until IS NULL`, job)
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

// Commands are intentionally unavailable outside the isolated qualification mode.
// The operator-facing commands are tied to the synthetic Sirat copy, not a user project.
func secondQualificationStore(ctx context.Context, s *Store, job string) bool {
	if s == nil || s.DB == nil || job != "955d0ec1fa2ba59703cd6d166046e6af" {
		return false
	}
	var database, schema string
	return s.DB.QueryRow(ctx, `SELECT current_database(), current_schema()`).Scan(&database, &schema) == nil && database == "qualification" && schema == "test_0854aafda71fef1cbda41f5ae1221908"
}

func DubbingSecondPrivateRecoveryQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || len(args) != 5 || args[0] != "--confirmed-private-copy" || args[1] != "--reviewed-diagnostic-preserved" || !pinIDPattern.MatchString(args[2]) || !pinIDPattern.MatchString(args[3]) || !filepath.IsAbs(args[4]) || filepath.Clean(args[4]) != args[4] {
		return errors.New("Commande de reprise privée invalide")
	}
	if !secondQualificationStore(ctx, s, args[2]) {
		return errors.New("Copie de qualification non reconnue")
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
	_, err = s.prepareSecondPrivateRecovery(ctx, client, args[2], args[3], args[4])
	if err != nil {
		return err
	}
	fmt.Println("Seconde reprise privée préparée ; diagnostic préservé sans ACK, aucun worker lancé.")
	return nil
}

func DubbingSecondPrivateRepinQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || len(args) != 6 || args[0] != "--confirmed-private-copy" || args[1] != "--reviewed-diagnostic-preserved" || !pinIDPattern.MatchString(args[2]) || !pinIDPattern.MatchString(args[3]) || !filepath.IsAbs(args[4]) || filepath.Clean(args[4]) != args[4] || !pinIDPattern.MatchString(args[5]) {
		return errors.New("Commande de repin privée invalide")
	}
	if !secondQualificationStore(ctx, s, args[2]) {
		return errors.New("Copie de qualification non reconnue")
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
	if err = s.prepareSecondReplacementPin(ctx, client, args[2], args[3], args[4], args[5]); err != nil {
		return err
	}
	fmt.Println("Pin privé engagé ; diagnostic préservé sans ACK, aucun worker lancé.")
	return nil
}
