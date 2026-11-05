package studio

// Qualification only: the caller must construct this coordinator explicitly.
// It is not installed in RunWorker and does not grant access to production media.
import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type sourcePinRequest struct {
	Key            string `json:"key"`
	Owner          string `json:"owner"`
	Project        string `json:"project"`
	Media          string `json:"media"`
	Generation     int64  `json:"generation"`
	ExpectedSHA256 string `json:"expected_sha256"`
}
type sourcePinReceipt struct {
	ID         string `json:"id"`
	Owner      string `json:"owner"`
	Project    string `json:"project"`
	Media      string `json:"media"`
	Generation int64  `json:"generation"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	State      string `json:"state,omitempty"`
}
type sourcePinOperation struct {
	sourcePinRequest
	Version           int64
	Job, Lease, State string
	Size              int64
	SHA256            string
}
type SourcePinCoordinator struct {
	Store  *Store
	Client *IsolatedClient
	// Qualification only: the broker must implement the versioned durable
	// close contract before this is enabled. It is never enabled by runtime config.
	SafeRetirement bool
}

var pinIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
var pinMediaPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,150}\.mp4$`)

func validPinRequest(r sourcePinRequest) bool {
	return pinIDPattern.MatchString(r.Key) && pinIDPattern.MatchString(r.Owner) && pinIDPattern.MatchString(r.Project) && pinMediaPattern.MatchString(r.Media) && r.Generation >= 0 && (r.ExpectedSHA256 == "" || validSHA(r.ExpectedSHA256))
}
func validPinReceipt(r sourcePinReceipt, req sourcePinRequest) bool {
	return (r.State == "" || r.State == "ready") && r.ID == req.Key && r.Owner == req.Owner && r.Project == req.Project && r.Media == req.Media && r.Generation == req.Generation && r.Size > 0 && r.Size <= MaxMediaBytes && validSHA(r.SHA256) && (req.ExpectedSHA256 == "" || r.SHA256 == req.ExpectedSHA256)
}

// BeginBackfill records the request, not an inferred hash. Existing matching
// identities may also be pinned, always with their expected hash.
func (c *SourcePinCoordinator) BeginBackfill(ctx context.Context, owner, project string) (string, error) {
	return c.begin(ctx, owner, project, nil)
}
func (c *SourcePinCoordinator) BeginDubbing(ctx context.Context, w DubbingWork) (string, error) {
	return c.begin(ctx, w.Owner, w.ProjectID, &w)
}
func (c *SourcePinCoordinator) begin(ctx context.Context, owner, project string, work *DubbingWork) (string, error) {
	if c == nil || c.Store == nil || c.Client == nil || !pinIDPattern.MatchString(owner) || !pinIDPattern.MatchString(project) {
		return "", errors.New("Courtier de source indisponible")
	}
	var key string
	_, err := c.Store.Mutate(ctx, owner, project, func(p *Project, tx pgx.Tx) error {
		if p.Media == "" || !pinMediaPattern.MatchString(p.Media) {
			return ErrConflict
		}
		if p.MediaIdentity != nil && !currentMediaIdentity(*p) {
			return ErrConflict
		}
		job, lease := "", ""
		if work != nil {
			if work.ID == "" || work.Owner != owner || work.ProjectID != project || work.Version != p.Version || work.Generation != p.Generation || work.Lease == "" {
				return ErrConflict
			}
			ok, err := lockPinJob(ctx, tx, work.ID, owner, project, work.Lease, work.Version, work.Generation)
			if err != nil {
				return err
			}
			if !ok {
				return ErrConflict
			}
			job, lease = work.ID, work.Lease
		}
		expected := ""
		if p.MediaIdentity != nil {
			expected = p.MediaIdentity.SHA256
		}
		request := sourcePinRequest{Key: id(), Owner: owner, Project: project, Media: p.Media, Generation: p.Generation, ExpectedSHA256: expected}
		if !validPinRequest(request) {
			return ErrConflict
		}
		_, err := tx.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,job_lease,expected_sha256,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'requested') ON CONFLICT DO NOTHING`, request.Key, owner, project, p.Media, p.Generation, p.Version, job, lease, expected)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT key FROM source_pin_operations WHERE owner_id=$1 AND project_id=$2 AND media=$3 AND generation=$4 AND job_id=$5 AND source_version=$6 AND state NOT IN ('aborted','retired')`, owner, project, p.Media, p.Generation, job, p.Version).Scan(&key)
		return err
	})
	return key, err
}

