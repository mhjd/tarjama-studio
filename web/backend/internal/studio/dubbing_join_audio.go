package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

const joinAudioProfile = "tarjama-flac-join-2-test-v1"
const onepassTwoAudioProfile = "tarjama-onepass-final-2-test-v1"
const onepassFIFOTwoAudioProfile = "tarjama-onepass-fifo-2-test-v1"

type joinAudioPart struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Samples int64  `json:"samples"`
}
type joinAudioManifest struct {
	Version       int             `json:"version"`
	SampleRate    int             `json:"sample_rate"`
	OutputSamples int64           `json:"output_samples"`
	Parts         []joinAudioPart `json:"parts"`
}

// joinTwoAudioBatches accepts only two already checkpointed, contiguous lots
// of the same plan. No paths or FFmpeg options come from the browser.
func (b *brokerComposeAudio) joinTwoAudioBatches(ctx context.Context, planSHA string, ordinals [2]int, paths [2]string) (string, inputFingerprint, error) {
	return b.assembleTwoAudioBatches(ctx, planSHA, ordinals, paths, joinAudioProfile)
}

// onepassTwoAudioBatches uses only the separately provisioned test profile.
// It is not selected by production and is not a long-audio implementation.
func (b *brokerComposeAudio) onepassTwoAudioBatches(ctx context.Context, planSHA string, ordinals [2]int, paths [2]string) (string, inputFingerprint, error) {
	return b.assembleTwoAudioBatches(ctx, planSHA, ordinals, paths, onepassTwoAudioProfile)
}

func (b *brokerComposeAudio) onepassFIFOTwoAudioBatches(ctx context.Context, planSHA string, ordinals [2]int, paths [2]string) (string, inputFingerprint, error) {
	return b.assembleTwoAudioBatches(ctx, planSHA, ordinals, paths, onepassFIFOTwoAudioProfile)
}

