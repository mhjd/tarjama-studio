package studio

// Private, explicitly invoked replacement pin. No worker is started.
import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

// prepareMemoryReplacementPin must run with private-copy workers gated and
// the source library protected by the broker's pin helper and reservations.
// Each external action follows a durable DB intent, keyed by caller-provided ID.
func (s *Store) prepareMemoryReplacementPin(ctx context.Context, client *IsolatedClient, job, token, root, key string) error {
	return s.preparePrivateReplacementPin(ctx, client, job, token, root, key, false, func() error { _, err := s.prepareMemoryRecoveryMode(ctx, client, job, token, root, true); return err })
}

func (s *Store) prepareExit1ReplacementPin(ctx context.Context, client *IsolatedClient, job, token, root, key string) error {
	return s.preparePrivateReplacementPin(ctx, client, job, token, root, key, true, func() error {
		_, err := s.prepareExit1PrivateRecoveryMode(ctx, client, job, token, root, true)
		return err
	})
}

func (s *Store) prepareSecondReplacementPin(ctx context.Context, client *IsolatedClient, job, token, root, key string) error {
	return s.preparePrivateReplacementPin(ctx, client, job, token, root, key, true, func() error {
		_, err := s.prepareSecondPrivateRecoveryMode(ctx, client, job, token, root, true)
		return err
	})
}

