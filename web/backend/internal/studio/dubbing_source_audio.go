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

const sourceFlacProfile = "tarjama-source-flac-test-v1"
const sourceWindowProfile = "tarjama-source-window-test-v1"

type preparedSourceAudio struct {
	Path             string
	Info             []byte
	FLAC             inputFingerprint
	key, remote, dir string
	store            *Store
	client           *IsolatedClient
}

func (p *preparedSourceAudio) Acknowledge(ctx context.Context) error {
	if p == nil || p.store == nil || p.client == nil {
		return ErrConflict
	}
	var flac, info inputFingerprint
	var ack bool
	if err := p.store.DB.QueryRow(ctx, `SELECT flac_size,flac_sha256,info_size,info_sha256,acknowledged FROM dubbing_source_audio_checkpoints WHERE operation_key=$1 AND remote_id=$2`, p.key, p.remote).Scan(&flac.Size, &flac.SHA256, &info.Size, &info.SHA256, &ack); err != nil {
		return err
	}
	for name, want := range map[string]inputFingerprint{"source.flac": flac, "source-info.json": info} {
		got, err := fingerprint(filepath.Join(p.dir, name), 16<<20)
		if err != nil || got != want {
			return errors.New("Checkpoint source audio perdu ou modifié")
		}
	}
	if ack {
		return nil
	}
	op, err := p.client.status(ctx, p.remote)
	if err != nil {
		return err
	}
	if op.State == "succeeded" {
		if err = p.client.action(ctx, p.remote, "ack"); err != nil {
			return err
		}
	} else if op.State != "acknowledged" {
		return errors.New("État source audio incompatible")
	}
	_, err = p.store.DB.Exec(ctx, `UPDATE dubbing_source_audio_checkpoints SET acknowledged=true WHERE operation_key=$1 AND remote_id=$2`, p.key, p.remote)
	return err
}

type brokerSourceAudio struct {
	Store  *Store
	Client *IsolatedClient
	Root   string
	Poll   time.Duration
	// In-process qualification only; the seek profile has not passed exact
	// sample-alignment checks and must never be enabled from production config.
	AllowWindowQualification bool
}

// prepareDirectSource joins the real extraction adapter to the real VAD
// adapter. Each acknowledgement follows its own durable checkpoint.
func prepareDirectSource(ctx context.Context, source *brokerSourceAudio, vad *BrokerDubbingVAD, w DubbingWork, pinID string) (*preparedSourceAudio, VADResult, error) {
	if source == nil || vad == nil {
		return nil, VADResult{}, ErrConflict
	}
	audio, err := source.Prepare(ctx, w, pinID)
	if err != nil {
		return nil, VADResult{}, err
	}
	if err = audio.Acknowledge(ctx); err != nil {
		return nil, VADResult{}, fmt.Errorf("%w: %v", errDubbingAckPending, err)
	}
	result, err := vad.Prepare(ctx, w, pinID, "source", audio.Path, w.Project.Duration)
	if err != nil {
		return nil, VADResult{}, err
	}
	if err = result.Acknowledge(ctx); err != nil {
		return nil, VADResult{}, fmt.Errorf("%w: %v", errDubbingAckPending, err)
	}
	return audio, result.Result, nil
}

// prepareWindowSourceActivity returns timecodes in the original media clock.
// It does not claim continuity of VAD decisions across independently analysed
// windows; the caller must qualify that behavior before using long media.
func prepareWindowSourceActivity(ctx context.Context, source *brokerSourceAudio, vad *BrokerDubbingVAD, w DubbingWork, pinID string, window sourceWindowManifest) (*preparedSourceAudio, [][]int64, error) {
	if source == nil || vad == nil {
		return nil, nil, ErrConflict
	}
	audio, err := source.PrepareWindow(ctx, w, pinID, window.StartSample, window.WindowSamples)
	if err != nil {
		return nil, nil, err
	}
	if err = audio.Acknowledge(ctx); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errDubbingAckPending, err)
	}
	duration := window.WindowSamples / 48
	result, err := vad.Prepare(ctx, w, pinID, "source", audio.Path, duration)
	if err != nil {
		return nil, nil, err
	}
	if err = result.Acknowledge(ctx); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", errDubbingAckPending, err)
	}
	var regions [][]int64
	offset := window.StartSample / 48
	for _, r := range result.Result.Regions {
		a, b := min(r[0], duration), min(r[1], duration)
		if b > a {
			regions = append(regions, []int64{offset + a, offset + b})
		}
	}
	return audio, regions, nil
}