func scanPin(row pgx.Row) (sourcePinOperation, error) {
	var op sourcePinOperation
	err := row.Scan(&op.Key, &op.Owner, &op.Project, &op.Media, &op.Generation, &op.Version, &op.Job, &op.Lease, &op.ExpectedSHA256, &op.State, &op.Size, &op.SHA256)
	return op, err
}

const pinColumns = `key,owner_id,project_id,media,generation,source_version,job_id,job_lease,expected_sha256,state,size,sha256`

// Advance is restart-safe: intent precedes POST, DB binding precedes commit,
// and a definitive decision is persisted before calling commit, abort or retire.
// A session advisory lock serializes independent workers for this one key.
func (c *SourcePinCoordinator) Advance(ctx context.Context, key string) (string, error) {
	if c == nil || c.Store == nil || c.Client == nil || !pinIDPattern.MatchString(key) {
		return "", errors.New("Identifiant source invalide")
	}
	conn, err := c.Store.DB.Acquire(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended($1,91372624))`, key).Scan(&locked); err != nil || !locked {
		if err != nil {
			return "", err
		}
		return "", ErrConflict
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var ok bool
		if e := conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1,91372624))`, key).Scan(&ok); e != nil || !ok {
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	for steps := 0; steps < 5; steps++ {
		op, e := scanPin(conn.QueryRow(ctx, `SELECT `+pinColumns+` FROM source_pin_operations WHERE key=$1`, key))
		if e != nil {
			return "", e
		}
		if !validPinRequest(op.sourcePinRequest) {
			return "", errors.New("Intention source invalide")
		}
		switch op.State {
		case "requested":
			aborting, e := c.abortStaleRequest(ctx, conn, op)
			if e != nil {
				return op.State, e
			}
			if aborting {
				continue
			}
			var receipt sourcePinReceipt
			if e = c.Client.json(ctx, "POST", "/v1/pins", op.sourcePinRequest, &receipt); e != nil {
				return op.State, e
			}
			if !validPinReceipt(receipt, op.sourcePinRequest) {
				if _, e = conn.Exec(ctx, `UPDATE source_pin_operations SET state='abort_requested',updated_at=now() WHERE key=$1 AND state='requested'`, key); e != nil {
					return op.State, e
				}
				continue
			}
			if e = c.bind(ctx, conn, op, receipt); e != nil {
				return op.State, e
			}
		case "bound":
			if e = c.Client.json(ctx, "POST", "/v1/pins/"+key+"/commit", nil, nil); e != nil {
				return op.State, e
			}
			if _, e = conn.Exec(ctx, `UPDATE source_pin_operations SET state='committed',updated_at=now() WHERE key=$1 AND state='bound'`, key); e != nil {
				return op.State, e
			}
		case "abort_requested", "retire_requested":
			action, done := "abort", "aborted"
			if op.State == "retire_requested" {
				action, done = "retire", "retired"
			}
			if action == "abort" {
				e = c.abortPin(ctx, key)
			} else if c.SafeRetirement {
				e = c.retirePinSafely(ctx, key)
			} else {
				e = c.Client.json(ctx, "POST", "/v1/pins/"+key+"/"+action, nil, nil)
			}
			if e != nil {
				return op.State, e
			}
			if _, e = conn.Exec(ctx, `UPDATE source_pin_operations SET state=$2,updated_at=now() WHERE key=$1 AND state=$3`, key, done, op.State); e != nil {
				return op.State, e
			}
		case "committed":
			if op.Job == "" {
				if _, e = conn.Exec(ctx, `UPDATE source_pin_operations SET state='retire_requested',updated_at=now() WHERE key=$1 AND state='committed'`, key); e != nil {
					return op.State, e
				}
				continue
			}
			return op.State, nil
		case "aborted", "retired":
			return op.State, nil
		default:
			return op.State, errors.New("État source invalide")
		}
	}
	return "", errors.New("Réconciliation source incomplète")
}

