package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"syscall"

	"github.com/jackc/pgx/v5"
)

// Current qualified broker profiles accept at most 768 MiB of final voice.
const maxHandoffFLAC = int64(768 << 20)

type audioHandoffReceipt struct {
	JobID          string `json:"job_id"`
	Name           string `json:"name"`
	Size           int64  `json:"size"`
	SHA256         string `json:"sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Samples        int64  `json:"samples"`
}

func (c *IsolatedClient) audioHandoff(ctx context.Context, remote string, create bool, want inputFingerprint, manifest string, samples int64) (audioHandoffReceipt, error) {
	var receipt audioHandoffReceipt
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
	if (receipt.JobID != "" && receipt.JobID != remote) || (receipt.Name != "" && receipt.Name != remote+".flac") || receipt.Size != want.Size || receipt.SHA256 != want.SHA256 || receipt.ManifestSHA256 != manifest || receipt.Samples != samples || want.Size <= 0 || want.Size > maxHandoffFLAC || !validSHA(want.SHA256) || !validSHA(manifest) || samples <= 0 || samples > maxDubbingOutputSamples {
		return audioHandoffReceipt{}, ErrConflict
	}
	return receipt, nil
}

// root is a separately administered RO mount. The broker must guarantee the
// inode is sealed: a matching hash alone does not establish immutability.
func verifyAudioHandoff(root, remote string, want inputFingerprint) (string, error) {
	if root == "" || !safeID.MatchString(remote) || want.Size <= 0 || want.Size > maxHandoffFLAC || !validSHA(want.SHA256) {
		return "", ErrConflict
	}
	dir, err := os.Open(root)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	fd, err := syscall.Openat(int(dir.Fd()), remote+".flac", syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), "audio-handoff")
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Size() != want.Size {
		return "", ErrConflict
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, want.Size+1))
	if err != nil || n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA256 {
		return "", ErrConflict
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return "", ErrConflict
	}
	return remote + ".flac", nil
}

type audioHandoffIntent struct {
	Key, Remote, Pin, Manifest string
	Samples                    int64
	Output                     inputFingerprint
}

func (s *Store) prepareAudioHandoff(ctx context.Context, w DubbingWork, in audioHandoffIntent) error {
	if !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" || !safeID.MatchString(in.Key) || !safeID.MatchString(in.Remote) || !pinIDPattern.MatchString(in.Pin) || !validSHA(in.Manifest) || !validSHA(in.Output.SHA256) || in.Output.Size <= 0 || in.Output.Size > maxHandoffFLAC || in.Samples <= 0 || in.Samples > maxDubbingOutputSamples {
		return ErrConflict
	}
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		var match bool
		e = tx.QueryRow(ctx, `SELECT state='committed' AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND source_version=$5 AND generation=$6 AND sha256=$7 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, in.Pin, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, p.MediaIdentity.SHA256).Scan(&match)
		if e != nil || !match {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_audio_handoffs(operation_key,job_id,owner_id,project_id,source_version,generation,pin_id,remote_id,manifest_sha256,samples,output_size,output_sha256,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'pending') ON CONFLICT DO NOTHING`, in.Key, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, in.Pin, in.Remote, in.Manifest, in.Samples, in.Output.Size, in.Output.SHA256)
		if e != nil {
			return e
		}
		e = tx.QueryRow(ctx, `SELECT job_id=$2 AND owner_id=$3 AND project_id=$4 AND source_version=$5 AND generation=$6 AND pin_id=$7 AND remote_id=$8 AND manifest_sha256=$9 AND samples=$10 AND output_size=$11 AND output_sha256=$12 AND state IN ('pending','committed') FROM dubbing_audio_handoffs WHERE operation_key=$1`, in.Key, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, in.Pin, in.Remote, in.Manifest, in.Samples, in.Output.Size, in.Output.SHA256).Scan(&match)
		if e != nil || !match {
			return ErrConflict
		}
		return nil
	})
	return err
}

func (s *Store) commitAudioHandoff(ctx context.Context, w DubbingWork, in audioHandoffIntent) error {
	if !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" {
		return ErrConflict
	}
	_, err := s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		var match bool
		e = tx.QueryRow(ctx, `SELECT state='committed' AND job_id=$2 AND sha256=$3 FROM source_pin_operations WHERE key=$1 FOR UPDATE`, in.Pin, w.ID, p.MediaIdentity.SHA256).Scan(&match)
		if e != nil || !match {
			return ErrConflict
		}
		tag, e := tx.Exec(ctx, `UPDATE dubbing_audio_handoffs SET state='committed',updated_at=clock_timestamp() WHERE operation_key=$1 AND job_id=$2 AND remote_id=$3 AND manifest_sha256=$4 AND output_sha256=$5 AND output_size=$6 AND samples=$7 AND state IN ('pending','committed')`, in.Key, w.ID, in.Remote, in.Manifest, in.Output.SHA256, in.Output.Size, in.Samples)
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

// ACK is safe after the fenced commit; the handoff remains available until an
// explicit cleanup. GET and content verification are repeated after a crash.
func (b *brokerComposeAudio) ackAudioHandoff(ctx context.Context, in audioHandoffIntent, root string) (string, error) {
	var committed bool
	err := b.Store.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dubbing_audio_handoffs WHERE operation_key=$1 AND remote_id=$2 AND pin_id=$3 AND manifest_sha256=$4 AND samples=$5 AND output_size=$6 AND output_sha256=$7 AND state IN ('committed','delete_requested'))`, in.Key, in.Remote, in.Pin, in.Manifest, in.Samples, in.Output.Size, in.Output.SHA256).Scan(&committed)
	if err != nil {
		return "", err
	}
	if !committed {
		return "", ErrConflict
	}
	if _, err := b.Client.audioHandoff(ctx, in.Remote, false, in.Output, in.Manifest, in.Samples); err != nil {
		return "", err
	}
	name, err := verifyAudioHandoff(root, in.Remote, in.Output)
	if err != nil {
		return "", err
	}
	op, err := b.Client.status(ctx, in.Remote)
	if err != nil {
		return "", err
	}
	if op.State == "succeeded" {
		if err = b.Client.action(ctx, in.Remote, "ack"); err != nil {
			return "", err
		}
	} else if op.State != "acknowledged" {
		return "", errors.New("État audio distant invalide")
	}
	tag, err := b.Store.DB.Exec(ctx, `UPDATE dubbing_audio_handoffs SET acknowledged=true,updated_at=clock_timestamp() WHERE operation_key=$1 AND remote_id=$2 AND state IN ('committed','delete_requested')`, in.Key, in.Remote)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", ErrConflict
	}
	return name, nil
}

