package studio

// Qualification-only adapter. The caller must build the FLAC from verified
// source/voice checkpoints. A VAD checkpoint and file are durable before ACK.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

const dubbingVADProfile = "tarjama-tts-vad-long-test-v1"
const vadInputLimit = int64(3 << 30)
const vadOutputLimit = int64(2 << 20)

type VADResult struct {
	Version     int       `json:"version"`
	Algorithm   string    `json:"algorithm"`
	InputSHA256 string    `json:"input_sha256"`
	DurationMS  int64     `json:"duration_ms"`
	Regions     [][]int64 `json:"regions"`
}
type PreparedVAD struct {
	Result       VADResult
	RemoteID     string
	Path         string
	client       *IsolatedClient
	store        *Store
	operationKey string
}

func (v *PreparedVAD) Acknowledge(ctx context.Context) error {
	if v == nil || v.store == nil || v.client == nil {
		return errors.New("Checkpoint VAD absent")
	}
	var acknowledged bool
	var expected inputFingerprint
	if err := v.store.DB.QueryRow(ctx, `SELECT acknowledged,output_size,output_sha256 FROM dubbing_vad_checkpoints WHERE operation_key=$1 AND remote_id=$2`, v.operationKey, v.RemoteID).Scan(&acknowledged, &expected.Size, &expected.SHA256); err != nil {
		return err
	}
	if acknowledged {
		return nil
	}
	if err := verifyCachedVAD(v.Path, expected); err != nil {
		return err
	}
	remote, err := v.client.status(ctx, v.RemoteID)
	if err != nil {
		return err
	}
	if remote.State == "succeeded" {
		if err = v.client.action(ctx, v.RemoteID, "ack"); err != nil {
			return err
		}
	} else if remote.State != "acknowledged" {
		return errors.New("État distant VAD incompatible avec le checkpoint")
	}
	_, err = v.store.DB.Exec(ctx, `UPDATE dubbing_vad_checkpoints SET acknowledged=true WHERE operation_key=$1 AND remote_id=$2`, v.operationKey, v.RemoteID)
	return err
}

type BrokerDubbingVAD struct {
	Store  *Store
	Client *IsolatedClient
	Root   string
	Poll   time.Duration
}