// abortStaleRequest records a definitive abort before contacting the broker.
// A missing remote receipt is not evidence that creation cannot arrive later;
// only the broker's successful abort provides the required durable tombstone.
func (c *SourcePinCoordinator) abortStaleRequest(ctx context.Context, conn *pgxpool.Conn, op sourcePinOperation) (bool, error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT document FROM projects WHERE id=$1 AND owner_id=$2 FOR UPDATE`, op.Project, op.Owner).Scan(&raw)
	valid := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var p Project
	if valid && json.Unmarshal(raw, &p) != nil {
		return false, errors.New("Projet invalide")
	}
	if valid {
		valid = p.ID == op.Project && p.Media == op.Media && p.Generation == op.Generation && p.Version == op.Version
		if p.MediaIdentity != nil {
			valid = valid && currentMediaIdentity(p) && (op.ExpectedSHA256 == "" || p.MediaIdentity.SHA256 == op.ExpectedSHA256)
		} else if op.ExpectedSHA256 != "" {
			valid = false
		}
		if valid && op.Job != "" {
			valid, err = lockPinJob(ctx, tx, op.Job, op.Owner, op.Project, op.Lease, op.Version, op.Generation)
			if err != nil {
				return false, err
			}
		}
	}
	if !valid {
		tag, e := tx.Exec(ctx, `UPDATE source_pin_operations SET state='abort_requested',next_attempt_at=now(),updated_at=now() WHERE key=$1 AND state='requested'`, op.Key)
		if e != nil {
			return false, e
		}
		if tag.RowsAffected() != 1 {
			return false, ErrConflict
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	return !valid, nil
}

func (c *SourcePinCoordinator) bind(ctx context.Context, conn *pgxpool.Conn, op sourcePinOperation, receipt sourcePinReceipt) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT document FROM projects WHERE id=$1 AND owner_id=$2 FOR UPDATE`, op.Project, op.Owner).Scan(&raw)
	valid := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var p Project
	if valid && json.Unmarshal(raw, &p) != nil {
		return errors.New("Projet invalide")
	}
	if valid {
		valid = p.ID == op.Project && p.Media == op.Media && p.Generation == op.Generation && p.Version == op.Version
		if p.MediaIdentity != nil {
			valid = valid && currentMediaIdentity(p) && p.MediaIdentity.SHA256 == receipt.SHA256 && p.MediaIdentity.Size == receipt.Size
		}
		if op.Job != "" && valid {
			ok, e := lockPinJob(ctx, tx, op.Job, op.Owner, op.Project, op.Lease, op.Version, op.Generation)
			if e != nil {
				return e
			}
			valid = ok
		}
	}
	state := "abort_requested"
	if valid {
		p.MediaIdentity = &MediaIdentity{Name: op.Media, SHA256: receipt.SHA256, Size: receipt.Size, Generation: op.Generation}
		raw, err = json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE projects SET document=$1 WHERE id=$2 AND owner_id=$3`, raw, op.Project, op.Owner); err != nil {
			return err
		}
		state = "bound"
	}
	tag, err := tx.Exec(ctx, `UPDATE source_pin_operations SET state=$2,size=$3,sha256=$4,updated_at=now() WHERE key=$1 AND state='requested'`, op.Key, state, receipt.Size, receipt.SHA256)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

// ReconcilePending resumes only durable decisions; committed dubbing pins are
// retained until the consumer explicitly retires them.
func (c *SourcePinCoordinator) ReconcilePending(ctx context.Context) error {
	// Acknowledging a committed direct publication proves the isolated render
	// has finished using its pin. Cancelled or missing jobs are deliberately
	// excluded: their remote consumers need separate cancellation evidence.
	_, err := c.Store.DB.Exec(ctx, `UPDATE source_pin_operations pin SET state='retire_requested',updated_at=now()
		WHERE pin.state='committed' AND pin.job_id<>'' AND EXISTS (
		SELECT 1 FROM dubbing_jobs d JOIN dubbing_publications p ON p.dubbing_job_id=d.id
		WHERE d.id=pin.job_id AND d.owner_id=pin.owner_id AND d.project_id=pin.project_id
		AND d.state='succeeded' AND p.pin_id=pin.key AND p.owner_id=pin.owner_id
		AND p.project_id=pin.project_id AND p.state IN ('committed','delete_requested','deleted') AND p.acknowledged)`)
	if err != nil {
		return err
	}
	if c.SafeRetirement {
		// Persist the irreversible intent before contacting the broker. Its
		// versioned tombstone, not this query, fences in-flight remote creates.
		_, err = c.Store.DB.Exec(ctx, `UPDATE source_pin_operations pin SET state='retire_requested',next_attempt_at=now(),updated_at=now()
			WHERE pin.state='committed' AND pin.job_id<>'' AND NOT EXISTS (
			SELECT 1 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id
			WHERE d.id=pin.job_id AND d.owner_id=pin.owner_id AND d.project_id=pin.project_id
			AND d.state IN ('queued','running') AND d.source_version=(p.document->>'version')::bigint
			AND d.generation=(p.document->>'generation')::bigint)`)
		if err != nil {
			return err
		}
	}
	rows, err := c.Store.DB.Query(ctx, `SELECT key FROM source_pin_operations WHERE next_attempt_at<=now() AND (state IN ('requested','bound','abort_requested','retire_requested') OR (state='committed' AND job_id='')) ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			break
		}
		keys = append(keys, key)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	var failures []error
	for _, key := range keys {
		if _, err = c.Advance(ctx, key); err != nil && !errors.Is(err, ErrConflict) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, updateErr := c.Store.DB.Exec(ctx, `UPDATE source_pin_operations SET attempts=attempts+1,next_attempt_at=now()+interval '30 seconds',updated_at=now() WHERE key=$1 AND state NOT IN ('aborted','retired')`, key)
			if !errors.Is(err, errSafePinRetirementPending) {
				failures = append(failures, err)
			}
			if updateErr != nil {
				failures = append(failures, updateErr)
			}
		}
	}
	return errors.Join(failures...)
}