func (b *brokerComposeAudio) reconcileAudioHandoffAcks(ctx context.Context) error {
	if b == nil || b.Store == nil || b.Client == nil || b.AudioDeliveryRoot == "" {
		return ErrConflict
	}
	rows, err := b.Store.DB.Query(ctx, `SELECT operation_key,remote_id,pin_id,manifest_sha256,samples,output_size,output_sha256 FROM dubbing_audio_handoffs WHERE state IN ('committed','delete_requested') AND NOT acknowledged ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	var pending []audioHandoffIntent
	for rows.Next() {
		var x audioHandoffIntent
		if err = rows.Scan(&x.Key, &x.Remote, &x.Pin, &x.Manifest, &x.Samples, &x.Output.Size, &x.Output.SHA256); err != nil {
			break
		}
		pending = append(pending, x)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range pending {
		if _, err = b.ackAudioHandoff(ctx, x, b.AudioDeliveryRoot); err != nil {
			return err
		}
	}
	return nil
}

// Persist cleanup decisions before contacting the broker. Orphaned records
// deliberately survive project deletion. No broker endpoint is inferred here.
func (s *Store) scheduleObsoleteAudioHandoffs(ctx context.Context) error {
	_, err := s.DB.Exec(ctx, `UPDATE dubbing_audio_handoffs h SET state=CASE WHEN h.state='pending' THEN 'abort_requested' ELSE 'delete_requested' END,updated_at=clock_timestamp()
	WHERE h.state IN ('pending','committed') AND NOT EXISTS (
	 SELECT 1 FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id
	 WHERE d.id=h.job_id AND d.owner_id=h.owner_id AND d.project_id=h.project_id
	 AND d.state IN ('queued','running') AND (p.document->>'version')::bigint=h.source_version
	 AND (p.document->>'generation')::bigint=h.generation)`)
	return err
}

// A durable cancellation is recorded before the request. The broker's
// tombstone makes a repeated request safe, including after a lost response.
// ACK is a separate step, after persisting the tombstone locally: a broker
// may refuse further cancellations once ACK has been sent.
func (b *brokerComposeAudio) reconcileAudioHandoffAborts(ctx context.Context) error {
	if b == nil || b.Store == nil || b.Client == nil {
		return ErrConflict
	}
	rows, err := b.Store.DB.Query(ctx, `SELECT operation_key,remote_id,state FROM dubbing_audio_handoffs WHERE state='abort_requested' OR (state='aborted' AND NOT acknowledged) ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct{ key, remote, state string }
	var pending []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.key, &x.remote, &x.state); err != nil {
			break
		}
		pending = append(pending, x)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range pending {
		var e error
		if x.state == "abort_requested" {
			if e = b.Client.confirmedHandoffAction(ctx, x.remote, "POST", "/handoff/cancel"); e != nil {
				return e
			}
			if _, e = b.Store.DB.Exec(ctx, `UPDATE dubbing_audio_handoffs SET state='aborted',updated_at=clock_timestamp() WHERE operation_key=$1 AND remote_id=$2 AND state='abort_requested'`, x.key, x.remote); e != nil {
				return e
			}
		}
		op, e := b.Client.status(ctx, x.remote)
		if e != nil {
			return e
		}
		if op.State == "succeeded" {
			if e = b.Client.action(ctx, x.remote, "ack"); e != nil {
				return e
			}
		} else if op.State != "acknowledged" {
			return errors.New("État audio annulé distant non qualifié")
		}
		if _, e = b.Store.DB.Exec(ctx, `UPDATE dubbing_audio_handoffs SET acknowledged=true,updated_at=clock_timestamp() WHERE operation_key=$1 AND remote_id=$2 AND state='aborted'`, x.key, x.remote); e != nil {
			return e
		}
	}
	return nil
}

func (b *brokerComposeAudio) reconcileAudioHandoffDeletes(ctx context.Context) error {
	if b == nil || b.Store == nil || b.Client == nil {
		return ErrConflict
	}
	rows, err := b.Store.DB.Query(ctx, `SELECT operation_key,remote_id FROM dubbing_audio_handoffs WHERE state='delete_requested' AND acknowledged ORDER BY updated_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct{ key, remote string }
	var pending []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.key, &x.remote); err != nil {
			break
		}
		pending = append(pending, x)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range pending {
		if e := b.Client.confirmedHandoffAction(ctx, x.remote, "DELETE", "/handoff"); e != nil {
			return e
		}
		if _, e := b.Store.DB.Exec(ctx, `UPDATE dubbing_audio_handoffs SET state='deleted',updated_at=clock_timestamp() WHERE operation_key=$1 AND remote_id=$2 AND state='delete_requested' AND acknowledged`, x.key, x.remote); e != nil {
			return e
		}
	}
	return nil
}
