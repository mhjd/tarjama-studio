package studio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// Qualification-only transport. Inputs must already be produced by a trusted
// checkpoint builder; this type does not establish their provenance.
type directRenderInputs struct{ Voice, Subtitles, Manifest string }

func (s *Store) submitDirectRender(ctx context.Context, client *IsolatedClient, w DubbingWork, pinID string, input directRenderInputs) (dubbingRemote, error) {
	var empty dubbingRemote
	if client == nil {
		return empty, ErrConflict
	}
	req, err := s.preparePinnedDirectRequest(ctx, w, pinID)
	if err != nil {
		return empty, err
	}
	voice, err := fingerprint(input.Voice, directVoiceLimit)
	if err != nil {
		return empty, err
	}
	ass, err := fingerprint(input.Subtitles, directASSLimit)
	if err != nil {
		return empty, err
	}
	manifestFP, err := fingerprint(input.Manifest, directManifestLimit)
	if err != nil {
		return empty, err
	}
	raw, err := os.ReadFile(input.Manifest)
	if err != nil {
		return empty, err
	}
	if _, err = validateDirectManifest(raw, w.Project, voice, ass); err != nil {
		return empty, err
	}
	inputs := map[string]inputFingerprint{"voice.flac": voice, "subtitles.ass": ass, "manifest.json": manifestFP}
	definition, err := json.Marshal(struct {
		Request pinnedDirectRequest         `json:"request"`
		Inputs  map[string]inputFingerprint `json:"inputs"`
	}{req, inputs})
	if err != nil {
		return empty, err
	}
	_, err = s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error {
		if p.Version != w.Version || p.Generation != w.Generation || !currentMediaIdentity(*p) || p.MediaIdentity.SHA256 != req.PinSHA256 {
			return ErrConflict
		}
		valid, e := lockPinJob(ctx, tx, w.ID, w.Owner, w.ProjectID, w.Lease, w.Version, w.Generation)
		if e != nil || !valid {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, req.Key, w.ID, definition)
		if e != nil {
			return e
		}
		var same bool
		e = tx.QueryRow(ctx, `SELECT job_id=$2 AND definition=$3 FROM dubbing_direct_submissions WHERE operation_key=$1`, req.Key, w.ID, definition).Scan(&same)
		if e != nil || !same {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	if err = s.recordDubbingOperation(ctx, w, req.Key, req.Profile); err != nil {
		return empty, err
	}
	var remote remoteOperation
	if err = client.json(ctx, "POST", "/v1/jobs", req, &remote); err != nil {
		return empty, err
	}
	if _, err = operationPath(remote.ID); err != nil {
		return empty, err
	}
	if err = s.recordDubbingRemote(ctx, w, req.Key, remote.ID); err != nil {
		return empty, err
	}
	base, _ := operationPath(remote.ID)
	paths := map[string]string{"voice.flac": input.Voice, "subtitles.ass": input.Subtitles, "manifest.json": input.Manifest}
	for {
		var state dubbingRemote
		if err = client.json(ctx, "GET", base, nil, &state); err != nil {
			return empty, err
		}
		if state.ID != remote.ID {
			return empty, errors.New("Entrées du rendu différentes")
		}
		for name, fp := range state.Inputs {
			if expected, ok := inputs[name]; !ok || expected != fp {
				return empty, errors.New("Entrées du rendu différentes")
			}
		}
		if state.State != "staging" && currentInputsMismatch(inputs, state.Inputs) {
			return empty, errors.New("Entrées du rendu incomplètes")
		}
		if state.State == "staging" {
			for name, path := range paths {
				if _, ok := state.Inputs[name]; ok {
					continue
				}
				if err = client.upload(ctx, remote.ID, name, path, inputs[name]); err != nil {
					return empty, err
				}
			}
			if !s.HeartbeatDubbing(ctx, w) {
				return empty, errDubbingLeaseLost
			}
			if err = client.action(ctx, remote.ID, "start"); err != nil {
				return empty, err
			}
		} else if state.State == "succeeded" {
			return state, nil
		} else if !dubbingRemotePending(state.State) {
			return empty, errors.New("Rendu direct interrompu")
		}
		select {
		case <-ctx.Done():
			return empty, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
