package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
)

const sourceInfoProfile = "tarjama-source-info-v1"

type sourceGeometryInfo struct {
	Version      int    `json:"version"`
	SourceSHA256 string `json:"source_sha256"`
	DurationMS   int64  `json:"duration_ms"`
	FPS          string `json:"fps"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
}

func validDirectGeometry(width, height int) bool {
	return width >= 2 && width <= 1920 && height >= 2 && height <= 1080 && width%2 == 0 && height%2 == 0
}
func directProjectGeometry(p Project, width, height int) (Project, error) {
	if !validDirectGeometry(width, height) || p.Width < 0 || p.Height < 0 || (p.Width > 0 && p.Width != width) || (p.Height > 0 && p.Height != height) {
		return Project{}, errors.New("Dimensions source non qualifiées ou contradictoires")
	}
	p.Width, p.Height = width, height // A local rendering view, never the historical snapshot.
	return p, nil
}
func validateSourceGeometry(raw []byte, p Project) (sourceGeometryInfo, error) {
	var info sourceGeometryInfo
	if len(raw) == 0 || len(raw) > 2048 || !currentMediaIdentity(p) {
		return info, ErrConflict
	}
	check := json.NewDecoder(bytes.NewReader(raw))
	check.UseNumber()
	if uniqueJSON(check, 0) != nil {
		return info, ErrConflict
	}
	if _, err := check.Token(); err != io.EOF {
		return info, ErrConflict
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&info) != nil || info.Version != 1 || info.SourceSHA256 != p.MediaIdentity.SHA256 || info.DurationMS < p.Duration-100 || info.DurationMS > p.Duration+100 {
		return sourceGeometryInfo{}, ErrConflict
	}
	if _, ok := parseDirectFPS(info.FPS); !ok {
		return sourceGeometryInfo{}, ErrConflict
	}
	if _, err := directProjectGeometry(p, info.Width, info.Height); err != nil {
		return sourceGeometryInfo{}, err
	}
	return info, nil
}

type geometryQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func effectiveDirectProject(ctx context.Context, q geometryQuerier, w DubbingWork, p Project, pin string) (Project, error) {
	if validDirectGeometry(p.Width, p.Height) {
		return p, nil
	}
	if p.MediaIdentity == nil {
		return Project{}, ErrConflict
	}
	var raw []byte
	var sha string
	err := q.QueryRow(ctx, `SELECT proof,proof_sha256 FROM dubbing_source_geometry WHERE job_id=$1 AND owner_id=$2 AND project_id=$3 AND source_version=$4 AND generation=$5 AND pin_id=$6 AND source_sha256=$7 AND acknowledged`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pin, p.MediaIdentity.SHA256).Scan(&raw, &sha)
	if err != nil {
		return Project{}, err
	}
	if shaHex(raw) != sha {
		return Project{}, ErrConflict
	}
	info, err := validateSourceGeometry(raw, p)
	if err != nil {
		return Project{}, err
	}
	return directProjectGeometry(p, info.Width, info.Height)
}

func (r *brokerDirectRenderer) projectWithSourceGeometry(ctx context.Context, w DubbingWork, pin string) (Project, error) {
	p, err := effectiveDirectProject(ctx, r.Store.DB, w, w.Project, pin)
	if err == nil || !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	return r.Source.prepareGeometry(ctx, w, pin)
}

// A separate metadata-only contract. No legacy source-info or audio cache is
// changed. The verified response is committed BEFORE ACK; replay never probes
// again after a lost response/ACK. Every write is fenced by the running lease.
func (b *brokerSourceAudio) prepareGeometry(ctx context.Context, w DubbingWork, pin string) (Project, error) {
	if b == nil || b.Client == nil || b.Store == nil || !b.AllowWindowQualification {
		return Project{}, ErrConflict
	}
	base, err := b.Store.preparePinnedDirectRequest(ctx, w, pin)
	if err != nil {
		return Project{}, err
	}
	if !currentMediaIdentity(w.Project) || w.Project.Duration <= 0 || w.Project.Duration > maxDubbingSourceMS {
		return Project{}, ErrConflict
	}
	manifest := struct {
		Version  int              `json:"version"`
		Source   inputFingerprint `json:"source"`
		SourceMS int64            `json:"source_ms"`
	}{1, inputFingerprint{Size: w.Project.MediaIdentity.Size, SHA256: w.Project.MediaIdentity.SHA256}, w.Project.Duration}
	raw, _ := json.Marshal(manifest)
	mh := shaHex(raw)
	key := "info-v1-" + shaHex([]byte(sourceInfoProfile+"/"+base.Key+"/"+pin+"/"+mh))
	req := pinnedDirectRequest{Key: key, Profile: sourceInfoProfile, Params: map[string]string{}, PinID: pin, PinSHA256: base.PinSHA256}
	definition, _ := json.Marshal(struct {
		Request  pinnedDirectRequest `json:"request"`
		Manifest []byte              `json:"manifest"`
	}{req, raw})
	_, err = b.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
			return ErrConflict
		}
		ok, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !ok {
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
		return Project{}, err
	}
	if err = b.Store.recordDubbingOperation(ctx, w, key, sourceInfoProfile); err != nil {
		return Project{}, err
	}
	var proof []byte
	var remote, proofSHA string
	var ack bool
	err = b.Store.DB.QueryRow(ctx, `SELECT proof,remote_id,proof_sha256,acknowledged FROM dubbing_source_geometry WHERE job_id=$1 AND proof_key=$2 AND manifest_sha256=$3 AND pin_id=$4`, w.ID, key, mh, pin).Scan(&proof, &remote, &proofSHA, &ack)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Project{}, err
	}
	if errors.Is(err, pgx.ErrNoRows) {
		var op remoteOperation
		if err = b.Client.json(ctx, "POST", "/v1/jobs", req, &op); err != nil {
			return Project{}, err
		}
		remote = op.ID
		if err = b.Store.recordDubbingRemote(ctx, w, key, remote); err != nil {
			return Project{}, err
		}
		api, e := operationPath(remote)
		if e != nil {
			return Project{}, e
		}
		want := inputFingerprint{Size: int64(len(raw)), SHA256: mh}
		bounded, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		poll := b.Poll
		if poll <= 0 {
			poll = 100 * time.Millisecond
		}
		for {
			var state dubbingRemote
			if err = b.Client.json(bounded, "GET", api, nil, &state); err != nil {
				return Project{}, err
			}
			if state.ID != remote || len(state.Inputs) > 1 {
				return Project{}, ErrConflict
			}
			if got, ok := state.Inputs["manifest.json"]; ok && got != want {
				return Project{}, ErrConflict
			}
			if state.State == "staging" {
				if _, ok := state.Inputs["manifest.json"]; !ok {
					res, e := b.Client.do(bounded, "PUT", api+"/inputs/manifest.json", bytes.NewReader(raw), int64(len(raw)), map[string]string{"X-Content-SHA256": mh, "Content-Type": "application/json"})
					if e != nil {
						return Project{}, e
					}
					res.Body.Close()
				}
				if !b.Store.HeartbeatDubbing(ctx, w) {
					return Project{}, errDubbingLeaseLost
				}
				if err = b.Client.action(bounded, remote, "start"); err != nil {
					return Project{}, err
				}
			} else if state.State == "succeeded" {
				fp, ok := state.Outputs["source-info.json"]
				if !ok || len(state.Outputs) != 1 || state.Inputs["manifest.json"] != want || fp.Size <= 0 || fp.Size > 2048 || !validSHA(fp.SHA256) {
					return Project{}, ErrConflict
				}
				res, e := b.Client.do(bounded, "GET", api+"/outputs/source-info.json", nil, 0, nil)
				if e != nil {
					return Project{}, e
				}
				proof, e = io.ReadAll(io.LimitReader(res.Body, 2049))
				res.Body.Close()
				if e != nil {
					return Project{}, e
				}
				if int64(len(proof)) != fp.Size || shaHex(proof) != fp.SHA256 {
					return Project{}, ErrConflict
				}
				proofSHA = fp.SHA256
				break
			} else if !dubbingRemotePending(state.State) {
				return Project{}, errors.New("Attestation source interrompue ; diagnostic à conserver")
			}
			select {
			case <-bounded.Done():
				return Project{}, bounded.Err()
			case <-time.After(poll):
			}
		}
		info, e := validateSourceGeometry(proof, w.Project)
		if e != nil {
			return Project{}, e
		}
		_, err = b.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
			if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != base.PinSHA256 {
				return ErrConflict
			}
			if _, e := directProjectGeometry(*p, info.Width, info.Height); e != nil {
				return e
			}
			ok, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
			if e != nil || !ok {
				return ErrConflict
			}
			_, e = tx.Exec(ctx, `INSERT INTO dubbing_source_geometry(job_id,owner_id,project_id,source_version,generation,pin_id,source_sha256,proof_key,remote_id,manifest_sha256,proof,proof_sha256,width,height) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) ON CONFLICT DO NOTHING`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, pin, base.PinSHA256, key, remote, mh, proof, proofSHA, info.Width, info.Height)
			if e != nil {
				return e
			}
			var same bool
			e = tx.QueryRow(ctx, `SELECT proof_key=$2 AND remote_id=$3 AND proof=$4 AND proof_sha256=$5 FROM dubbing_source_geometry WHERE job_id=$1`, w.ID, key, remote, proof, proofSHA).Scan(&same)
			if e != nil || !same {
				return ErrConflict
			}
			return nil
		})
		if err != nil {
			return Project{}, err
		}
	}
	if shaHex(proof) != proofSHA {
		return Project{}, ErrConflict
	}
	if _, err = validateSourceGeometry(proof, w.Project); err != nil {
		return Project{}, err
	}
	if !ack {
		state, e := b.Client.status(ctx, remote)
		if e != nil {
			return Project{}, fmt.Errorf("%w: %v", errDubbingAckPending, e)
		}
		if state.ID != remote {
			return Project{}, ErrConflict
		}
		if state.State == "succeeded" {
			if err = b.Client.action(ctx, remote, "ack"); err != nil {
				return Project{}, fmt.Errorf("%w: %v", errDubbingAckPending, err)
			}
		} else if state.State != "acknowledged" {
			return Project{}, ErrConflict
		}
		_, err = b.Store.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
			if p.Version != w.Version || p.Generation != w.Generation {
				return ErrConflict
			}
			ok, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
			if e != nil || !ok {
				return ErrConflict
			}
			tag, e := tx.Exec(ctx, `UPDATE dubbing_source_geometry SET acknowledged=true WHERE job_id=$1 AND proof_key=$2 AND remote_id=$3 AND proof_sha256=$4`, w.ID, key, remote, proofSHA)
			if e != nil || tag.RowsAffected() != 1 {
				return ErrConflict
			}
			return nil
		})
		if err != nil {
			return Project{}, fmt.Errorf("%w: %v", errDubbingAckPending, err)
		}
	}
	return effectiveDirectProject(ctx, b.Store.DB, w, w.Project, pin)
}