func (b *brokerComposeAudio) assembleTwoAudioBatches(ctx context.Context, planSHA string, ordinals [2]int, paths [2]string, profile string) (string, inputFingerprint, error) {
	var empty inputFingerprint
	if profile != joinAudioProfile && profile != onepassTwoAudioProfile && profile != onepassFIFOTwoAudioProfile {
		return "", empty, ErrConflict
	}
	onepass := profile != joinAudioProfile
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" || !validSHA(planSHA) || ordinals[0] < 0 || ordinals[1] != ordinals[0]+1 {
		return "", empty, ErrConflict
	}
	base, err := b.Store.preparePinnedDirectRequest(ctx, b.Work, b.PinID)
	if err != nil {
		return "", empty, err
	}
	m := joinAudioManifest{Version: 1, SampleRate: 48000, Parts: make([]joinAudioPart, 0, 2)}
	inputFiles := map[string]string{}
	inputs := map[string]inputFingerprint{}
	var previousEnd int64
	for i, ordinal := range ordinals {
		var start, end int64
		var fp inputFingerprint
		var previousPlan string
		err = b.Store.DB.QueryRow(ctx, `SELECT start_ms,end_ms,output_size,output_sha256,plan_sha256 FROM dubbing_audio_batch_checkpoints WHERE job_id=$1 AND ordinal=$2 AND owner_id=$3 AND project_id=$4 AND source_version=$5 AND generation=$6 AND pin_id=$7`, b.Work.ID, ordinal, b.Work.Owner, b.Work.ProjectID, b.Work.Version, b.Work.Generation, b.PinID).Scan(&start, &end, &fp.Size, &fp.SHA256, &previousPlan)
		if err != nil || previousPlan != planSHA || start < 0 || end <= start || end-start > 60000 || (i > 0 && start != previousEnd) {
			return "", empty, ErrConflict
		}
		previousEnd = end
		st, e := os.Lstat(paths[i])
		if e != nil || !st.Mode().IsRegular() {
			return "", empty, ErrConflict
		}
		got, e := fingerprint(paths[i], 16<<20)
		if e != nil || got != fp {
			return "", empty, ErrConflict
		}
		name := "part-0000.flac"
		if i == 1 {
			name = "part-0001.flac"
		}
		samples := (end - start) * 48
		m.OutputSamples += samples
		m.Parts = append(m.Parts, joinAudioPart{Name: name, Size: fp.Size, SHA256: fp.SHA256, Samples: samples})
		inputFiles[name] = paths[i]
		inputs[name] = fp
	}
	if !onepass && m.OutputSamples > 2880000 {
		return "", empty, errors.New("Jonction de qualification limitée à 60 secondes")
	}
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > 2048 {
		return "", empty, ErrConflict
	}
	digest := sha256.Sum256(raw)
	manifestSHA := hex.EncodeToString(digest[:])
	inputs["manifest.json"] = inputFingerprint{Size: int64(len(raw)), SHA256: manifestSHA}
	prefix := "join-"
	if profile == onepassTwoAudioProfile {
		prefix = "onepass-"
	}
	if profile == onepassFIFOTwoAudioProfile {
		prefix = "onepass-fifo-"
	}
	h := sha256.Sum256([]byte(prefix + base.Key + "/" + b.PinID + "/" + planSHA + "/" + manifestSHA))
	key := prefix + hex.EncodeToString(h[:])
	req := operationRequest{Key: key, Profile: profile, Params: map[string]string{}}
	definition, err := json.Marshal(struct {
		Request  operationRequest `json:"request"`
		Manifest []byte           `json:"manifest"`
		Plan     string           `json:"plan"`
	}{req, raw, planSHA})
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
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, key, b.Work.ID, definition)
		if e != nil {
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
	if err = b.Store.recordDubbingOperation(ctx, b.Work, key, profile); err != nil {
		return "", empty, err
	}
	final := filepath.Join(dir, "voice.flac")
	var remote string
	var want inputFingerprint
	var ack bool
	err = b.Store.DB.QueryRow(ctx, `SELECT remote_id,output_size,output_sha256,acknowledged FROM dubbing_composed_audio_checkpoints WHERE operation_key=$1 AND job_id=$2 AND pin_id=$3 AND manifest_sha256=$4`, key, b.Work.ID, b.PinID, manifestSHA).Scan(&remote, &want.Size, &want.SHA256, &ack)
	if err == nil {
		got, e := fingerprint(final, 16<<20)
		if e != nil || got != want {
			return "", empty, errors.New("Checkpoint de jonction perdu ou modifié")
		}
		if onepass {
			if e = validateOnepassResultFile(filepath.Join(dir, "result.json"), manifestSHA, m.OutputSamples, want); e != nil {
				return "", empty, e
			}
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
			if x, ok := inputs[name]; !ok || x != fp {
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
			for name, path := range inputFiles {
				if _, ok := state.Inputs[name]; ok {
					continue
				}
				if err = b.Client.upload(ctx, op.ID, name, path, inputs[name]); err != nil {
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
			return "", empty, errors.New("Jonction audio interrompue")
		}
		select {
		case <-ctx.Done():
			return "", empty, ctx.Err()
		case <-time.After(poll):
		}
	}
	want = state.Outputs["voice.flac"]
	if want.Size <= 0 || want.Size > 16<<20 || !validSHA(want.SHA256) {
		return "", empty, ErrConflict
	}
	if onepass {
		meta := state.Outputs["result.json"]
		if meta.Size <= 0 || meta.Size > 2048 || !validSHA(meta.SHA256) {
			return "", empty, ErrConflict
		}
		resultPath := filepath.Join(dir, "result.json")
		if got, e := fingerprint(resultPath, 2048); e == nil {
			if got != meta {
				return "", empty, ErrConflict
			}
		} else {
			partial := resultPath + ".partial"
			if _, err = b.Client.download(ctx, op.ID, "result.json", partial, 2048, meta, func(inputFingerprint) error { return nil }); err != nil {
				return "", empty, err
			}
			if err = os.Rename(partial, resultPath); err != nil {
				return "", empty, err
			}
			if err = syncDirectory(dir); err != nil {
				return "", empty, err
			}
		}
		if err = validateOnepassResultFile(resultPath, manifestSHA, m.OutputSamples, want); err != nil {
			return "", empty, err
		}
	}
	if got, e := fingerprint(final, 16<<20); e == nil {
		if got != want {
			return "", empty, ErrConflict
		}
	} else {
		partial := final + ".partial"
		if _, err = b.Client.download(ctx, op.ID, "voice.flac", partial, 16<<20, want, func(inputFingerprint) error { return nil }); err != nil {
			return "", empty, err
		}
		if err = os.Rename(partial, final); err != nil {
			return "", empty, err
		}
		if err = syncDirectory(dir); err != nil {
			return "", empty, err
		}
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
