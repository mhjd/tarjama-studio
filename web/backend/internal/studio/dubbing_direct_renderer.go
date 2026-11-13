package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
)

// brokerDirectRenderer is constructed explicitly for isolated qualification;
// it is not configured or started by the public application.
type brokerDirectRenderer struct {
	Store                                               *Store
	Client                                              *IsolatedClient
	Source                                              *brokerSourceAudio
	VAD                                                 *BrokerDubbingVAD
	ComposeRoot, CheckpointRoot, OutputRoot, Quarantine string
	// Only an explicitly constructed qualification worker may use the
	// separately provisioned, sealed read-only FLAC delivery mount.
	AudioDeliveryRoot string
}

func writeDirectInput(dir, name string, data []byte) (string, inputFingerprint, error) {
	var empty inputFingerprint
	if name != "subtitles.ass" && name != "manifest.json" {
		return "", empty, ErrConflict
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", empty, err
	}
	path := filepath.Join(dir, name)
	sum := sha256.Sum256(data)
	want := inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		got, e := fingerprint(path, 16<<20)
		if e != nil || got != want {
			return "", empty, ErrConflict
		}
		return path, want, nil
	}
	if err != nil {
		return "", empty, err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", empty, err
	}
	if err = syncDirectory(dir); err != nil {
		return "", empty, err
	}
	return path, want, nil
}

func (r *brokerDirectRenderer) PreparePinned(ctx context.Context, w DubbingWork, pinID string) (PreparedDubbingUnit, error) {
	if r == nil || r.Store == nil || r.Client == nil || r.Source == nil || r.VAD == nil || r.ComposeRoot == "" || r.CheckpointRoot == "" || r.OutputRoot == "" || r.Quarantine == "" || w.Phase != "assemble" {
		return nil, ErrConflict
	}
	project, err := r.projectWithSourceGeometry(ctx, w, pinID)
	if err != nil {
		return nil, err
	}
	w.Project = project
	takes, err := r.Store.loadDirectTakeCheckpoints(ctx, w, pinID, r.CheckpointRoot)
	if err != nil {
		return nil, err
	}
	composer := &brokerComposeAudio{Store: r.Store, Client: r.Client, Root: r.ComposeRoot, Work: w, PinID: pinID, AudioDeliveryRoot: r.AudioDeliveryRoot}
	var built directBuiltAudio
	var fpsString string
	if r.AudioDeliveryRoot != "" {
		if !r.Source.AllowWindowQualification {
			return nil, ErrConflict
		}
		samples := min(w.Project.Duration, int64(2000)) * 48
		window, e := buildSourceWindowManifest(w.Project, 0, samples)
		if e != nil {
			return nil, e
		}
		source, e := r.Source.PrepareWindow(ctx, w, pinID, 0, samples)
		if e != nil {
			return nil, e
		}
		if e = source.Acknowledge(ctx); e != nil {
			return nil, fmt.Errorf("%w: %v", errDubbingAckPending, e)
		}
		info, e := validateDirectWindowInfo(source.Info, w.Project, window)
		if e != nil {
			return nil, e
		}
		fpsString = info.FPS
		regions, e := prepareLongSourceVAD(ctx, r.Source, r.VAD, w, pinID)
		if e != nil {
			return nil, e
		}
		plan, e := planLongDirect(w.Project, w.Paragraphs, takes, fpsString, regions)
		if e != nil {
			return nil, e
		}
		manifest, files, e := composer.prepareVariableBatches(ctx, takes, plan.Placements, plan.OutputMS)
		if e != nil {
			return nil, e
		}
		voicePath, voice, e := composer.prepareTarAudio(ctx, manifest, files)
		if e != nil {
			return nil, e
		}
		activity, e := r.VAD.Prepare(ctx, w, pinID, "voice", voicePath, plan.OutputMS)
		if e != nil {
			return nil, e
		}
		if e = activity.Acknowledge(ctx); e != nil {
			return nil, fmt.Errorf("%w: %v", errDubbingAckPending, e)
		}
		built, err = finaliseLongDirect(ctx, w.Project, w.Paragraphs, plan, voicePath, voice, activity.Result)
	} else {
		source, e := r.Source.Prepare(ctx, w, pinID)
		if e != nil {
			return nil, e
		}
		if e = source.Acknowledge(ctx); e != nil {
			return nil, e
		}
		services := brokerDirectAudioServices{VAD: r.VAD, Work: w, PinID: pinID, ComposeTake: composer.Compose}
		built, err = buildDirectAudioPlan(ctx, w.Project, w.Paragraphs, takes, source.Info, source.Path, source.FLAC, services)
		info, e := validateDirectSourceInfo(source.Info, w.Project)
		if e != nil {
			return nil, e
		}
		fpsString = info.FPS
	}
	if err != nil {
		return nil, err
	}
	key, err := dubbingOperationKey(w)
	if err != nil {
		return nil, err
	}
	artifactDir, err := r.Store.privateAssemblyArtifactDirectory(ctx, w, key)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(r.OutputRoot, artifactDir)
	assPath, assFP, err := writeDirectInput(dir, "subtitles.ass", []byte(built.ASS))
	if err != nil {
		return nil, err
	}
	manifest := directManifest{Version: 1, Source: inputFingerprint{Size: w.Project.MediaIdentity.Size, SHA256: w.Project.MediaIdentity.SHA256}, Voice: built.Voice, Subtitles: assFP, SourceMS: w.Project.Duration, OutputMS: built.OutputMS, FPS: fpsString, Width: w.Project.Width, Height: w.Project.Height, Pieces: built.Pieces, Windows: built.Windows}
	raw, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}
	manifestPath, _, err := writeDirectInput(dir, "manifest.json", raw)
	if err != nil {
		return nil, err
	}
	remote, err := r.Store.submitDirectRender(ctx, r.Client, w, pinID, directRenderInputs{Voice: built.VoicePath, Subtitles: assPath, Manifest: manifestPath})
	if err != nil {
		return nil, err
	}
	output := remote.Outputs["result.mp4"]
	if output.Size <= 0 || output.Size > 8<<30 || !validSHA(output.SHA256) {
		return nil, ErrConflict
	}
	fps, ok := new(big.Rat).SetString(fpsString)
	if !ok {
		return nil, ErrConflict
	}
	n, _ := new(big.Rat).Mul(fps, big.NewRat(built.OutputMS, 1000)).Float64()
	idhash := sha256.Sum256([]byte("direct-publication/" + key))
	publication := hex.EncodeToString(idhash[:16])
	intent := directPublicationIntent{ID: publication, RenderKey: key, RemoteJobID: remote.ID, PinID: pinID, Manifest: raw, Voice: built.Voice, Subtitles: assFP, Output: output, OutputMS: built.OutputMS, OutputFrames: int64(math.RoundToEven(n))}
	return directPublicationUnit{Store: r.Store, Intent: intent, Quarantine: r.Quarantine, Broker: r.Client, Ack: func(c context.Context) error { return r.Client.action(c, remote.ID, "ack") }}, nil
}
