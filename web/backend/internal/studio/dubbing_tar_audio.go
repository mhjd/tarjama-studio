package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

const tarAudioProfile = "tarjama-onepass-tar-test-v1"

// Short qualification cap until durable off-host spool and reservation are
// provisioned. The remote profile's configured limit is not an app disk grant.
const tarQualificationOutput = int64(16 << 20)

// prepareTarAudio is opt-in test infrastructure, not a public worker. Its
// inputs are generated from checked project checkpoints and the verified pin.
func (b *brokerComposeAudio) prepareTarAudio(ctx context.Context, plan variableAudioManifest, files map[string]string) (string, inputFingerprint, error) {
	var empty inputFingerprint
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" {
		return "", empty, ErrConflict
	}
	base, err := b.Store.preparePinnedDirectRequest(ctx, b.Work, b.PinID)
	if err != nil {
		return "", empty, err
	}
	raw, err := json.Marshal(plan)
	if err != nil || len(raw) > 256<<10 {
		return "", empty, ErrConflict
	}
	tarFP, err := streamDubbingPartsTar(ctx, io.Discard, plan, files)
	if err != nil {
		return "", empty, err
	}
	sum := sha256.Sum256(raw)
	manifestSHA := hex.EncodeToString(sum[:])
	inputs := map[string]inputFingerprint{"manifest.json": {Size: int64(len(raw)), SHA256: manifestSHA}, "parts.tar": tarFP}
	h := sha256.Sum256([]byte("onepass-tar-v1/" + base.Key + "/" + b.PinID + "/" + manifestSHA + "/" + tarFP.SHA256))
	key := "onepass-tar-" + hex.EncodeToString(h[:])
	req := operationRequest{Key: key, Profile: tarAudioProfile, Params: map[string]string{}}
	definition, err := json.Marshal(struct {
		Request  operationRequest `json:"request"`
		Manifest []byte           `json:"manifest"`
		Tar      inputFingerprint `json:"tar"`
	}{req, raw, tarFP})
	if err != nil {
		return "", empty, err
	}
	_, err = b.Store.Mutate(ctx, b.Work.Owner, b.Work.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != b.Work.Version || p.Generation != b.Work.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, b.Work.ID, b.Work.Owner, b.Work.ProjectID, b.Work.Lease, b.Work.Version, b.Work.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		if _, e = tx.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, key, b.Work.ID, definition); e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT job_id=$2 AND definition=$3 FROM dubbing_direct_submissions WHERE operation_key=$1`, key, b.Work.ID, definition).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return "", empty, err
	}
	dir := filepath.Join(b.Root, key)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", empty, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return "", empty, err
	}
	defer lock.Close()
	if err = b.Store.recordDubbingOperation(ctx, b.Work, key, tarAudioProfile); err != nil {
		return "", empty, err
	}
	if b.AudioDeliveryRoot != "" {
		var prior audioHandoffIntent
		var state string
		err = b.Store.DB.QueryRow(ctx, `SELECT remote_id,pin_id,manifest_sha256,samples,output_size,output_sha256,state FROM dubbing_audio_handoffs WHERE operation_key=$1 AND job_id=$2`, key, b.Work.ID).Scan(&prior.Remote, &prior.Pin, &prior.Manifest, &prior.Samples, &prior.Output.Size, &prior.Output.SHA256, &state)
		if err == nil && state == "committed" {
			prior.Key = key
			if prior.Pin != b.PinID || prior.Manifest != manifestSHA || prior.Samples != plan.OutputSamples {
				return "", empty, ErrConflict
			}
			name, e := b.ackAudioHandoff(ctx, prior, b.AudioDeliveryRoot)
			if e != nil {
				return "", empty, fmt.Errorf("%w: %v", errDubbingAckPending, e)
			}
			if !b.Store.HeartbeatDubbing(ctx, b.Work) {
				return "", empty, errDubbingLeaseLost
			}
			return filepath.Join(b.AudioDeliveryRoot, name), prior.Output, nil
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", empty, err
		} else if err == nil && state != "pending" {
			return "", empty, ErrConflict
		}
	}
	final := filepath.Join(dir, "voice.flac")
	resultPath := filepath.Join(dir, "result.json")
	var remote string
	var want inputFingerprint
	var ack bool
	err = b.Store.DB.QueryRow(ctx, `SELECT remote_id,output_size,output_sha256,acknowledged FROM dubbing_composed_audio_checkpoints WHERE operation_key=$1 AND job_id=$2 AND pin_id=$3 AND manifest_sha256=$4`, key, b.Work.ID, b.PinID, manifestSHA).Scan(&remote, &want.Size, &want.SHA256, &ack)
	if err == nil {
		got, e := fingerprint(final, tarQualificationOutput)
		if e != nil || got != want {
			return "", empty, errors.New("Checkpoint audio TAR perdu ou modifié")
		}
		if e = validateOnepassResultFile(resultPath, manifestSHA, plan.OutputSamples, want); e != nil {
			return "", empty, e
		}
		if !ack {
			if e = b.ack(ctx, key, remote, final, want); e != nil {
				return "", empty, fmt.Errorf("%w: %v", errDubbingAckPending, e)
			}
		}
		return final, want, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", empty, err
	}
	op, err := b.Client.create(ctx, req)
	if err != nil {
		return "", empty, err
	}
	if err = b.Store.recordDubbingRemote(ctx, b.Work, key, op.ID); err != nil {
		return "", empty, err
	}
	api, err := operationPath(op.ID)
	if err != nil {
		return "", empty, err
	}
	poll := b.Poll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	var state dubbingRemote
	for {
		if err = b.Client.json(ctx, "GET", api, nil, &state); err != nil {
			return "", empty, err
		}
		if state.ID != op.ID {
			return "", empty, ErrConflict
		}
		for name, fp := range state.Inputs {
			if expected, ok := inputs[name]; !ok || expected != fp {
				return "", empty, ErrConflict
			}
		}
		if state.State == "staging" {
			if _, ok := state.Inputs["manifest.json"]; !ok {
				resp, e := b.Client.do(ctx, "PUT", api+"/inputs/manifest.json", bytes.NewReader(raw), int64(len(raw)), map[string]string{"X-Content-SHA256": manifestSHA, "Content-Type": "application/json"})
				if e != nil {
					return "", empty, e
				}
				resp.Body.Close()
			}
			if _, ok := state.Inputs["parts.tar"]; !ok {
				if err = b.Client.uploadDubbingPartsTar(ctx, op.ID, plan, files, tarFP); err != nil {
					return "", empty, err
				}
			}
			if !b.Store.HeartbeatDubbing(ctx, b.Work) {
				return "", empty, errDubbingLeaseLost
			}
			if err = b.Client.action(ctx, op.ID, "start"); err != nil {
				return "", empty, err
			}
		} else if state.State == "succeeded" {
			if currentInputsMismatch(inputs, state.Inputs) {
				return "", empty, ErrConflict
			}
			break
		} else if !dubbingRemotePending(state.State) {
			return "", empty, errors.New("Assemblage TAR interrompu")
		}
		select {
		case <-ctx.Done():
			return "", empty, ctx.Err()
		case <-time.After(poll):
		}
	}
	want = state.Outputs["voice.flac"]
	meta := state.Outputs["result.json"]
	limit := tarQualificationOutput
	if b.AudioDeliveryRoot != "" {
		limit = maxHandoffFLAC
	}
	if want.Size <= 0 || want.Size > limit || !validSHA(want.SHA256) || meta.Size <= 0 || meta.Size > 2048 || !validSHA(meta.SHA256) {
		return "", empty, ErrConflict
	}
	if b.AudioDeliveryRoot != "" {
		intent := audioHandoffIntent{Key: key, Remote: op.ID, Pin: b.PinID, Manifest: manifestSHA, Samples: plan.OutputSamples, Output: want}
		if err = b.Store.prepareAudioHandoff(ctx, b.Work, intent); err != nil {
			return "", empty, err
		}
		if _, err = b.Client.audioHandoff(ctx, op.ID, true, want, manifestSHA, plan.OutputSamples); err != nil {
			return "", empty, err
		}
		if _, err = verifyAudioHandoff(b.AudioDeliveryRoot, op.ID, want); err != nil {
			return "", empty, err
		}
		if err = b.Store.commitAudioHandoff(ctx, b.Work, intent); err != nil {
			return "", empty, err
		}
		name, e := b.ackAudioHandoff(ctx, intent, b.AudioDeliveryRoot)
		if e != nil {
			return "", empty, fmt.Errorf("%w: %v", errDubbingAckPending, e)
		}
		if !b.Store.HeartbeatDubbing(ctx, b.Work) {
			return "", empty, errDubbingLeaseLost
		}
		return filepath.Join(b.AudioDeliveryRoot, name), want, nil
	}
	for _, item := range []struct {
		name, path string
		fp         inputFingerprint
		limit      int64
	}{{"result.json", resultPath, meta, 2048}, {"voice.flac", final, want, tarQualificationOutput}} {
		if got, e := fingerprint(item.path, item.limit); e == nil {
			if got != item.fp {
				return "", empty, ErrConflict
			}
		} else {
			partial := item.path + ".partial"
			if _, err = b.Client.download(ctx, op.ID, item.name, partial, item.limit, item.fp, func(inputFingerprint) error { return nil }); err != nil {
				return "", empty, err
			}
			if err = os.Rename(partial, item.path); err != nil {
				return "", empty, err
			}
			if err = syncDirectory(dir); err != nil {
				return "", empty, err
			}
		}
	}
	if err = validateOnepassResultFile(resultPath, manifestSHA, plan.OutputSamples, want); err != nil {
		return "", empty, err
	}
	_, err = b.Store.Mutate(ctx, b.Work.Owner, b.Work.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != b.Work.Version || p.Generation != b.Work.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, b.Work.ID, b.Work.Owner, b.Work.ProjectID, b.Work.Lease, b.Work.Version, b.Work.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_composed_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_version,generation,manifest_sha256,remote_id,output_sha256,output_size) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING`, key, b.Work.ID, b.Work.Owner, b.Work.ProjectID, b.PinID, b.Work.Version, b.Work.Generation, manifestSHA, op.ID, want.SHA256, want.Size)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT remote_id=$2 AND output_sha256=$3 AND output_size=$4 FROM dubbing_composed_audio_checkpoints WHERE operation_key=$1`, key, op.ID, want.SHA256, want.Size).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return "", empty, err
	}
	if err = b.ack(ctx, key, op.ID, final, want); err != nil {
		return "", empty, fmt.Errorf("%w: %v", errDubbingAckPending, err)
	}
	return final, want, nil
}
