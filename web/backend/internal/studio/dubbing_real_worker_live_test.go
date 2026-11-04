package studio

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Preserve the isolated schema on failure so a pod restart does not erase
// checkpoint evidence. The admin must put PostgreSQL on a retained test volume.
func realConferenceStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("isolated PostgreSQL required")
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("isolated PostgreSQL unavailable")
	}
	schemaName := "test_" + id()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		admin.Close()
		t.Fatal("isolated schema unavailable")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		admin.Close()
		t.Fatal("isolated database configuration invalid")
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		admin.Close()
		t.Fatal("isolated database unavailable")
	}
	s := &Store{pool}
	if err = s.Migrate(ctx); err != nil {
		pool.Close()
		admin.Close()
		t.Fatal("isolated migration failed")
	}
	t.Cleanup(func() {
		pool.Close()
		if !t.Failed() {
			_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schemaName+" CASCADE")
		} else {
			t.Logf("isolated schema retained: %s", schemaName)
		}
		admin.Close()
	})
	return s
}

// TestRealConferenceWorkerLive uses an isolated DB and a private broker. It
// never loads an application project or runs a model. Takes must already have
// been generated for the exact worker paragraphs and retained privately.
func TestRealConferenceWorkerLive(t *testing.T) {
	if os.Getenv("TARJAMA_REAL_WORKER_LIVE") != "1" {
		t.Skip("explicit private qualification required")
	}
	fixtureDir, journal, output := os.Getenv("TARJAMA_REAL_FIXTURE"), os.Getenv("TARJAMA_REAL_JOURNAL"), os.Getenv("TARJAMA_REAL_OUTPUT")
	if fixtureDir == "" || journal == "" || output == "" {
		t.Fatal("private fixture, journal and output are required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	raw, err := os.ReadFile(filepath.Join(fixtureDir, "segments.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Segments []Segment `json:"segments"`
	}
	if err = json.Unmarshal(raw, &input); err != nil || len(input.Segments) != 16 {
		t.Fatal("invalid source segments")
	}
	groups, err := dubbingParagraphs(input.Segments)
	if err != nil || len(groups) != 2 {
		t.Fatal("unexpected worker paragraphs", err)
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("qualification identity unavailable")
	}
	client, err := NewIsolatedMTLSClient("https://10.42.0.1:40006", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := client.HTTP.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil {
		t.Fatal("invalid TLS transport")
	}
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	transport.TLSClientConfig.MinVersion = tls.VersionTLS13
	s := realConferenceStore(t)
	owner, p := fixture(t, s)
	const media = "sirat-62-146-qualification.mp4"
	const mediaSHA = "04dc19fdbdaf1c21e525e3f014583fb3654693e37866630bd67d9048a5253ce4"
	_, err = s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Media = media
		q.Width = 1920
		q.Height = 1080
		q.Duration = 84000
		q.Segments = input.Segments
		q.MediaIdentity = &MediaIdentity{Name: media, Size: 26159673, SHA256: mediaSHA, Generation: q.Generation}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		var original string
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		if e := enqueueDubbing(ctx, tx, owner, *q, original, "4482", "low"); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `UPDATE dubbing_jobs SET recipe=$2 WHERE project_id=$1`, q.ID, directDubbingRecipe)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pins := &SourcePinCoordinator{Store: s, Client: client}
	pin, err := pins.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(journal, 0700); err != nil {
		t.Fatal(err)
	}
	journalPath := filepath.Join(journal, "real-conference-"+pin+".json")
	if err = os.WriteFile(journalPath, []byte(`{"pin_id":"`+pin+`","job_id":"`+w.ID+`"}`), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if !t.Failed() {
			return
		}
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		rows, e := s.DB.Query(cleanupCtx, `SELECT key,remote_id,profile FROM dubbing_operations WHERE job_id=$1`, w.ID)
		if e != nil {
			t.Error("unable to preserve remote operation identities")
			return
		}
		defer rows.Close()
		operations := []map[string]string{}
		for rows.Next() {
			var key, remote, profile string
			if e = rows.Scan(&key, &remote, &profile); e != nil {
				t.Error("unable to preserve remote operation identity")
				return
			}
			operations = append(operations, map[string]string{"key": key, "remote_id": remote, "profile": profile})
		}
		if rows.Err() != nil {
			t.Error("unable to preserve remote operation identities")
			return
		}
		data, e := json.Marshal(map[string]any{"pin_id": pin, "job_id": w.ID, "operations": operations})
		if e != nil || os.WriteFile(journalPath, data, 0600) != nil {
			t.Error("unable to persist recovery journal")
		}
	}()
	if state, e := pins.Advance(ctx, pin); e != nil || state != "committed" {
		t.Fatal("pin not committed", e)
	}
	checkpointRoot := filepath.Join(journal, "checkpoints-"+pin)
	for i, group := range groups {
		take := filepath.Join(fixtureDir, "worker-take-0"+string(rune('1'+i)))
		var state struct {
			InputHashes struct {
				Text string `json:"text"`
			} `json:"input_hashes"`
			Tasks map[string]struct {
				Complete bool                        `json:"complete"`
				Outputs  map[string]inputFingerprint `json:"outputs"`
			} `json:"tasks"`
		}
		b, e := os.ReadFile(filepath.Join(take, "state.json"))
		if e != nil || json.Unmarshal(b, &state) != nil {
			t.Fatal("invalid campaign")
		}
		sum := sha256.Sum256([]byte(group.Text + "\n"))
		if state.InputHashes.Text != hex.EncodeToString(sum[:]) {
			t.Fatal("take text differs from worker paragraph")
		}
		var duration int64
		for _, phase := range []string{"synthesize", "align"} {
			if w.Phase != phase || w.Ordinal != i {
				t.Fatal("unexpected scheduler phase")
			}
			name, task, destination := "4482-qwen-audio.wav", "4482-qwen", "audio.wav"
			if phase == "align" {
				name, task, destination = "4482-whisper-alignment.json", "4482-whisper", "alignment.json"
			}
			payload, e := os.ReadFile(filepath.Join(take, name))
			if e != nil {
				t.Fatal(e)
			}
			fp := dubbingInputFingerprints(map[string][]byte{destination: payload})[destination]
			if !state.Tasks[task].Complete || state.Tasks[task].Outputs[destination] != fp {
				t.Fatal("unverified take output")
			}
			if phase == "synthesize" {
				var meta struct {
					Voice     string  `json:"voice_id"`
					SHA       string  `json:"audio_sha256"`
					Reference string  `json:"voice_sha256"`
					Recipe    string  `json:"recipe"`
					Seconds   float64 `json:"audio_seconds"`
				}
				m, e := os.ReadFile(filepath.Join(take, "4482-qwen-manifest.json"))
				if e != nil || json.Unmarshal(m, &meta) != nil || meta.Voice != "4482" || meta.SHA != fp.SHA256 || meta.Reference != "93fc6d6cfaf93382c9a841fd16f30130ac8051e1e273251aa3e89ec184494792" || meta.Recipe != "qwen-b11669-q4-v1" || meta.Seconds <= 0 || meta.Seconds >= 766.0/12.0 {
					t.Fatal("unverified voice manifest")
				}
				duration = int64(math.Round(meta.Seconds * 1000))
			} else if validateBrokerAlignment(payload, group.Text, duration) != nil {
				t.Fatal("unverified alignment")
			}
			key, e := dubbingOperationKey(w)
			if e != nil {
				t.Fatal(e)
			}
			dir := filepath.Join(checkpointRoot, key)
			if e = os.MkdirAll(dir, 0700); e != nil {
				t.Fatal(e)
			}
			f, e := os.OpenFile(filepath.Join(dir, destination), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			_, e = f.Write(payload)
			if e == nil {
				e = f.Sync()
			}
			closeErr := f.Close()
			if e != nil {
				t.Fatal(e)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
			if e = syncDirectory(dir); e != nil {
				t.Fatal(e)
			}
			cp := DubbingCheckpoint{ArtifactSHA256: fp.SHA256, SourcePinID: pin, AudioMS: duration}
			if e = s.RecordDubbingUnit(ctx, w, cp, time.Second); e != nil {
				t.Fatal(e)
			}
			w, e = s.ClaimDubbing(ctx)
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	if w.Phase != "assemble" {
		t.Fatal("worker not ready to assemble")
	}
	root := filepath.Join(journal, "work-"+pin)
	source := &brokerSourceAudio{Store: s, Client: client, Root: filepath.Join(root, "source"), Poll: time.Second, AllowWindowQualification: true}
	vad := &BrokerDubbingVAD{Store: s, Client: client, Root: filepath.Join(root, "vad"), Poll: time.Second}
	renderer := &brokerDirectRenderer{Store: s, Client: client, Source: source, VAD: vad, ComposeRoot: filepath.Join(root, "compose"), CheckpointRoot: checkpointRoot, OutputRoot: filepath.Join(root, "inputs"), Quarantine: "/delivery", AudioDeliveryRoot: "/delivery"}
	captured := &liveCapturedRenderer{next: renderer}
	err = runDubbingUnit(ctx, s, PinnedDubbingExecutor{Pins: pins, Renderer: captured}, w, 5*time.Second)
	if err == nil || err.Error() != "interruption synthétique avant ACK" {
		t.Fatal("worker publication", err)
	}
	if err = s.ReconcileDirectPublicationAcks(ctx, client, "/delivery"); err != nil {
		t.Fatal("ACK recovery", err)
	}
	unit := captured.unit
	if unit.Intent.Output.Size <= 0 || unit.Intent.Output.Size > 512<<20 {
		t.Fatal("qualification output quota exceeded")
	}
	src, err := os.Open(filepath.Join("/delivery", unit.Intent.RemoteJobID+".mp4"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err = os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(output, "sirat-real-dubbed.mp4")
	dst, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, unit.Intent.Output.Size+1))
	if copyErr == nil {
		copyErr = dst.Sync()
	}
	closeErr := dst.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if n != unit.Intent.Output.Size || hex.EncodeToString(h.Sum(nil)) != unit.Intent.Output.SHA256 {
		t.Fatal("output identity mismatch")
	}
	if err = syncDirectory(output); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(journal, "real-conference-manifest.json"), unit.Intent.Manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err = client.json(ctx, "DELETE", "/v1/jobs/"+unit.Intent.RemoteJobID+"/handoff", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err = s.scheduleObsoleteAudioHandoffs(ctx); err != nil {
		t.Fatal(err)
	}
	if err = (&brokerComposeAudio{Store: s, Client: client}).reconcileAudioHandoffDeletes(ctx); err != nil {
		t.Fatal(err)
	}
	if err = pins.RequestRetirement(ctx, pin); err != nil {
		t.Fatal(err)
	}
	if state, e := pins.Advance(ctx, pin); e != nil || state != "retired" {
		t.Fatal("pin retirement", e)
	}
	if err = os.Remove(journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	t.Logf("verified private MP4 bytes=%d sha256=%s duration_ms=%d", n, unit.Intent.Output.SHA256, unit.Intent.OutputMS)
}