// Prepare is qualification-only. Each create uses a durable definition and a
// stable key. Both verified files and their DB checkpoint precede any ACK.
func (b *brokerSourceAudio) Prepare(ctx context.Context, w DubbingWork, pinID string) (*preparedSourceAudio, error) {
	return b.prepare(ctx, w, pinID, nil)
}

func (b *brokerSourceAudio) PrepareWindow(ctx context.Context, w DubbingWork, pinID string, startSample, windowSamples int64) (*preparedSourceAudio, error) {
	if b == nil || !b.AllowWindowQualification {
		return nil, errors.New("Fenêtres source non qualifiées")
	}
	m, err := buildSourceWindowManifest(w.Project, startSample, windowSamples)
	if err != nil {
		return nil, err
	}
	return b.prepare(ctx, w, pinID, &m)
}

func (b *brokerSourceAudio) prepare(ctx context.Context, w DubbingWork, pinID string, window *sourceWindowManifest) (*preparedSourceAudio, error) {
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" {
		return nil, ErrConflict
	}
	base, err := b.Store.preparePinnedDirectRequest(ctx, w, pinID)
	if err != nil {
		return nil, err
	}
	var raw []byte
	profile := sourceFlacProfile
	if window == nil {
		m, e := buildSourceAudioManifest(w.Project)
		if e != nil {
			return nil, e
		}
		raw, err = json.Marshal(m)
	} else {
		profile = sourceWindowProfile
		raw, err = json.Marshal(window)
	}
	if err != nil {
		return nil, err
	}
	mh := sha256.Sum256(raw)
	manifestSHA := hex.EncodeToString(mh[:])
	h := sha256.Sum256([]byte(profile + "/" + base.Key + "/" + pinID + "/" + manifestSHA))
	key := "source-" + hex.EncodeToString(h[:])
	// Only the explicitly reviewed FAILED window receives a new request key.
	// All other keys, the assembly key and the pin stay byte-for-byte stable.
	if window != nil {
		key, err = b.Store.assemblyWindowRetryKey(ctx, w, key, pinID, manifestSHA)
		if err != nil {
			return nil, err
		}
	}
	req := pinnedDirectRequest{Key: key, Profile: profile, Params: map[string]string{}, PinID: pinID, PinSHA256: base.PinSHA256}
	definition, err := json.Marshal(struct {
		Request  pinnedDirectRequest `json:"request"`
		Manifest []byte              `json:"manifest"`
	}{req, raw})
	if err != nil {
		return nil, err
	}
	_, err = b.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, key, w.ID, definition)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT job_id=$2 AND definition=$3 FROM dubbing_direct_submissions WHERE operation_key=$1`, key, w.ID, definition).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(b.Root, key)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err = b.Store.recordDubbingOperation(ctx, w, key, profile); err != nil {
		return nil, err
	}
	var remote string
	var flac, info inputFingerprint
	err = b.Store.DB.QueryRow(ctx, `SELECT remote_id,flac_size,flac_sha256,info_size,info_sha256 FROM dubbing_source_audio_checkpoints WHERE operation_key=$1 AND job_id=$2 AND pin_id=$3 AND manifest_sha256=$4`, key, w.ID, pinID, manifestSHA).Scan(&remote, &flac.Size, &flac.SHA256, &info.Size, &info.SHA256)
	if err == nil {
		for name, want := range map[string]inputFingerprint{"source.flac": flac, "source-info.json": info} {
			got, e := fingerprint(filepath.Join(dir, name), 16<<20)
			if e != nil || got != want {
				return nil, errors.New("Checkpoint source audio perdu ou modifié")
			}
		}
		infoRaw, e := os.ReadFile(filepath.Join(dir, "source-info.json"))
		if e != nil {
			return nil, e
		}
		if window == nil {
			_, e = validateDirectSourceInfo(infoRaw, w.Project)
		} else {
			_, e = validateDirectWindowInfo(infoRaw, w.Project, *window)
		}
		if e != nil {
			return nil, e
		}
		return &preparedSourceAudio{Path: filepath.Join(dir, "source.flac"), Info: infoRaw, FLAC: flac, key: key, remote: remote, dir: dir, store: b.Store, client: b.Client}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var op remoteOperation
	if err = b.Client.json(ctx, "POST", "/v1/jobs", req, &op); err != nil {
		return nil, err
	}
	if err = b.Store.recordDubbingRemote(ctx, w, key, op.ID); err != nil {
		return nil, err
	}
	api, err := operationPath(op.ID)
	if err != nil {
		return nil, err
	}
	wantInput := inputFingerprint{Size: int64(len(raw)), SHA256: manifestSHA}
	var state dubbingRemote
	poll := b.Poll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	for {
		if err = b.Client.json(ctx, "GET", api, nil, &state); err != nil {
			return nil, err
		}
		if state.ID != op.ID {
			return nil, ErrConflict
		}
		if prior, ok := state.Inputs["manifest.json"]; ok && prior != wantInput {
			return nil, ErrConflict
		}
		if len(state.Inputs) > 1 {
			return nil, ErrConflict
		}
		if state.State == "staging" {
			if _, ok := state.Inputs["manifest.json"]; !ok {
				resp, e := b.Client.do(ctx, "PUT", api+"/inputs/manifest.json", bytes.NewReader(raw), int64(len(raw)), map[string]string{"X-Content-SHA256": manifestSHA, "Content-Type": "application/json"})
				if e != nil {
					return nil, e
				}
				resp.Body.Close()
			}
			if !b.Store.HeartbeatDubbing(ctx, w) {
				return nil, errDubbingLeaseLost
			}
			if err = b.Client.action(ctx, op.ID, "start"); err != nil {
				return nil, err
			}
		} else if state.State == "succeeded" {
			if state.Inputs["manifest.json"] != wantInput {
				return nil, ErrConflict
			}
			break
		} else if !dubbingRemotePending(state.State) {
			return nil, errors.New("Extraction audio interrompue")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(poll):
		}
	}
	flac = state.Outputs["source.flac"]
	info = state.Outputs["source-info.json"]
	if flac.Size <= 0 || flac.Size > 16<<20 || !validSHA(flac.SHA256) || info.Size <= 0 || info.Size > 2048 || !validSHA(info.SHA256) {
		return nil, ErrConflict
	}
	for name, want := range map[string]inputFingerprint{"source.flac": flac, "source-info.json": info} {
		final := filepath.Join(dir, name)
		if got, e := fingerprint(final, 16<<20); e == nil {
			if got != want {
				return nil, ErrConflict
			}
			continue
		}
		partial := final + ".partial"
		if _, err = b.Client.download(ctx, op.ID, name, partial, 16<<20, want, func(inputFingerprint) error { return nil }); err != nil {
			return nil, err
		}
		if err = os.Rename(partial, final); err != nil {
			return nil, err
		}
		if err = syncDirectory(dir); err != nil {
			return nil, err
		}
	}
	infoRaw, err := os.ReadFile(filepath.Join(dir, "source-info.json"))
	if err != nil {
		return nil, err
	}
	if window == nil {
		_, err = validateDirectSourceInfo(infoRaw, w.Project)
	} else {
		_, err = validateDirectWindowInfo(infoRaw, w.Project, *window)
	}
	if err != nil {
		return nil, err
	}
	_, err = b.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_source_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_sha256,source_version,generation,manifest_sha256,remote_id,flac_sha256,flac_size,info_sha256,info_size) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING`, key, w.ID, w.Owner, w.ProjectID, pinID, base.PinSHA256, w.Version, w.Generation, manifestSHA, op.ID, flac.SHA256, flac.Size, info.SHA256, info.Size)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT remote_id=$2 AND flac_sha256=$3 AND flac_size=$4 AND info_sha256=$5 AND info_size=$6 FROM dubbing_source_audio_checkpoints WHERE operation_key=$1`, key, op.ID, flac.SHA256, flac.Size, info.SHA256, info.Size).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &preparedSourceAudio{Path: filepath.Join(dir, "source.flac"), Info: infoRaw, FLAC: flac, key: key, remote: op.ID, dir: dir, store: b.Store, client: b.Client}, nil
}

// Reconcile only currently owned results; obsolete jobs require explicit
// cancellation and private diagnostics before ACK and are not guessed here.
func (b *brokerSourceAudio) ReconcileAcks(ctx context.Context) error {
	if b == nil || b.Store == nil || b.Client == nil || b.Root == "" {
		return ErrConflict
	}
	rows, err := b.Store.DB.Query(ctx, `SELECT c.operation_key,c.remote_id FROM dubbing_source_audio_checkpoints c JOIN dubbing_jobs d ON d.id=c.job_id AND d.owner_id=c.owner_id AND d.project_id=c.project_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE NOT c.acknowledged AND d.state IN ('running','queued') AND (p.document->>'version')::bigint=c.source_version AND (p.document->>'generation')::bigint=c.generation AND p.document->'media_identity'->>'sha256'=c.source_sha256 ORDER BY c.created_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct{ key, remote string }
	var items []item
	for rows.Next() {
		var x item
		if err = rows.Scan(&x.key, &x.remote); err != nil {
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
		p := preparedSourceAudio{key: x.key, remote: x.remote, dir: filepath.Join(b.Root, x.key), store: b.Store, client: b.Client}
		if err = p.Acknowledge(ctx); err != nil {
			return err
		}
	}
	return nil
}
