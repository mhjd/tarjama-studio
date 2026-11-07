package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type dropAudioHandoffResponse struct {
	base    http.RoundTripper
	dropped bool
}

type dropAudioDeleteResponse struct {
	base    http.RoundTripper
	dropped bool
}

type dropAudioCancelResponse struct {
	base    http.RoundTripper
	dropped bool
}

func (d *dropAudioCancelResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := d.base.RoundTrip(r)
	if err == nil && !d.dropped && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/handoff/cancel") && resp.StatusCode == 200 {
		d.dropped = true
		resp.Body.Close()
		return nil, errors.New("synthetic lost cancel response")
	}
	return resp, err
}

func (d *dropAudioDeleteResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := d.base.RoundTrip(r)
	if err == nil && !d.dropped && r.Method == "DELETE" && resp.StatusCode == 200 {
		d.dropped = true
		resp.Body.Close()
		return nil, errors.New("synthetic lost delete response")
	}
	return resp, err
}

func (d *dropAudioHandoffResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := d.base.RoundTrip(r)
	if err == nil && !d.dropped && r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/handoff") && resp.StatusCode == 200 {
		d.dropped = true
		resp.Body.Close()
		return nil, errors.New("synthetic lost handoff response")
	}
	return resp, err
}

func TestAudioHandoffReceiptAndFile(t *testing.T) {
	root := t.TempDir()
	data := []byte("synthetic flac")
	sum := sha256.Sum256(data)
	fp := inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
	manifest := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(root, "remote.flac"), data, 0400); err != nil {
		t.Fatal(err)
	}
	if name, err := verifyAudioHandoff(root, "remote", fp); err != nil || name != "remote.flac" {
		t.Fatal("file", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			w.WriteHeader(200)
			return
		}
		_ = json.NewEncoder(w).Encode(audioHandoffReceipt{JobID: "remote", Name: "remote.flac", Size: fp.Size, SHA256: fp.SHA256, ManifestSHA256: manifest, Samples: 48000})
	}))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	if _, err := c.audioHandoff(context.Background(), "remote", true, fp, manifest, 48000); err != nil {
		t.Fatal("receipt", err)
	}
	if _, err := c.audioHandoff(context.Background(), "remote", false, fp, manifest, 48001); err == nil {
		t.Fatal("wrong samples accepted")
	}
	if err := os.Remove(filepath.Join(root, "remote.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", filepath.Join(root, "remote.flac")); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyAudioHandoff(root, "remote", fp); err == nil {
		t.Fatal("symlink accepted")
	}
}