func (s *Store) preparePrivateReplacementPin(ctx context.Context, client *IsolatedClient, job, token, root, key string, failedOnly bool, validate func() error) error {
	if !pinIDPattern.MatchString(key) {
		return ErrConflict
	}
	if err := validate(); err != nil {
		return err
	}
	conn, err := s.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,91372624))`, key).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ErrConflict
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var ok bool
		if e := conn.QueryRow(c, `SELECT pg_advisory_unlock(hashtextextended($1,91372624))`, key).Scan(&ok); e != nil || !ok {
			_ = conn.Conn().Close(c)
		}
	}()
	// Hold the project/job locks whenever a decision is persisted or a remote
	// commit is made. The helper itself provides byte stability and reservation.
	fresh := func(tx pgx.Tx) (sourcePinOperation, error) {
		var op sourcePinOperation
		var state, lease, message string
		var leaseNull, originalReady, noMedia bool
		err := tx.QueryRow(ctx, `SELECT d.owner_id,d.project_id,COALESCE(p.document->>'media',''),d.generation,d.source_version,d.id,d.state,d.lease,d.message,d.lease_until IS NULL,COALESCE(p.document->'media_identity'->>'sha256',''),COALESCE((p.document->'media_identity'->>'size')::bigint,0),EXISTS(SELECT 1 FROM jobs j WHERE j.id=d.original_job AND j.state='succeeded' AND j.owner_id=d.owner_id AND j.project_id=d.project_id AND j.source_version=d.source_version AND j.generation=d.generation),NOT EXISTS(SELECT 1 FROM media_operations mo WHERE mo.job_id=d.original_job AND NOT mo.retired) FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 AND (p.document->>'version')::bigint=d.source_version AND (p.document->>'generation')::bigint=d.generation AND (p.document->'media_identity'->>'name')=p.document->>'media' AND (p.document->'media_identity'->>'generation')::bigint=d.generation FOR UPDATE OF d,p`, job).Scan(&op.Owner, &op.Project, &op.Media, &op.Generation, &op.Version, &op.Job, &state, &lease, &message, &leaseNull, &op.ExpectedSHA256, &op.Size, &originalReady, &noMedia)
		if err != nil {
			return op, err
		}
		op.Key = key
		if (state != "failed" && state != "cancelled") || (failedOnly && state != "failed") || (state == "cancelled" && message != "Garde mémoire confirmé") || lease != "" || !leaseNull || !originalReady || !noMedia || !validPinRequest(op.sourcePinRequest) || op.Size <= 0 || op.Size > MaxMediaBytes || !validSHA(op.ExpectedSHA256) {
			return op, ErrConflict
		}
		return op, nil
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	op, err := fresh(tx)
	if err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,expected_sha256,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'requested') ON CONFLICT DO NOTHING`, key, op.Owner, op.Project, op.Media, op.Generation, op.Version, op.Job, op.ExpectedSHA256)
	if err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	stored, err := scanPin(tx.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1 FOR UPDATE`, key))
	if err != nil || stored.Owner != op.Owner || stored.Project != op.Project || stored.Media != op.Media || stored.Generation != op.Generation || stored.Version != op.Version || stored.Job != op.Job || stored.ExpectedSHA256 != op.ExpectedSHA256 {
		_ = tx.Rollback(ctx)
		return ErrConflict
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	sameSource := func(current sourcePinOperation) bool {
		return current.Owner == op.Owner && current.Project == op.Project && current.Media == op.Media && current.Generation == op.Generation && current.Version == op.Version && current.Job == op.Job && current.Size == op.Size && current.ExpectedSHA256 == op.ExpectedSHA256
	}
	if stored.State == "requested" {
		var receipt sourcePinReceipt
		if err = client.json(ctx, "POST", "/v1/pins", stored.sourcePinRequest, &receipt); err != nil {
			return err
		}
		if !validPinReceipt(receipt, stored.sourcePinRequest) || receipt.Size != op.Size {
			if _, err = conn.Exec(ctx, `UPDATE source_pin_operations SET state='abort_requested',updated_at=now() WHERE key=$1 AND state='requested'`, key); err != nil {
				return err
			}
			return errors.New("Reçu du nouveau pin incohérent ; abort à réconcilier")
		}
		tx, err = conn.Begin(ctx)
		if err != nil {
			return err
		}
		current, e := fresh(tx)
		if e != nil || !sameSource(current) {
			_ = tx.Rollback(ctx)
			if e != nil {
				return e
			}
			return ErrConflict
		}
		tag, e := tx.Exec(ctx, `UPDATE source_pin_operations SET state='bound',size=$2,sha256=$3,updated_at=now() WHERE key=$1 AND state='requested'`, key, receipt.Size, receipt.SHA256)
		if e != nil || tag.RowsAffected() != 1 {
			_ = tx.Rollback(ctx)
			if e != nil {
				return e
			}
			return ErrConflict
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		stored.State = "bound"
	}
	if stored.State == "bound" {
		tx, err = conn.Begin(ctx)
		if err != nil {
			return err
		}
		current, e := fresh(tx)
		if e != nil || !sameSource(current) {
			_ = tx.Rollback(ctx)
			if e != nil {
				return e
			}
			return ErrConflict
		}
		if err = client.json(ctx, "POST", "/v1/pins/"+key+"/commit", nil, nil); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		tag, e := tx.Exec(ctx, `UPDATE source_pin_operations SET state='committed',updated_at=now() WHERE key=$1 AND state='bound'`, key)
		if e != nil || tag.RowsAffected() != 1 {
			_ = tx.Rollback(ctx)
			if e != nil {
				return e
			}
			return ErrConflict
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
		stored.State = "committed"
	}
	if stored.State == "abort_requested" {
		if err = client.json(ctx, "POST", "/v1/pins/"+key+"/abort", nil, nil); err != nil {
			return err
		}
		if _, err = conn.Exec(ctx, `UPDATE source_pin_operations SET state='aborted',updated_at=now() WHERE key=$1 AND state='abort_requested'`, key); err != nil {
			return err
		}
		return errors.New("Pin rejeté et abort confirmé")
	}
	if stored.State != "committed" {
		return errors.New("Pin non engagé ; réconciliation nécessaire")
	}
	var remote struct {
		ID         string `json:"id"`
		Owner      string `json:"owner"`
		Project    string `json:"project"`
		Media      string `json:"media"`
		Generation int64  `json:"generation"`
		Size       int64  `json:"size"`
		SHA256     string `json:"sha256"`
		Stage      string `json:"stage"`
	}
	if err = client.json(ctx, "GET", "/v1/pins/"+key, nil, &remote); err != nil {
		return err
	}
	if remote.ID != key || remote.Owner != op.Owner || remote.Project != op.Project || remote.Media != op.Media || remote.Generation != op.Generation || remote.Size != op.Size || remote.SHA256 != op.ExpectedSHA256 || remote.Stage != "committed" {
		return errors.New("Reçu distant du pin non confirmé")
	}
	return nil
}

func DubbingMemoryRepinQualificationCommand(ctx context.Context, s *Store, args []string) error {
	if os.Getenv("APP_MODE") != "test" || len(args) != 5 || args[0] != "--confirmed-private-copy" || !pinIDPattern.MatchString(args[1]) || !pinIDPattern.MatchString(args[2]) || !filepath.IsAbs(args[3]) || filepath.Clean(args[3]) != args[3] || !pinIDPattern.MatchString(args[4]) {
		return errors.New("Commande de repin privée invalide")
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
	if err = s.prepareMemoryReplacementPin(ctx, client, args[1], args[2], args[3], args[4]); err != nil {
		return err
	}
	fmt.Println("Pin privé engagé et vérifié ; aucun worker démarré.")
	return nil
}
