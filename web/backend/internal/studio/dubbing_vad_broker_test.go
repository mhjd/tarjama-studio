package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidateVADBindsAudioAndChecksRegions(t *testing.T) {
	sha := strings.Repeat("a", 64)
	makeJSON := func(hash, regions string) []byte {
		return []byte(fmt.Sprintf(`{"version":1,"algorithm":"webrtcvad-mode2-energy50","input_sha256":"%s","duration_ms":1000,"regions":%s}`, hash, regions))
	}
	for _, regions := range []string{`[]`, `[[0,300],[330,990]]`} {
		if _, err := validateVAD(makeJSON(sha, regions), sha, 1000); err != nil {
			t.Fatal("valid regions refused", err)
		}
	}
	for _, regions := range []string{`null`, `[[100,300],[200,400]]`, `[[0,1100]]`, `[[5,5]]`, `[[0,2,3]]`} {
		if _, err := validateVAD(makeJSON(sha, regions), sha, 1000); err == nil {
			t.Fatal("invalid regions accepted", regions)
		}
	}
	if _, err := validateVAD(makeJSON(strings.Repeat("b", 64), `[]`), sha, 1000); err == nil {
		t.Fatal("wrong input accepted")
	}
	raw := strings.Replace(string(makeJSON(sha, `[]`)), `"version":1`, `"version":1,"version":1`, 1)
	if _, err := validateVAD([]byte(raw), sha, 1000); err == nil {
		t.Fatal("ambiguous JSON accepted")
	}
}

func TestVADCheckpointRecoveryDoesNotAcknowledgeMissingCache(t *testing.T) {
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
	if err != nil || w.Phase != "assemble" {
		t.Fatal("assemble", err)
	}
	broker := newTestBroker(t)
	client := broker.client
	broker.vadStatus = true
	broker.execute = func(op *testOperation) []byte {
		return []byte(fmt.Sprintf(`{"version":1,"algorithm":"webrtcvad-mode2-energy50","input_sha256":"%s","duration_ms":1000,"regions":[[0,900]]}`, digest(op.inputs["voice.flac"])))
	}
	path := filepath.Join(t.TempDir(), "voice.flac")
	if err = os.WriteFile(path, []byte("synthetic flac bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	vad := &BrokerDubbingVAD{Store: s, Client: client, Root: t.TempDir(), Poll: time.Millisecond}
	first, err := vad.Prepare(ctx, w, pin, "voice", path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	again, err := vad.Prepare(ctx, w, pin, "voice", path, 1000)
	if err != nil || again.RemoteID != first.RemoteID {
		t.Fatal("resume reran VAD", err)
	}
	saved := first.Path + ".saved"
	if err = os.Rename(first.Path, saved); err != nil {
		t.Fatal(err)
	}
	if err = first.Acknowledge(ctx); err == nil {
		t.Fatal("missing cache acknowledged")
	}
	if err = s.ReconcileDubbingVADAcks(ctx, client, vad.Root); err == nil {
		t.Fatal("reconciliation acknowledged missing cache")
	}
	if broker.jobs[first.RemoteID].acks != 0 {
		t.Fatal("remote copy discarded")
	}
	if err = os.Rename(saved, first.Path); err != nil {
		t.Fatal(err)
	}
	if err = client.action(ctx, first.RemoteID, "ack"); err != nil {
		t.Fatal(err)
	}
	if err = s.ReconcileDubbingVADAcks(ctx, client, vad.Root); err != nil {
		t.Fatal(err)
	}
	reused, err := vad.Prepare(ctx, w, pin, "voice", path, 1000)
	if err != nil || reused.RemoteID != first.RemoteID {
		t.Fatal("acknowledged cache not reused", err)
	}
	if err = reused.Acknowledge(ctx); err != nil {
		t.Fatal("ACK not idempotent", err)
	}
	if err = os.WriteFile(first.Path, []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = vad.Prepare(ctx, w, pin, "voice", path, 1000); err == nil {
		t.Fatal("altered cache accepted")
	}
}

func TestFailedVADIsNotAcknowledgedBeforeDiagnostics(t *testing.T) {
	s, owner, p, _, pins := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	broker := newTestBroker(t)
	client := broker.client
	key := "vad-" + strings.Repeat("a", 64)
	if err := s.recordDubbingOperation(ctx, w, key, dubbingVADProfile); err != nil {
		t.Fatal(err)
	}
	remote, err := client.create(ctx, operationRequest{Key: key, Profile: dubbingVADProfile, Params: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingRemote(ctx, w, key, remote.ID); err != nil {
		t.Fatal(err)
	}
	broker.mu.Lock()
	broker.jobs[remote.ID].state = "failed"
	broker.mu.Unlock()
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
		t.Fatal(err)
	}
	var reason string
	var retired, retryScheduled bool
	if err = s.DB.QueryRow(ctx, `SELECT reconcile_error,retired,next_reconcile_at>now() FROM dubbing_operations WHERE key=$1`, key).Scan(&reason, &retired, &retryScheduled); err != nil {
		t.Fatal(err)
	}
	if reason != "reconciliation_pending" || retired || !retryScheduled {
		t.Fatal("failed VAD diagnostics were not retained for reconciliation", reason, retired, retryScheduled)
	}
	broker.mu.Lock()
	acks := broker.jobs[remote.ID].acks
	broker.mu.Unlock()
	if acks != 0 {
		t.Fatal("diagnostic erased before collection")
	}
	_ = pins
}

// A cancelled VAD checkpoint may have lost its local cache. It must neither
// block reconciliation of active work nor trigger a blind remote ACK.
func TestCancelledVADDoesNotBlockActiveReconciliation(t *testing.T) {
	s, owner, p, _, _ := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	_, err := s.DB.Exec(ctx, `INSERT INTO dubbing_vad_checkpoints(operation_key,job_id,owner_id,project_id,ordinal,role,input_sha256,input_size,duration_ms,output_sha256,output_size,remote_id) VALUES($1,$2,$3,$4,0,'voice',$5,1,1000,$5,1,'unavailable-remote')`, "vad-"+strings.Repeat("a", 64), w.ID, owner, p.ID, strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, w.ID); err != nil {
		t.Fatal(err)
	}
	broker := newTestBroker(t)
	if err = s.ReconcileDubbingVADAcks(ctx, broker.client, t.TempDir()); err != nil {
		t.Fatal("obsolete VAD blocked worker", err)
	}
	var ack bool
	if err = s.DB.QueryRow(ctx, `SELECT acknowledged FROM dubbing_vad_checkpoints WHERE job_id=$1`, w.ID).Scan(&ack); err != nil || ack {
		t.Fatal("obsolete VAD incorrectly acknowledged", err)
	}
}

func TestVADOutputDurationBoundary(t *testing.T) {
	sha := strings.Repeat("a", 64)
	result := VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: sha, DurationMS: maxDubbingOutputMS, Regions: [][]int64{}}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := validateVAD(raw, sha, maxDubbingOutputMS); err != nil {
		t.Fatal(err)
	}
	if _, err := validateVAD(raw, sha, maxDubbingOutputMS+1); err == nil {
		t.Fatal("accepted output over four hours")
	}
}