// RequestRetirement is called only after the consuming renderer has stopped;
// canceling a job alone does not prove its remote container is no longer reading.
func (c *SourcePinCoordinator) RequestRetirement(ctx context.Context, key string) error {
	if c == nil || c.Store == nil || !pinIDPattern.MatchString(key) {
		return errors.New("Identifiant source invalide")
	}
	tag, err := c.Store.DB.Exec(ctx, `UPDATE source_pin_operations SET state='retire_requested',updated_at=now() WHERE key=$1 AND state='committed'`, key)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// PinnedDubbingRenderer consumes only the opaque ID; the broker must resolve
// and mount it. No implementation of that long-video broker profile is yet
// installed, so this wrapper is opt-in and cannot enable production dubbing.
type PinnedDubbingRenderer interface {
	PreparePinned(context.Context, DubbingWork, string) (PreparedDubbingUnit, error)
}
type PinnedDubbingExecutor struct {
	Pins     *SourcePinCoordinator
	Renderer PinnedDubbingRenderer
}

func (e PinnedDubbingExecutor) Prepare(ctx context.Context, work DubbingWork) (PreparedDubbingUnit, error) {
	if e.Pins == nil || e.Renderer == nil {
		return nil, errors.New("Rendu source épinglée indisponible")
	}
	key, err := e.Pins.BeginDubbing(ctx, work)
	if err != nil {
		return nil, err
	}
	state, err := e.Pins.Advance(ctx, key)
	if err != nil {
		return nil, err
	}
	if state != "committed" {
		return nil, ErrConflict
	}
	if !e.Pins.Store.HeartbeatDubbing(ctx, work) {
		return nil, errDubbingLeaseLost
	}
	var matches bool
	err = e.Pins.Store.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM source_pin_operations o JOIN projects p ON p.id=o.project_id AND p.owner_id=o.owner_id WHERE o.key=$1 AND o.state='committed' AND o.job_id=$2 AND o.owner_id=$3 AND o.project_id=$4 AND o.source_version=$5 AND o.generation=$6 AND p.document->>'media'=o.media AND p.document->'media_identity'->>'sha256'=o.sha256 AND (p.document->'media_identity'->>'size')::bigint=o.size AND (p.document->'media_identity'->>'generation')::bigint=o.generation)`, key, work.ID, work.Owner, work.ProjectID, work.Version, work.Generation).Scan(&matches)
	if err != nil || !matches {
		return nil, ErrConflict
	}
	unit, err := e.Renderer.PreparePinned(ctx, work, key)
	if err != nil || unit == nil {
		return unit, err
	}
	return pinnedDubbingUnit{PreparedDubbingUnit: unit, key: key}, nil
}

type pinnedDubbingUnit struct {
	PreparedDubbingUnit
	key string
}

func (u pinnedDubbingUnit) Checkpoint() DubbingCheckpoint {
	c := u.PreparedDubbingUnit.Checkpoint()
	c.SourcePinID = u.key
	return c
}

// Preserve direct publication through the pin wrapper. The underlying unit
// must implement the fenced commit; a short-render unit cannot be promoted.
func (u pinnedDubbingUnit) CommitDirect(ctx context.Context, w DubbingWork) error {
	publisher, ok := u.PreparedDubbingUnit.(interface {
		CommitDirect(context.Context, DubbingWork) error
	})
	if !ok {
		return ErrConflict
	}
	return publisher.CommitDirect(ctx, w)
}

// Preserve the private artifact interface through the pin wrapper; publication
// still checks its digest and the queue transaction still fences visibility.
func (u pinnedDubbingUnit) ArtifactPath() string {
	if artifact, ok := u.PreparedDubbingUnit.(interface{ ArtifactPath() string }); ok {
		return artifact.ArtifactPath()
	}
	return ""
}

// Lock the job row while deciding: cancellation changes it without taking the
// project row lock and must not race the identity transaction.
func lockPinJob(ctx context.Context, tx pgx.Tx, job, owner, project, lease string, version, generation int64) (bool, error) {
	var valid bool
	err := tx.QueryRow(ctx, `SELECT state='running' AND lease=$4 AND lease_until>now() AND source_version=$5 AND generation=$6 FROM dubbing_jobs WHERE id=$1 AND owner_id=$2 AND project_id=$3 FOR UPDATE`, job, owner, project, lease, version, generation).Scan(&valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return valid, err
}

// RequestAbort persists cancellation before contacting the broker. It refuses
// concurrent Advance calls; after binding, recovery must commit and retire.
func (c *SourcePinCoordinator) RequestAbort(ctx context.Context, key string) error {
	if c == nil || c.Store == nil || !pinIDPattern.MatchString(key) {
		return errors.New("Identifiant source invalide")
	}
	conn, err := c.Store.DB.Acquire(ctx)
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
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var ok bool
		if err := conn.QueryRow(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended($1,91372624))`, key).Scan(&ok); err != nil || !ok {
			_ = conn.Conn().Close(unlockCtx)
		}
	}()
	tag, err := conn.Exec(ctx, `UPDATE source_pin_operations SET state='abort_requested',next_attempt_at=now(),updated_at=now() WHERE key=$1 AND state='requested'`, key)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}