func validateVAD(raw []byte, inputSHA string, expectedMS int64) (VADResult, error) {
	var out VADResult
	if len(raw) == 0 || int64(len(raw)) > vadOutputLimit || !validSHA(inputSHA) || expectedMS <= 0 || expectedMS > maxDubbingOutputMS {
		return out, errors.New("Résultat VAD invalide")
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if uniqueJSON(check, 0) != nil {
		return out, errors.New("Résultat VAD invalide")
	}
	if _, err := check.Token(); err != io.EOF {
		return out, errors.New("Résultat VAD invalide")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out) != nil || out.Version != 1 || out.Algorithm != "webrtcvad-mode2-energy50" || out.InputSHA256 != inputSHA || out.DurationMS < expectedMS-100 || out.DurationMS > expectedMS+100 || out.Regions == nil || len(out.Regions) > 100000 {
		return VADResult{}, errors.New("Résultat VAD invalide")
	}
	var end int64
	for _, r := range out.Regions {
		if len(r) != 2 || r[0] < end || r[0] < 0 || r[1] <= r[0] || r[1] > out.DurationMS+30 {
			return VADResult{}, errors.New("Plages VAD invalides")
		}
		end = r[1]
	}
	return out, nil
}

// Prepare can be resumed with the same key after interruptions. The caller
// provides an internal, complete seekable FLAC and its expected duration.
// It does not run automatically in the public worker.
func (v *BrokerDubbingVAD) Prepare(ctx context.Context, w DubbingWork, pinID, role, path string, durationMS int64) (*PreparedVAD, error) {
	if v == nil || v.Store == nil || v.Client == nil || v.Root == "" || !isDirectDubbingRecipe(w.Recipe) || w.Phase != "assemble" || w.Ordinal != len(w.Paragraphs) || (role != "voice" && role != "source") || durationMS <= 0 || durationMS > maxDubbingOutputMS {
		return nil, errors.New("Préparation VAD indisponible")
	}
	if !v.Store.HeartbeatDubbing(ctx, w) {
		return nil, errDubbingLeaseLost
	}
	if _, err := v.Store.preparePinnedDirectRequest(ctx, w, pinID); err != nil {
		return nil, err
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("Piste VAD indisponible")
	}
	fp, err := fingerprint(path, vadInputLimit)
	if err != nil {
		return nil, err
	}
	base, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	input, _ := json.Marshal(struct {
		Domain, Base, Role, SHA string
		Size, Duration          int64
	}{"direct-vad-v1", base, role, fp.SHA256, fp.Size, durationMS})
	sum := sha256.Sum256(input)
	key := "vad-" + hex.EncodeToString(sum[:])
	dir := filepath.Join(v.Root, key)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	lock, err := lockOperation(ctx, dir, true)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err = v.Store.recordDubbingOperation(ctx, w, key, dubbingVADProfile); err != nil {
		return nil, err
	}
	// An acknowledged result no longer exists at the broker. Reuse only the
	// exact durable local result recorded before ACK; never silently rerun it.
	var cachedSHA, cachedRemote string
	var cachedSize int64
	var acknowledged bool
	err = v.Store.DB.QueryRow(ctx, `SELECT output_sha256,output_size,remote_id,acknowledged FROM dubbing_vad_checkpoints WHERE operation_key=$1 AND job_id=$2 AND owner_id=$3 AND project_id=$4 AND ordinal=$5 AND role=$6 AND input_sha256=$7 AND input_size=$8 AND duration_ms=$9`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, role, fp.SHA256, fp.Size, durationMS).Scan(&cachedSHA, &cachedSize, &cachedRemote, &acknowledged)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil && acknowledged {
		final := filepath.Join(dir, "regions.json")
		got, e := fingerprint(final, vadOutputLimit)
		if e != nil || got.Size != cachedSize || got.SHA256 != cachedSHA {
			return nil, errors.New("Checkpoint VAD local perdu ou modifié")
		}
		raw, e := os.ReadFile(final)
		if e != nil {
			return nil, e
		}
		result, e := validateVAD(raw, fp.SHA256, durationMS)
		if e != nil {
			return nil, e
		}
		if !v.Store.HeartbeatDubbing(ctx, w) {
			return nil, errDubbingLeaseLost
		}
		return &PreparedVAD{Result: result, RemoteID: cachedRemote, Path: final, client: v.Client, store: v.Store, operationKey: key}, nil
	}
	remote, err := v.Client.create(ctx, operationRequest{Key: key, Profile: dubbingVADProfile, Params: map[string]string{}})
	if err != nil {
		return nil, err
	}
	if err = v.Store.recordDubbingRemote(ctx, w, key, remote.ID); err != nil {
		return nil, err
	}
	api, err := operationPath(remote.ID)
	if err != nil {
		return nil, err
	}
	var state dubbingRemote
	get := func() error {
		if e := v.Client.json(ctx, "GET", api, nil, &state); e != nil {
			return e
		}
		if state.ID != remote.ID {
			return errors.New("Identité VAD invalide")
		}
		return nil
	}
	if err = get(); err != nil {
		return nil, err
	}
	if state.State == "staging" {
		if prior, ok := state.Inputs["voice.flac"]; ok {
			if prior != fp {
				return nil, errors.New("Piste VAD distante différente")
			}
		} else {
			f, e := os.Open(path)
			if e != nil {
				return nil, e
			}
			resp, e := v.Client.do(ctx, "PUT", api+"/inputs/voice.flac", f, fp.Size, map[string]string{"X-Content-SHA256": fp.SHA256, "Content-Type": "application/octet-stream"})
			f.Close()
			if e != nil {
				return nil, e
			}
			resp.Body.Close()
		}
		if !v.Store.HeartbeatDubbing(ctx, w) {
			return nil, errDubbingLeaseLost
		}
		if err = v.Client.action(ctx, remote.ID, "start"); err != nil {
			return nil, err
		}
	}
	poll := v.Poll
	if poll <= 0 {
		poll = 2 * time.Second
	}
	for {
		if err = get(); err != nil {
			return nil, err
		}
		if currentInputsMismatch(map[string]inputFingerprint{"voice.flac": fp}, state.Inputs) {
			return nil, errors.New("Identité VAD distante différente")
		}
		if state.State == "succeeded" {
			break
		}
		if !dubbingRemotePending(state.State) {
			return nil, errors.New("Analyse VAD interrompue")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(poll):
		}
	}
	want := state.Outputs["regions.json"]
	if want.Size <= 0 || want.Size > vadOutputLimit || !validSHA(want.SHA256) {
		return nil, errors.New("Identité VAD invalide")
	}
	final := filepath.Join(dir, "regions.json")
	if got, e := fingerprint(final, vadOutputLimit); e != nil || got != want {
		if e == nil {
			return nil, errors.New("Cache VAD modifié")
		}
		partial := final + ".partial"
		if _, err = v.Client.download(ctx, remote.ID, "regions.json", partial, vadOutputLimit, want, func(inputFingerprint) error { return nil }); err != nil {
			return nil, err
		}
		if err = os.Rename(partial, final); err != nil {
			return nil, err
		}
		if err = syncDirectory(dir); err != nil {
			return nil, err
		}
	}
	f, err := os.Open(final)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, vadOutputLimit+1))
	f.Close()
	if err != nil {
		return nil, err
	}
	result, err := validateVAD(raw, fp.SHA256, durationMS)
	if err != nil {
		return nil, err
	}
	if !v.Store.HeartbeatDubbing(ctx, w) {
		return nil, errDubbingLeaseLost
	}
	_, err = v.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil {
			return e
		}
		if !valid {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_vad_checkpoints(operation_key,job_id,owner_id,project_id,ordinal,role,input_sha256,input_size,duration_ms,output_sha256,output_size,remote_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT DO NOTHING`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, role, fp.SHA256, fp.Size, durationMS, want.SHA256, want.Size, remote.ID)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT job_id=$2 AND owner_id=$3 AND project_id=$4 AND ordinal=$5 AND role=$6 AND input_sha256=$7 AND input_size=$8 AND duration_ms=$9 AND output_sha256=$10 AND output_size=$11 AND remote_id=$12 FROM dubbing_vad_checkpoints WHERE operation_key=$1`, key, w.ID, w.Owner, w.ProjectID, w.Ordinal, role, fp.SHA256, fp.Size, durationMS, want.SHA256, want.Size, remote.ID).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &PreparedVAD{Result: result, RemoteID: remote.ID, Path: final, client: v.Client, store: v.Store, operationKey: key}, nil
}