func TestAudioHandoffCommitFencesProjectAndLease(t *testing.T) {
	ctx := context.Background()
	s, owner, p, _, pins := pinFixture(t)
	w := pinDubbingWork(t, s, owner, p)
	if _, err := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); err != nil {
		t.Fatal(err)
	}
	w.Recipe = directDubbingRecipe
	r := &pinFixtureRenderer{}
	u, err := (PinnedDubbingExecutor{Pins: pins, Renderer: r}).Prepare(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	pin := r.key
	t.Cleanup(func() {
		_ = pins.RequestRetirement(context.Background(), pin)
		_, _ = pins.Advance(context.Background(), pin)
	})
	cp := u.Checkpoint()
	cp.ArtifactSHA256 = strings.Repeat("c", 64)
	cp.AudioMS = 1000
	if err = s.RecordDubbingUnit(ctx, w, cp, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin, AudioMS: 1000}, time.Second); err != nil {
		t.Fatal(err)
	}
	w, err = s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("audio test")
	sum := sha256.Sum256(data)
	in := audioHandoffIntent{Key: "onepass-tar-test", Remote: "remote", Pin: pin, Manifest: strings.Repeat("a", 64), Samples: 48000, Output: inputFingerprint{Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}}
	if err = s.prepareAudioHandoff(ctx, w, in); err != nil {
		t.Fatal(err)
	}
	if err = s.prepareAudioHandoff(ctx, w, in); err != nil {
		t.Fatal("replay", err)
	}
	root := t.TempDir()
	if err = os.WriteFile(filepath.Join(root, "remote.flac"), data, 0400); err != nil {
		t.Fatal(err)
	}
	remoteState := "succeeded"
	created := 0
	deleted := 0
	cancelled := 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/handoff/cancel"):
			cancelled++
			out.WriteHeader(200)
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/handoff"):
			created++
			out.WriteHeader(200)
		case req.Method == "GET" && strings.HasSuffix(req.URL.Path, "/handoff"):
			_ = json.NewEncoder(out).Encode(audioHandoffReceipt{JobID: in.Remote, Name: in.Remote + ".flac", Size: in.Output.Size, SHA256: in.Output.SHA256, ManifestSHA256: in.Manifest, Samples: in.Samples})
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/ack"):
			remoteState = "acknowledged"
			out.WriteHeader(200)
		case req.Method == "DELETE" && strings.HasSuffix(req.URL.Path, "/handoff"):
			deleted++
			out.WriteHeader(200)
		case req.Method == "GET":
			remote := in.Remote
			if strings.Contains(req.URL.Path, "pending-remote") {
				remote = "pending-remote"
			}
			_ = json.NewEncoder(out).Encode(remoteOperation{ID: remote, State: remoteState})
		default:
			out.WriteHeader(404)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	original := client.HTTP.Transport
	drop := &dropAudioHandoffResponse{base: original}
	client.HTTP.Transport = drop
	if _, err = client.audioHandoff(ctx, in.Remote, true, in.Output, in.Manifest, in.Samples); err == nil || !drop.dropped {
		t.Fatal("handoff response was not lost")
	}
	client.HTTP.Transport = original
	if _, err = client.audioHandoff(ctx, in.Remote, true, in.Output, in.Manifest, in.Samples); err != nil || created != 2 {
		t.Fatal("handoff replay", err)
	}
	if _, err = verifyAudioHandoff(root, in.Remote, in.Output); err != nil {
		t.Fatal(err)
	}
	broker := &brokerComposeAudio{Store: s, Client: client, AudioDeliveryRoot: root}
	if _, err = broker.ackAudioHandoff(ctx, in, root); err == nil || remoteState != "succeeded" {
		t.Fatal("pending handoff acknowledged")
	}
	if _, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err = s.commitAudioHandoff(ctx, w, in); err == nil {
		t.Fatal("stale project committed")
	}
	if _, err = s.Mutate(ctx, owner, p.ID, func(q *Project, _ pgx.Tx) error { q.Version--; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.commitAudioHandoff(ctx, w, in); err == nil {
		t.Fatal("expired lease committed")
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET lease_until=now()+interval '2 minutes' WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.commitAudioHandoff(ctx, w, in); err != nil {
		t.Fatal("commit", err)
	}
	ackDrop := &liveDropAckResponse{base: original}
	client.HTTP.Transport = ackDrop
	if _, err = broker.ackAudioHandoff(ctx, in, root); err == nil || !ackDrop.dropped {
		t.Fatal("ACK response was not lost")
	}
	client.HTTP.Transport = original
	if err = broker.reconcileAudioHandoffAcks(ctx); err != nil {
		t.Fatal("ACK recovery", err)
	}
	var acknowledged bool
	if err = s.DB.QueryRow(ctx, `SELECT acknowledged FROM dubbing_audio_handoffs WHERE operation_key=$1`, in.Key).Scan(&acknowledged); err != nil || !acknowledged {
		t.Fatal("ACK not recorded", err)
	}
	var state string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_audio_handoffs WHERE operation_key=$1`, in.Key).Scan(&state); err != nil || state != "committed" {
		t.Fatal("state", err)
	}
	pending := in
	pending.Key = "onepass-tar-pending"
	pending.Remote = "pending-remote"
	if err = s.prepareAudioHandoff(ctx, w, pending); err != nil {
		t.Fatal("pending", err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, w.ID); err != nil {
		t.Fatal("cancel", err)
	}
	if err = s.scheduleObsoleteAudioHandoffs(ctx); err != nil {
		t.Fatal("schedule cleanup", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_audio_handoffs WHERE operation_key=$1`, pending.Key).Scan(&state); err != nil || state != "abort_requested" {
		t.Fatal("pending cancellation intent", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_audio_handoffs WHERE operation_key=$1`, in.Key).Scan(&state); err != nil || state != "delete_requested" {
		t.Fatal("committed deletion intent", err)
	}
	if err = s.commitAudioHandoff(ctx, w, pending); err == nil {
		t.Fatal("cancelled job committed")
	}
	cancelDrop := &dropAudioCancelResponse{base: original}
	client.HTTP.Transport = cancelDrop
	if err = broker.reconcileAudioHandoffAborts(ctx); err == nil || !cancelDrop.dropped {
		t.Fatal("cancel response was not lost")
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_audio_handoffs WHERE operation_key=$1`, pending.Key).Scan(&state); err != nil || state != "abort_requested" {
		t.Fatal("cancellation intent not retained", err)
	}
	client.HTTP.Transport = original
	if err = broker.reconcileAudioHandoffAborts(ctx); err != nil || cancelled != 2 {
		t.Fatal("cancellation retry", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state,acknowledged FROM dubbing_audio_handoffs WHERE operation_key=$1`, pending.Key).Scan(&state, &acknowledged); err != nil || state != "aborted" || !acknowledged {
		t.Fatal("cancellation or ACK not persisted", err)
	}
	deleteDrop := &dropAudioDeleteResponse{base: original}
	client.HTTP.Transport = deleteDrop
	if err = broker.reconcileAudioHandoffDeletes(ctx); err == nil || !deleteDrop.dropped {
		t.Fatal("delete response was not lost")
	}
	client.HTTP.Transport = original
	if err = broker.reconcileAudioHandoffDeletes(ctx); err != nil || deleted != 2 {
		t.Fatal("delete retry", err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_audio_handoffs WHERE operation_key=$1`, in.Key).Scan(&state); err != nil || state != "deleted" {
		t.Fatal("delete not persisted", err)
	}
}

func TestAudioHandoffDurationBoundary(t *testing.T) {
	if maxHandoffFLAC != 768<<20 || directVoiceLimit != maxHandoffFLAC || vadInputLimit != maxHandoffFLAC {
		t.Fatal("voice size limits do not match the qualified broker")
	}
	sha := strings.Repeat("a", 64)
	fp := inputFingerprint{Size: 1, SHA256: sha}
	receipt := audioHandoffReceipt{JobID: "remote", Name: "remote.flac", Size: 1, SHA256: sha, ManifestSHA256: sha, Samples: maxDubbingOutputSamples}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(receipt) }))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	if _, err := client.audioHandoff(context.Background(), "remote", false, fp, sha, maxDubbingOutputSamples); err != nil {
		t.Fatal(err)
	}
	receipt.Size = maxHandoffFLAC
	fp.Size = maxHandoffFLAC
	if _, err := client.audioHandoff(context.Background(), "remote", false, fp, sha, maxDubbingOutputSamples); err != nil {
		t.Fatal(err)
	}
	receipt.Size++
	fp.Size++
	if _, err := client.audioHandoff(context.Background(), "remote", false, fp, sha, maxDubbingOutputSamples); err == nil {
		t.Fatal("accepted output over 768 MiB")
	}
	receipt.Size, fp.Size = 1, 1
	receipt.Samples++
	if _, err := client.audioHandoff(context.Background(), "remote", false, fp, sha, maxDubbingOutputSamples+1); err == nil {
		t.Fatal("accepted output over eight hours")
	}
}
