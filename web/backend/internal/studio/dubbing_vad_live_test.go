package studio

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Explicit qualification only. The two FLAC fixtures are synthetic output of
// an already completed Qwen test; no model calls or real user media are made.
func TestBrokerDubbingVADLiveRecovery(t *testing.T) {
	if os.Getenv("TARJAMA_LOCAL_VAD_TEST") != "1" {
		t.Skip("explicit isolated VAD qualification required")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("test credentials unavailable")
	}
	client, err := NewIsolatedMTLSClient("https://127.0.0.1:40004", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("TARJAMA_VAD_FIXTURE_DIR")
	if root == "" {
		t.Fatal("fixture directory required")
	}
	for _, sample := range []struct {
		name     string
		duration int64
		speech   bool
	}{{"voice-seekable.flac", 11360, true}, {"voice.flac", 11360, true}, {"silence.flac", 2000, false}} {
		t.Run(sample.name, func(t *testing.T) {
			s, owner, p, _, pins := pinFixture(t)
			ctx := context.Background()
			w := pinDubbingWork(t, s, owner, p)
			if _, e := s.DB.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE id=$1`, w.ID, directDubbingRecipe); e != nil {
				t.Fatal(e)
			}
			w.Recipe = directDubbingRecipe
			renderer := &pinFixtureRenderer{}
			unit, e := (PinnedDubbingExecutor{Pins: pins, Renderer: renderer}).Prepare(ctx, w)
			if e != nil {
				t.Fatal(e)
			}
			pin := renderer.key
			t.Cleanup(func() {
				_ = pins.RequestRetirement(context.Background(), pin)
				_, _ = pins.Advance(context.Background(), pin)
			})
			cp := unit.Checkpoint()
			cp.ArtifactSHA256 = strings.Repeat("c", 64)
			if e = s.RecordDubbingUnit(ctx, w, cp, time.Second); e != nil {
				t.Fatal(e)
			}
			w, e = s.ClaimDubbing(ctx)
			if e != nil {
				t.Fatal(e)
			}
			if e = s.RecordDubbingUnit(ctx, w, DubbingCheckpoint{ArtifactSHA256: strings.Repeat("d", 64), SourcePinID: pin}, time.Second); e != nil {
				t.Fatal(e)
			}
			w, e = s.ClaimDubbing(ctx)
			if e != nil || w.Phase != "assemble" {
				t.Fatal("assemble not ready", e)
			}
			work := w
			t.Cleanup(func() {
				// On failures, preserve diagnostic output privately before any ACK.
				cleanupCtx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
				defer cancel()
				rows, e := s.DB.Query(cleanupCtx, `SELECT key,remote_id FROM dubbing_operations WHERE job_id=$1 AND profile=$2`, work.ID, dubbingVADProfile)
				if e != nil {
					t.Errorf("VAD cleanup query: %v", e)
					return
				}
				type item struct{ key, id string }
				var all []item
				for rows.Next() {
					var x item
					if e = rows.Scan(&x.key, &x.id); e != nil {
						break
					}
					all = append(all, x)
				}
				rows.Close()
				for _, x := range all {
					// Survives the temporary PostgreSQL schema if the broker is down.
					journal := filepath.Join(root, "pending-vad-"+x.key+".json")
					saveJournal := func() error {
						data, e := json.Marshal(map[string]string{"key": x.key, "remote_id": x.id, "profile": dubbingVADProfile})
						if e != nil {
							return e
						}
						f, e := os.OpenFile(journal, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
						if e != nil {
							return e
						}
						if _, e = f.Write(data); e == nil {
							e = f.Sync()
						}
						closeErr := f.Close()
						if e != nil {
							return e
						}
						return closeErr
					}
					if e = saveJournal(); e != nil {
						t.Errorf("VAD cleanup journal unavailable")
						continue
					}
					if x.id == "" {
						op, createErr := client.create(cleanupCtx, operationRequest{Key: x.key, Profile: dubbingVADProfile, Params: map[string]string{}})
						if createErr != nil {
							t.Errorf("VAD remote recovery failed")
							continue
						}
						x.id = op.ID
						if e = saveJournal(); e != nil {
							t.Errorf("VAD cleanup journal update failed")
							continue
						}
					}
					state, statusErr := client.status(cleanupCtx, x.id)
					if statusErr != nil {
						t.Errorf("VAD status unavailable")
						continue
					}
					if state.State == "failed" {
						resp, diagErr := client.do(cleanupCtx, "GET", "/v1/jobs/"+x.id+"/diagnostics", nil, 0, nil)
						if diagErr != nil {
							t.Errorf("VAD diagnostic unavailable before ACK")
							continue
						}
						data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32769))
						resp.Body.Close()
						if readErr != nil || len(data) > 32768 {
							t.Errorf("VAD diagnostic invalid before ACK")
							continue
						}
						target := filepath.Join(root, "diagnostic-"+x.id+".txt")
						if writeErr := os.WriteFile(target, data, 0600); writeErr != nil {
							t.Errorf("VAD diagnostic not saved before ACK")
							continue
						}
					}
					if !remoteTerminal(state.State) {
						if e = client.action(cleanupCtx, x.id, "cancel"); e != nil {
							t.Errorf("VAD cancel failed")
							continue
						}
						for i := 0; i < 30; i++ {
							time.Sleep(500 * time.Millisecond)
							state, e = client.status(cleanupCtx, x.id)
							if e == nil && remoteTerminal(state.State) {
								break
							}
						}
					}
					if !remoteTerminal(state.State) {
						t.Errorf("VAD cleanup still pending")
						continue
					}
					if state.State != "acknowledged" {
						if e = client.action(cleanupCtx, x.id, "ack"); e != nil {
							t.Errorf("VAD ACK cleanup failed")
							continue
						}
					}
					if e = os.Remove(journal); e != nil {
						t.Errorf("VAD cleanup journal removal failed")
					}
				}
			})
			vad := &BrokerDubbingVAD{Store: s, Client: client, Root: t.TempDir(), Poll: 100 * time.Millisecond}
			first, e := vad.Prepare(ctx, w, pin, "voice", filepath.Join(root, sample.name), sample.duration)
			if e != nil {
				t.Fatal("VAD prepare", e)
			}
			if (len(first.Result.Regions) > 0) != sample.speech || first.Result.DurationMS != sample.duration {
				t.Fatal("unexpected speech regions or duration")
			}
			again, e := vad.Prepare(ctx, w, pin, "voice", filepath.Join(root, sample.name), sample.duration)
			if e != nil || again.RemoteID != first.RemoteID {
				t.Fatal("VAD recovery", e)
			}
			var n int
			if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_vad_checkpoints WHERE job_id=$1 AND NOT acknowledged`, w.ID).Scan(&n); e != nil || n != 1 {
				t.Fatal("checkpoint not durable", e)
			}
			// Reconciliation must not ACK the only good copy if local cache vanished.
			saved := first.Path + ".saved"
			if e = os.Rename(first.Path, saved); e != nil {
				t.Fatal(e)
			}
			if e = s.ReconcileDubbingVADAcks(ctx, client, vad.Root); e == nil {
				t.Fatal("missing local VAD was acknowledged")
			}
			state, e := client.status(ctx, first.RemoteID)
			if e != nil || state.State != "succeeded" {
				t.Fatal("remote copy not preserved", e)
			}
			if e = os.Rename(saved, first.Path); e != nil {
				t.Fatal(e)
			}
			// Simulate crash after broker ACK and before recording it locally.
			if e = client.action(ctx, first.RemoteID, "ack"); e != nil {
				t.Fatal("ACK", e)
			}
			if e = s.ReconcileDubbingVADAcks(ctx, client, vad.Root); e != nil {
				t.Fatal("ACK recovery", e)
			}
			if e = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_vad_checkpoints WHERE job_id=$1 AND acknowledged`, w.ID).Scan(&n); e != nil || n != 1 {
				t.Fatal("ACK not reconciled", e)
			}
			reused, e := vad.Prepare(ctx, w, pin, "voice", filepath.Join(root, sample.name), sample.duration)
			if e != nil || reused.RemoteID != first.RemoteID {
				t.Fatal("acknowledged checkpoint not recovered", e)
			}
			if e = reused.Acknowledge(ctx); e != nil {
				t.Fatal("repeated ACK not idempotent", e)
			}
			if e = os.WriteFile(first.Path, []byte("tampered"), 0600); e != nil {
				t.Fatal(e)
			}
			if _, e = vad.Prepare(ctx, w, pin, "voice", filepath.Join(root, sample.name), sample.duration); e == nil {
				t.Fatal("altered VAD checkpoint accepted")
			}
		})
	}
}