// ReconcileDubbingVADAcks closes the narrow crash window after the durable
// VAD checkpoint was committed and before/after the broker acknowledged it.
// Obsolete jobs require separate cleanup and must not block active jobs or lose
// remote evidence merely because their local cache has disappeared.
func (s *Store) ReconcileDubbingVADAcks(ctx context.Context, client *IsolatedClient, root string) error {
	if s == nil || client == nil {
		return errors.New("Courtier VAD indisponible")
	}
	rows, err := s.DB.Query(ctx, `SELECT c.operation_key,c.remote_id,c.output_size,c.output_sha256 FROM dubbing_vad_checkpoints c JOIN dubbing_jobs d ON d.id=c.job_id AND d.owner_id=c.owner_id AND d.project_id=c.project_id JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE NOT c.acknowledged AND d.state IN ('running','queued') AND d.source_version=(p.document->>'version')::bigint AND d.generation=(p.document->>'generation')::bigint ORDER BY c.created_at LIMIT 32`)
	if err != nil {
		return err
	}
	type item struct {
		key, remote string
		expected    inputFingerprint
	}
	var items []item
	for rows.Next() {
		var p item
		if err = rows.Scan(&p.key, &p.remote, &p.expected.Size, &p.expected.SHA256); err != nil {
			break
		}
		items = append(items, p)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	for _, p := range items {
		if root == "" || !safeID.MatchString(p.key) {
			return errors.New("Stockage VAD indisponible")
		}
		if e := verifyCachedVAD(filepath.Join(root, p.key, "regions.json"), p.expected); e != nil {
			return e
		}
		remote, e := client.status(ctx, p.remote)
		if e != nil {
			return e
		}
		switch remote.State {
		case "succeeded":
			if e = client.action(ctx, p.remote, "ack"); e != nil {
				return e
			}
		case "acknowledged":
		default:
			return errors.New("État distant VAD incompatible avec le checkpoint")
		}
		if _, e = s.DB.Exec(ctx, `UPDATE dubbing_vad_checkpoints SET acknowledged=true WHERE operation_key=$1 AND remote_id=$2`, p.key, p.remote); e != nil {
			return e
		}
	}
	return nil
}

func verifyCachedVAD(path string, expected inputFingerprint) error {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || !validSHA(expected.SHA256) {
		return errors.New("Checkpoint VAD local perdu ou modifié")
	}
	got, err := fingerprint(path, vadOutputLimit)
	if err != nil || got != expected {
		return errors.New("Checkpoint VAD local perdu ou modifié")
	}
	return nil
}