// A 202/204 or a network failure is not the contract's confirmation. Keep the
// persisted abort intent until the broker replies HTTP 200 to the same key.
func (c *SourcePinCoordinator) abortPin(ctx context.Context, key string) error {
	resp, err := c.Client.do(ctx, "POST", "/v1/pins/"+key+"/abort", nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errors.New("Annulation de source non confirmée")
	}
	return nil
}

var errSafePinRetirementPending = errors.New("Retrait durable de source en cours")

// retirePinSafely is an uninstalled candidate protocol. A 202, a missing
// receipt, a malformed response, or a network failure never proves quiescence.
func (c *SourcePinCoordinator) retirePinSafely(ctx context.Context, key string) error {
	if !pinIDPattern.MatchString(key) {
		return errors.New("Identifiant source invalide")
	}
	resp, err := c.Client.do(ctx, "POST", "/v1/pins/"+key+"/retire-safe-v1", nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 202 {
		return errSafePinRetirementPending
	}
	if resp.StatusCode != 200 {
		return errors.New("Retrait durable de source non confirmé")
	}
	var receipt struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 4097))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&receipt); err != nil || receipt.ID != key || receipt.State != "retired" {
		return errors.New("Reçu de retrait source invalide")
	}
	if err = dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("Reçu de retrait source invalide")
	}
	return nil
}
