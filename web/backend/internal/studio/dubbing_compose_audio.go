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
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const composeAudioProfile = "tarjama-audio-compose-3-test-v1"

func composeProfile(n int) string {
	switch n {
	case 1:
		return "tarjama-audio-compose-1-test-v1"
	case 2:
		return "tarjama-audio-compose-2-test-v1"
	case 3:
		return composeAudioProfile
	default:
		return ""
	}
}
func isComposeProfile(s string) bool {
	return s == composeProfile(1) || s == composeProfile(2) || s == composeProfile(3)
}

func fmtTakeName(i int) string { return fmt.Sprintf("take-%04d.wav", i) }

type brokerComposeAudio struct {
	Store  *Store
	Client *IsolatedClient
	Root   string
	Work   DubbingWork
	PinID  string
	Poll   time.Duration
	// Qualification-only read-only delivery mount, separately provisioned.
	AudioDeliveryRoot string
}

// Compose is only used by a separately constructed qualification worker.
// The broker receives fixed filenames, never local paths or commands.
func (b *brokerComposeAudio) Compose(ctx context.Context, m audioComposeManifest, takes []directTakeCheckpoint) (string, inputFingerprint, error) {
	var empty inputFingerprint
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" {
		return "", empty, ErrConflict
	}
	base, err := b.Store.preparePinnedDirectRequest(ctx, b.Work, b.PinID)
	if err != nil {
		return "", empty, err
	}
	profile := composeProfile(len(takes))
	if profile == "" || len(m.Takes) != len(takes) || m.Version != 1 || m.SampleRate != 48000 || m.OutputSamples <= 0 || m.OutputSamples > 2880000 {
		return "", empty, ErrConflict
	}
	raw, err := json.Marshal(m)
	if err != nil || len(raw) > 2048 {
		return "", empty, ErrConflict
	}
	paths := map[string]string{}
	inputs := map[string]inputFingerprint{}
	var last, total int64
	for i, take := range takes {
		entry := m.Takes[i]
		if entry.Name != fmtTakeName(i) || entry.DurationMS != take.Audio.AudioMS || entry.SHA256 != take.Audio.ArtifactSHA256 || entry.StartSample < last || entry.DurationMS <= 0 || entry.StartSample+entry.DurationMS*48 > m.OutputSamples {
			return "", empty, ErrConflict
		}
		fp, e := fingerprint(take.AudioPath, 16<<20)
		if e != nil || fp.Size != entry.Size || fp.SHA256 != entry.SHA256 {
			return "", empty, ErrConflict
		}
		total += fp.Size
		if total+int64(len(raw)) > 64<<20 {
			return "", empty, ErrConflict
		}
		paths[entry.Name] = take.AudioPath
		inputs[entry.Name] = fp
		last = entry.StartSample + entry.DurationMS*48
	}
	mh := sha256.Sum256(raw)
	manifestSHA := hex.EncodeToString(mh[:])
	inputs["manifest.json"] = inputFingerprint{Size: int64(len(raw)), SHA256: manifestSHA}
	h := sha256.Sum256([]byte("compose-audio-v1/" + base.Key + "/" + b.PinID + "/" + manifestSHA))
	key := "compose-" + hex.EncodeToString(h[:])
	req := operationRequest{Key: key, Profile: profile, Params: map[string]string{}}
	definition, err := json.Marshal(struct {
		Request  operationRequest `json:"request"`
		Manifest []byte           `json:"manifest"`
	}{req, raw})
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
		if got, e := fingerprint(final, 16<<20); e != nil || got != want {
			return "", empty, errors.New("Checkpoint vocal perdu ou modifié")
		}
		if !ack {
			if err = b.ack(ctx, key, remote, final, want); err != nil {
				return "", empty, fmt.Errorf("%w: %v", errDubbingAckPending, err)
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
			for name, path := range paths {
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
			return "", empty, errors.New("Composition audio interrompue")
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

func (b *brokerComposeAudio) ack(ctx context.Context, key, remote, path string, want inputFingerprint) error {
	got, err := fingerprint(path, 16<<20)
	if err != nil || got != want {
		return errors.New("Checkpoint vocal perdu ou modifié")
	}
	if strings.HasPrefix(key, "onepass-") {
		var definition []byte
		if err = b.Store.DB.QueryRow(ctx, `SELECT definition FROM dubbing_direct_submissions WHERE operation_key=$1`, key).Scan(&definition); err != nil {
			return err
		}
		var saved struct{ Manifest []byte }
		if json.Unmarshal(definition, &saved) != nil {
			return ErrConflict
		}
		var manifest joinAudioManifest
		if json.Unmarshal(saved.Manifest, &manifest) != nil || manifest.OutputSamples <= 0 {
			return ErrConflict
		}
		sum := sha256.Sum256(saved.Manifest)
		if err = validateOnepassResultFile(filepath.Join(filepath.Dir(path), "result.json"), hex.EncodeToString(sum[:]), manifest.OutputSamples, want); err != nil {
			return err
		}
	}
	op, err := b.Client.status(ctx, remote)
	if err != nil {
		return err
	}
	if op.State == "succeeded" {
		if err = b.Client.action(ctx, remote, "ack"); err != nil {
			return err
		}
	} else if op.State != "acknowledged" {
		return ErrConflict
	}
	_, err = b.Store.DB.Exec(ctx, `UPDATE dubbing_composed_audio_checkpoints SET acknowledged=true WHERE operation_key=$1 AND remote_id=$2`, key, remote)
	return err
}

func (b *brokerComposeAudio) ReconcileAcks(ctx context.Context) error {
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" {
		return ErrConflict
	}
	rows, err := b.Store.DB.Query(ctx, `SELECT c.operation_key,c.remote_id,c.output_size,c.output_sha256 FROM dubbing_composed_audio_checkpoints c JOIN dubbing_jobs d ON d.id=c.job_id AND d.owner_id=c.owner_id AND d.project_id=c.project_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE NOT c.acknowledged AND d.state IN ('running','queued') AND (p.document->>'version')::bigint=c.source_version AND (p.document->>'generation')::bigint=c.generation ORDER BY c.created_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct {
		key, remote string
		fp          inputFingerprint
	}
	var items []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.key, &x.remote, &x.fp.Size, &x.fp.SHA256); err != nil {
			break
		}
		items = append(items, x)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, x := range items {
		if !safeID.MatchString(x.key) || !safeID.MatchString(x.remote) {
			return ErrConflict
		}
		if err = b.ack(ctx, x.key, x.remote, filepath.Join(b.Root, x.key, "voice.flac"), x.fp); err != nil {
			return err
		}
	}
	return nil
}
