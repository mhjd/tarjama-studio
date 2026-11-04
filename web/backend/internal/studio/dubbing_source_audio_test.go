package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSourceAudioCheckpointRecoveryBeforeAck(t *testing.T) {
	s, owner, p, _, pins := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	renderer := &pinFixtureRenderer{}
	unit, err := (PinnedDubbingExecutor{Pins: pins, Renderer: renderer}).Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	pin := renderer.key
	t.Cleanup(func() {
		_ = pins.RequestRetirement(context.Background(), pin)
		_, _ = pins.Advance(context.Background(), pin)
	})
	cp := unit.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	broker := newTestBroker(t)
	broker.loseCreate = true
	broker.vadStatus = true
	broker.execute = func(op *testOperation) []byte {
		if op.request.Profile == composeAudioProfile {
			op.outputs = map[string][]byte{"voice.flac": []byte("synthetic composed voice")}
			return nil
		}
		if op.request.Profile == dubbingVADProfile {
			return []byte(fmt.Sprintf(`{"version":1,"algorithm":"webrtcvad-mode2-energy50","input_sha256":"%s","duration_ms":4000,"regions":[[0,3900]]}`, digest(op.inputs["voice.flac"])))
		}
		if op.request.Profile == sourceWindowProfile {
			var m sourceWindowManifest
			if json.Unmarshal(op.inputs["manifest.json"], &m) != nil {
				t.Error("window manifest")
			}
			info, _ := json.Marshal(directWindowInfo{Version: 1, SourceSHA256: m.Source.SHA256, StartSample: m.StartSample, Samples: m.WindowSamples, DurationMS: m.WindowSamples / 48, FPS: "24/1"})
			op.outputs = map[string][]byte{"source.flac": []byte("synthetic window"), "source-info.json": info}
			return nil
		}
		op.outputs = map[string][]byte{"source.flac": []byte("synthetic flac"), "source-info.json": []byte(fmt.Sprintf(`{"version":1,"source_sha256":"%s","duration_ms":4000,"fps":"24/1"}`, w.Project.MediaIdentity.SHA256))}
		return nil
	}
	adapter := &brokerSourceAudio{Store: s, Client: broker.client, Root: t.TempDir(), Poll: time.Millisecond, AllowWindowQualification: true}
	blocked := *adapter
	blocked.AllowWindowQualification = false
	if _, e := blocked.PrepareWindow(ctx, w, pin, 0, 96000); e == nil {
		t.Fatal("unqualified window enabled")
	}
	if _, err = adapter.Prepare(ctx, w, pin); err == nil {
		t.Fatal("lost response did not fail")
	}
	result, err := adapter.Prepare(ctx, w, pin)
	if err != nil {
		t.Fatal("resume create", err)
	}
	again, err := adapter.Prepare(ctx, w, pin)
	if err != nil || again.remote != result.remote {
		t.Fatal("checkpoint recovery", err)
	}
	if err = os.Rename(result.Path, result.Path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err = result.Acknowledge(ctx); err == nil {
		t.Fatal("ack missing cache")
	}
	if err = adapter.ReconcileAcks(ctx); err == nil {
		t.Fatal("reconciler acknowledged missing cache")
	}
	if err = os.Rename(result.Path+".saved", result.Path); err != nil {
		t.Fatal(err)
	}
	if err = adapter.ReconcileAcks(ctx); err != nil {
		t.Fatal("recovery ack", err)
	}
	if err = result.Acknowledge(ctx); err != nil {
		t.Fatal("ack replay", err)
	}
	if _, err = adapter.Prepare(ctx, w, pin); err != nil {
		t.Fatal("acknowledged cache recovery", err)
	}
	vad := &BrokerDubbingVAD{Store: s, Client: broker.client, Root: t.TempDir(), Poll: time.Millisecond}
	prepared, regions, err := prepareDirectSource(ctx, adapter, vad, w, pin)
	if err != nil || prepared.remote != result.remote || len(regions.Regions) != 1 {
		t.Fatal("source then VAD", err)
	}
	preparedAgain, _, err := prepareDirectSource(ctx, adapter, vad, w, pin)
	if err != nil || preparedAgain.remote != result.remote {
		t.Fatal("source VAD resume", err)
	}
	window1, err := adapter.PrepareWindow(ctx, w, pin, 0, 96000)
	if err != nil {
		t.Fatal("first window", err)
	}
	window2, err := adapter.PrepareWindow(ctx, w, pin, 96000, 96000)
	if err != nil || window2.remote == window1.remote {
		t.Fatal("second window", err)
	}
	window1again, err := adapter.PrepareWindow(ctx, w, pin, 0, 96000)
	if err != nil || window1again.remote != window1.remote {
		t.Fatal("window replay", err)
	}
	if err = window1.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
	if err = window2.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
	takePath := t.TempDir() + "/take.wav"
	if err = os.WriteFile(takePath, []byte("synthetic take"), 0600); err != nil {
		t.Fatal(err)
	}
	takeFP, err := fingerprint(takePath, 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	takes := []directTakeCheckpoint{{AudioPath: takePath, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: takeFP.SHA256}}, {AudioPath: takePath, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: takeFP.SHA256}}, {AudioPath: takePath, Audio: DubbingCheckpoint{AudioMS: 1000, ArtifactSHA256: takeFP.SHA256}}}
	manifest, err := buildAudioComposeManifest(takes, []directPlacement{{VoiceStart: 100, End: 1150}, {VoiceStart: 1200, End: 2250}, {VoiceStart: 2300, End: 3350}}, 4000)
	if err != nil {
		t.Fatal(err)
	}
	composer := &brokerComposeAudio{Store: s, Client: broker.client, Root: t.TempDir(), Work: w, PinID: pin, Poll: time.Millisecond}
	broker.loseCreate = true
	if _, _, err = composer.Compose(ctx, manifest, takes); err == nil {
		t.Fatal("lost compose response accepted")
	}
	voice, fp, err := composer.Compose(ctx, manifest, takes)
	if err != nil {
		t.Fatal("compose recovery", err)
	}
	againVoice, againFP, err := composer.Compose(ctx, manifest, takes)
	if err != nil || againVoice != voice || againFP != fp {
		t.Fatal("compose replay", err)
	}
	if err = os.WriteFile(voice, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = composer.Compose(ctx, manifest, takes); err == nil {
		t.Fatal("modified voice accepted")
	}
}
