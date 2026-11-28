package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5"
)

// This only prepares a durable intention on the qualification database. It
// never renames media, calls a broker, changes a job to succeeded, or exposes a
// file. A separately reviewed publication service must implement those steps.
type directPublicationIntent struct {
	ID           string
	RenderKey    string
	RemoteJobID  string
	PinID        string
	Manifest     []byte
	Voice        inputFingerprint
	Subtitles    inputFingerprint
	Output       inputFingerprint
	OutputMS     int64
	OutputFrames int64
}

// commitDirectPublication is an inactive candidate. Call only after the
// authenticated broker's handoff receipt has been independently checked and
// the administrator has qualified the immutable read-only quarantine mount.
// No broker ACK is sent here: it is legal only after this transaction commits.
func (s *Store) commitDirectPublication(ctx context.Context, w DubbingWork, in directPublicationIntent, quarantine string, elapsed time.Duration) error {
	if elapsed < 0 {
		return ErrConflict
	}
	if err := verifyQuarantinedRender(quarantine, in.RemoteJobID, in.Output); err != nil {
		return err
	}
	leaseDigest := sha256.Sum256([]byte(w.Lease))
	leaseSHA := hex.EncodeToString(leaseDigest[:])
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) {
			return ErrConflict
		}
		// A lost commit response must not trigger a second render or ACK based on
		// an unrelated publication. Recheck the complete identity and job state.
		var committed bool
		e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_publications u JOIN dubbing_jobs d ON d.id=u.dubbing_job_id WHERE u.id=$1 AND u.owner_id=$2 AND u.project_id=$3 AND u.dubbing_job_id=$4 AND u.source_version=$5 AND u.generation=$6 AND u.lease_hash=$7 AND u.pin_id=$8 AND u.source_sha256=$9 AND u.remote_job_id=$10 AND u.output_sha256=$11 AND u.output_size=$12 AND u.state='committed' AND d.state='succeeded')`, in.ID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, leaseSHA, in.PinID, p.MediaIdentity.SHA256, in.RemoteJobID, in.Output.SHA256, in.Output.Size).Scan(&committed)
		if e != nil {
			return e
		}
		if committed {
			return nil
		}
		var valid bool
		e = tx.QueryRow(ctx, `SELECT state='running' AND recipe=$5 AND lease=$4 AND lease_until>clock_timestamp() AND source_version=$6 AND generation=$7 FROM dubbing_jobs WHERE id=$1 AND owner_id=$2 AND project_id=$3 FOR UPDATE`, w.ID, w.Owner, w.ProjectID, w.Lease, w.Recipe, w.Version, w.Generation).Scan(&valid)
		if e != nil || !valid {
			return ErrConflict
		}
		var pinOK bool
		e = tx.QueryRow(ctx, `SELECT state='committed' AND owner_id=$2 AND project_id=$3 AND job_id=$4 AND source_version=$5 AND generation=$6 AND media=$7 AND sha256=$8 AND size=$9 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, in.PinID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, p.Media, p.MediaIdentity.SHA256, p.MediaIdentity.Size).Scan(&pinOK)
		if e != nil || !pinOK {
			return ErrConflict
		}
		var intentOK bool
		e = tx.QueryRow(ctx, `SELECT state='prepared' AND owner_id=$2 AND project_id=$3 AND dubbing_job_id=$4 AND source_version=$5 AND generation=$6 AND lease_hash=$7 AND pin_id=$8 AND source_sha256=$9 AND remote_job_id=$10 AND output_sha256=$11 AND output_size=$12 FROM dubbing_publications WHERE id=$1 FOR UPDATE`, in.ID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, leaseSHA, in.PinID, p.MediaIdentity.SHA256, in.RemoteJobID, in.Output.SHA256, in.Output.Size).Scan(&intentOK)
		if e != nil || !intentOK {
			return ErrConflict
		}
		checkpoint, e := json.Marshal(DubbingCheckpoint{ArtifactSHA256: in.Output.SHA256, SourcePinID: in.PinID, RemoteID: in.RemoteJobID})
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,$2,'assemble',$3,$4,0,0,$5)`, w.ID, w.Ordinal, checkpoint, elapsed.Milliseconds(), p.Duration)
		if e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `UPDATE dubbing_jobs SET state='succeeded',lease='',lease_until=NULL,updated_at=clock_timestamp() WHERE id=$1 AND state='running' AND lease=$2 AND lease_until>clock_timestamp()`, w.ID, w.Lease)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		tag, e = tx.Exec(ctx, `UPDATE dubbing_publications SET state='committed',published_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1 AND state='prepared'`, in.ID)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		return nil
	})
	return err
}

func (s *Store) prepareDirectPublication(ctx context.Context, w DubbingWork, in directPublicationIntent) error {
	if s == nil || s.DB == nil || !pinIDPattern.MatchString(in.ID) || !pinIDPattern.MatchString(in.PinID) || !safeID.MatchString(in.RemoteJobID) || !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" || len(w.Paragraphs) < 1 || w.Ordinal != len(w.Paragraphs) || !validSHA(in.Output.SHA256) || in.Output.Size <= 0 || in.Output.Size > 8<<30 || in.OutputMS <= 0 || in.OutputFrames <= 0 {
		return errors.New("Intention de publication invalide")
	}
	key, err := dubbingOperationKey(w)
	if err != nil || key != in.RenderKey {
		return ErrConflict
	}
	manifestDigest := sha256.Sum256(in.Manifest)
	manifestSHA := hex.EncodeToString(manifestDigest[:])
	leaseDigest := sha256.Sum256([]byte(w.Lease))
	leaseSHA := hex.EncodeToString(leaseDigest[:])
	_, err = s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil {
			return e
		}
		if !valid {
			return ErrConflict
		}
		var pinOK bool
		e = tx.QueryRow(ctx, `SELECT state='committed' AND owner_id=$2 AND project_id=$3 AND job_id=$4 AND source_version=$5 AND generation=$6 AND media=$7 AND sha256=$8 AND size=$9 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, in.PinID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, p.Media, p.MediaIdentity.SHA256, p.MediaIdentity.Size).Scan(&pinOK)
		if e != nil || !pinOK {
			return ErrConflict
		}
		var complete bool
		e = tx.QueryRow(ctx, `SELECT recipe=$2 AND (SELECT count(*) FROM dubbing_units u WHERE u.job_id=d.id AND u.phase='synthesize' AND u.ordinal>=0 AND u.ordinal<$3)=$3 AND (SELECT count(*) FROM dubbing_units u WHERE u.job_id=d.id AND u.phase='align' AND u.ordinal>=0 AND u.ordinal<$3)=$3 FROM dubbing_jobs d WHERE id=$1`, w.ID, w.Recipe, len(w.Paragraphs)).Scan(&complete)
		if e != nil || !complete {
			return ErrConflict
		}
		var renderOK bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_operations WHERE key=$1 AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND phase='assemble' AND profile=$5 AND remote_id=$6 AND NOT retired)`, in.RenderKey, w.ID, w.Owner, w.ProjectID, directProfileForRecipe(w.Recipe), in.RemoteJobID).Scan(&renderOK)
		if e != nil || !renderOK {
			return ErrConflict
		}
		effective, e := effectiveDirectProject(ctx, tx, w, *p, in.PinID)
		if e != nil {
			return e
		}
		manifest, e := validateDirectManifest(in.Manifest, effective, in.Voice, in.Subtitles)
		if e != nil {
			return e
		}
		fps, ok := new(big.Rat).SetString(manifest.FPS)
		if !ok {
			return ErrConflict
		}
		duration := new(big.Rat).Mul(fps, big.NewRat(manifest.OutputMS, 1000))
		frames, _ := duration.Float64()
		if manifest.OutputMS != in.OutputMS || int64(math.RoundToEven(frames)) != in.OutputFrames {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_publications(id,render_key,remote_job_id,owner_id,project_id,dubbing_job_id,source_version,generation,lease_hash,pin_id,source_sha256,voice_sha256,voice_size,subtitles_sha256,subtitles_size,manifest_sha256,manifest,output_sha256,output_size,output_ms,output_frames,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,'prepared') ON CONFLICT DO NOTHING`, in.ID, in.RenderKey, in.RemoteJobID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, leaseSHA, in.PinID, p.MediaIdentity.SHA256, in.Voice.SHA256, in.Voice.Size, in.Subtitles.SHA256, in.Subtitles.Size, manifestSHA, in.Manifest, in.Output.SHA256, in.Output.Size, in.OutputMS, in.OutputFrames)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT state='prepared' AND render_key=$2 AND remote_job_id=$3 AND owner_id=$4 AND project_id=$5 AND dubbing_job_id=$6 AND source_version=$7 AND generation=$8 AND lease_hash=$9 AND pin_id=$10 AND source_sha256=$11 AND voice_sha256=$12 AND voice_size=$13 AND subtitles_sha256=$14 AND subtitles_size=$15 AND manifest_sha256=$16 AND manifest=$17 AND output_sha256=$18 AND output_size=$19 AND output_ms=$20 AND output_frames=$21 FROM dubbing_publications WHERE id=$1`, in.ID, in.RenderKey, in.RemoteJobID, w.Owner, w.ProjectID, w.ID, w.Version, w.Generation, leaseSHA, in.PinID, p.MediaIdentity.SHA256, in.Voice.SHA256, in.Voice.Size, in.Subtitles.SHA256, in.Subtitles.Size, manifestSHA, in.Manifest, in.Output.SHA256, in.Output.Size, in.OutputMS, in.OutputFrames).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	return err
}
