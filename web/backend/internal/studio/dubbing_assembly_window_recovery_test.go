package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type assemblyRecoveryFixture struct {
	s                            *Store
	w                            DubbingWork
	r                            assemblyWindowRecoveryRequest
	client                       *IsolatedClient
	pin, failed, base, sourceKey string
	window                       sourceWindowManifest
	remoteState, pinStage        string
	created, acknowledged        int
	loseCreate                   bool
}

func makeAssemblyRecoveryFixture(t *testing.T) *assemblyRecoveryFixture {
	t.Helper()
	s := testStore(t)
	ctx := context.Background()
	owner, p := fixture(t, s)
	var original, job string
	p, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage, q.Media, q.Duration, q.Width, q.Height = "ready", id()+".mp4", 3612829, 1920, 1080
		q.ConfirmedReview = q.Version
		q.MediaIdentity = &MediaIdentity{Name: q.Media, Generation: q.Generation, Size: 315186658, SHA256: strings.Repeat("a", 64)}
		q.Segments = nil
		for i := 0; i < 91; i++ {
			q.Segments = append(q.Segments, Segment{ID: fmt.Sprintf("s%d", i), Start: int64(i * 4000), End: int64(i*4000 + 2000), Arabic: "نص", French: "Bonjour.", Version: 1})
		}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DB.QueryRow(ctx, `SELECT id FROM dubbing_jobs WHERE project_id=$1`, p.ID).Scan(&job); err != nil {
		t.Fatal(err)
	}
	paragraphs, err := dubbingParagraphs(p.Segments)
	if err != nil || len(paragraphs) != 91 {
		t.Fatal("paragraphs", len(paragraphs), err)
	}
	f := &assemblyRecoveryFixture{s: s, pin: id(), remoteState: "failed", pinStage: "committed"}
	f.w = DubbingWork{ID: job, Owner: owner, ProjectID: p.ID, Version: p.Version, Generation: p.Generation, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Project: p, Paragraphs: paragraphs, Ordinal: 91, Phase: "assemble"}
	f.r = assemblyWindowRecoveryRequest{Job: job, Token: id(), FailedRemote: id(), DiagnosticSHA: shaHex([]byte("ValueError(window sample count)")), ProfileSHA: strings.Repeat("b", 64), CheckpointRoot: t.TempDir(), SourceRoot: t.TempDir(), VADRoot: t.TempDir()}
	if _, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,'committed',$8,$9)`, f.pin, owner, p.ID, p.Media, p.Generation, p.Version, job, p.MediaIdentity.Size, p.MediaIdentity.SHA256); err != nil {
		t.Fatal(err)
	}
	for i, g := range paragraphs {
		for _, phase := range []string{"synthesize", "align"} {
			w := f.w
			w.Ordinal = i
			w.Phase = phase
			key, e := dubbingOperationKey(w)
			if e != nil {
				t.Fatal(e)
			}
			name, raw := "audio.wav", []byte("synthetic WAV")
			if phase == "align" {
				name = "alignment.json"
				raw = []byte(`{"words":[{"word":"Bonjour.","start":0.1,"end":0.8}]}`)
			}
			writeAssemblyFixture(t, f.r.CheckpointRoot, key, name, raw)
			cp, _ := json.Marshal(DubbingCheckpoint{ArtifactSHA256: shaHex(raw), SourcePinID: f.pin, AudioMS: 1000, SourceMS: g.End - g.Start, TextChars: utf8.RuneCountInString(g.Text), Acknowledged: true})
			if _, e = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) VALUES($1,$2,$3,$4,0,1000,$5,$6)`, job, i, phase, cp, utf8.RuneCountInString(g.Text), g.End-g.Start); e != nil {
				t.Fatal(e)
			}
		}
	}
	f.base, err = dubbingOperationKey(f.w)
	if err != nil {
		t.Fatal(err)
	}
	windows, _ := planLongVADWindows(p.Duration)
	last := windows[len(windows)-1]
	f.window, _ = buildSourceWindowManifest(p, last.StartMS*48, (last.EndMS-last.StartMS)*48)
	raw, _ := json.Marshal(f.window)
	f.failed = sourceWindowOperationKey(f.base, f.pin, shaHex(raw))
	f.sourceKey = f.failed
	f.seedDefinition(t, f.failed, f.r.FailedRemote, raw)
	probe, _ := buildSourceWindowManifest(p, 0, 96000)
	f.seedSource(t, probe, false)
	for _, window := range windows[:len(windows)-1] {
		m, _ := buildSourceWindowManifest(p, window.StartMS*48, (window.EndMS-window.StartMS)*48)
		f.seedSource(t, m, true)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL WHERE id=$1`, job); err != nil {
		t.Fatal(err)
	}
	newState := "staging"
	var input []byte
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		if req.Method == "GET" && req.URL.Path == "/v1/pins/"+f.pin {
			json.NewEncoder(out).Encode(map[string]any{"id": f.pin, "owner": owner, "project": p.ID, "media": p.Media, "generation": p.Generation, "size": p.MediaIdentity.Size, "sha256": p.MediaIdentity.SHA256, "stage": f.pinStage})
			return
		}
		if req.URL.Path == "/v1/jobs/"+f.r.FailedRemote && req.Method == "GET" {
			json.NewEncoder(out).Encode(remoteOperation{ID: f.r.FailedRemote, State: f.remoteState})
			return
		}
		if req.URL.Path == "/v1/jobs/"+f.r.FailedRemote+"/diagnostics" && req.Method == "GET" {
			out.Write([]byte("ValueError(window sample count)"))
			return
		}
		if req.URL.Path == "/v1/jobs" && req.Method == "POST" {
			var r pinnedDirectRequest
			json.NewDecoder(req.Body).Decode(&r)
			if r.Profile != sourceWindowProfile || r.Key != assemblyRetryKey(f.failed, f.r.Token) || r.PinID != f.pin {
				t.Error("unexpected model/operation", r.Profile)
				http.Error(out, "refused", 400)
				return
			}
			if f.created == 0 {
				f.created = 1
			}
			if f.loseCreate {
				f.loseCreate = false
				http.Error(out, "response lost", 503)
				return
			}
			json.NewEncoder(out).Encode(remoteOperation{ID: strings.Repeat("d", 32), State: newState})
			return
		}
		api := "/v1/jobs/" + strings.Repeat("d", 32)
		flac := []byte("repaired source window")
		info, _ := json.Marshal(directWindowInfo{Version: 1, SourceSHA256: p.MediaIdentity.SHA256, StartSample: f.window.StartSample, Samples: f.window.WindowSamples, DurationMS: f.window.WindowSamples / 48, FPS: "24/1"})
		if req.URL.Path == api+"/inputs/manifest.json" && req.Method == "PUT" {
			input, _ = io.ReadAll(req.Body)
			out.WriteHeader(204)
			return
		}
		if req.URL.Path == api+"/start" && req.Method == "POST" {
			newState = "succeeded"
			out.WriteHeader(204)
			return
		}
		if req.URL.Path == api && req.Method == "GET" {
			in := map[string]inputFingerprint{}
			if input != nil {
				in["manifest.json"] = inputFingerprint{Size: int64(len(input)), SHA256: shaHex(input)}
			}
			json.NewEncoder(out).Encode(map[string]any{"id": strings.Repeat("d", 32), "state": newState, "inputs": in, "outputs": map[string]inputFingerprint{"source.flac": {Size: int64(len(flac)), SHA256: shaHex(flac)}, "source-info.json": {Size: int64(len(info)), SHA256: shaHex(info)}}})
			return
		}
		for name, b := range map[string][]byte{"source.flac": flac, "source-info.json": info} {
			if req.URL.Path == api+"/outputs/"+name && req.Method == "GET" {
				out.Header().Set("X-Content-SHA256", shaHex(b))
				out.Header().Set("Content-Length", fmt.Sprint(len(b)))
				out.Write(b)
				return
			}
		}
		if req.URL.Path == api+"/ack" && req.Method == "POST" {
			f.acknowledged++
			newState = "acknowledged"
			out.WriteHeader(204)
			return
		}
		t.Errorf("unexpected API call (must not ACK old failures): %s %s", req.Method, req.URL.Path)
		http.Error(out, "refused", 400)
	}))
	t.Cleanup(server.Close)
	f.client = &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	return f
}

func writeAssemblyFixture(t *testing.T, root, key, name string, data []byte) {
	t.Helper()
	dir := filepath.Join(root, key)
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
		t.Fatal(e)
	}
}

func (f *assemblyRecoveryFixture) seedDefinition(t *testing.T, key, remote string, raw []byte) {
	t.Helper()
	ctx := context.Background()
	req := pinnedDirectRequest{Key: key, Profile: sourceWindowProfile, Params: map[string]string{}, PinID: f.pin, PinSHA256: f.w.Project.MediaIdentity.SHA256}
	definition, _ := json.Marshal(struct {
		Request  pinnedDirectRequest `json:"request"`
		Manifest []byte              `json:"manifest"`
	}{req, raw})
	if _, e := f.s.DB.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3)`, key, f.w.ID, definition); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,91,'assemble',$5,'4482',$6)`, key, f.w.ID, f.w.Owner, f.w.ProjectID, sourceWindowProfile, remote); e != nil {
		t.Fatal(e)
	}
}

func (f *assemblyRecoveryFixture) seedSource(t *testing.T, m sourceWindowManifest, vad bool) {
	t.Helper()
	ctx := context.Background()
	raw, _ := json.Marshal(m)
	key := sourceWindowOperationKey(f.base, f.pin, shaHex(raw))
	remote := id()
	flac := []byte(fmt.Sprintf("window %d %d", m.StartSample, m.WindowSamples))
	info, _ := json.Marshal(directWindowInfo{Version: 1, SourceSHA256: f.w.Project.MediaIdentity.SHA256, StartSample: m.StartSample, Samples: m.WindowSamples, DurationMS: m.WindowSamples / 48, FPS: "24/1"})
	f.seedDefinition(t, key, remote, raw)
	writeAssemblyFixture(t, f.r.SourceRoot, key, "source.flac", flac)
	writeAssemblyFixture(t, f.r.SourceRoot, key, "source-info.json", info)
	if _, e := f.s.DB.Exec(ctx, `INSERT INTO dubbing_source_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_sha256,source_version,generation,manifest_sha256,remote_id,flac_sha256,flac_size,info_sha256,info_size,acknowledged) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,true)`, key, f.w.ID, f.w.Owner, f.w.ProjectID, f.pin, f.w.Project.MediaIdentity.SHA256, f.w.Version, f.w.Generation, shaHex(raw), remote, shaHex(flac), len(flac), shaHex(info), len(info)); e != nil {
		t.Fatal(e)
	}
	if vad {
		fp := inputFingerprint{Size: int64(len(flac)), SHA256: shaHex(flac)}
		duration := m.WindowSamples / 48
		vkey := sourceActivityKey(f.base, fp, duration)
		vraw, _ := json.Marshal(VADResult{Version: 1, Algorithm: "webrtcvad-mode2-energy50", InputSHA256: fp.SHA256, DurationMS: duration, Regions: [][]int64{}})
		writeAssemblyFixture(t, f.r.VADRoot, vkey, "regions.json", vraw)
		remote := id()
		if _, e := f.s.DB.Exec(ctx, `INSERT INTO dubbing_vad_checkpoints(operation_key,job_id,owner_id,project_id,ordinal,role,input_sha256,input_size,duration_ms,output_sha256,output_size,remote_id,acknowledged) VALUES($1,$2,$3,$4,91,'source',$5,$6,$7,$8,$9,$10,true)`, vkey, f.w.ID, f.w.Owner, f.w.ProjectID, fp.SHA256, fp.Size, duration, shaHex(vraw), len(vraw), remote); e != nil {
			t.Fatal(e)
		}
		if _, e := f.s.DB.Exec(ctx, `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) VALUES($1,$2,$3,$4,91,'assemble',$5,'4482',$6)`, vkey, f.w.ID, f.w.Owner, f.w.ProjectID, dubbingVADProfile, remote); e != nil {
			t.Fatal(e)
		}
	}
}

func TestAssemblyWindowRecovery182PreservesCachesAndReplays(t *testing.T) {
	f := makeAssemblyRecoveryFixture(t)
	ctx := context.Background()
	unchanged := func() string {
		var value string
		err := f.s.DB.QueryRow(ctx, `SELECT md5(jsonb_build_array(
 (SELECT jsonb_agg(to_jsonb(u) ORDER BY ordinal,phase) FROM dubbing_units u WHERE job_id=$1),
 (SELECT jsonb_agg(to_jsonb(c) ORDER BY operation_key) FROM dubbing_source_audio_checkpoints c WHERE job_id=$1),
 (SELECT jsonb_agg(to_jsonb(v) ORDER BY operation_key) FROM dubbing_vad_checkpoints v WHERE job_id=$1),
 (SELECT to_jsonb(o) FROM jobs o JOIN dubbing_jobs d ON d.original_job=o.id WHERE d.id=$1),
 (SELECT to_jsonb(op) FROM dubbing_operations op WHERE key=$2))::text)`, f.w.ID, f.failed).Scan(&value)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := unchanged()
	if f.window.StartSample != 172296000 || f.window.WindowSamples != 1119792 {
		t.Fatal("actual last window changed", f.window)
	}
	if e := f.s.prepareAssemblyWindowRecovery(ctx, f.client, f.r); e != nil {
		t.Fatal(e)
	}
	if e := f.s.prepareAssemblyWindowRecovery(ctx, f.client, f.r); e != nil {
		t.Fatal("lost commit response replay", e)
	}
	if unchanged() != before {
		t.Fatal("recovery changed takes, source/VAD, original or failed evidence")
	}
	other := f.r
	other.Token = id()
	if e := f.s.prepareAssemblyWindowRecovery(ctx, f.client, other); e == nil {
		t.Fatal("second retry accepted")
	}
	w, e := f.s.ClaimDubbing(ctx)
	if e != nil || w.Ordinal != 91 || w.Phase != "assemble" {
		t.Fatal("wrong next work", w, e)
	}
	base, _ := dubbingOperationKey(w)
	if base != f.base {
		t.Fatal("parent identity changed")
	}
	source := &brokerSourceAudio{Store: f.s, Client: f.client, Root: f.r.SourceRoot, AllowWindowQualification: true, Poll: time.Millisecond}
	vad := &BrokerDubbingVAD{Store: f.s, Client: f.client, Root: f.r.VADRoot, Poll: time.Millisecond}
	windows, _ := planLongVADWindows(w.Project.Duration)
	for _, window := range windows[:len(windows)-1] {
		got, e := source.PrepareWindow(ctx, w, f.pin, window.StartMS*48, (window.EndMS-window.StartMS)*48)
		if e != nil {
			t.Fatal("cached window", e)
		}
		if e = got.Acknowledge(ctx); e != nil {
			t.Fatal(e)
		}
		activity, e := vad.Prepare(ctx, w, f.pin, "source", got.Path, window.EndMS-window.StartMS)
		if e != nil {
			t.Fatal("cached VAD", e)
		}
		if e = activity.Acknowledge(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if f.created != 0 || f.acknowledged != 0 {
		t.Fatal("recreated/ACKed cached window")
	}
	f.loseCreate = true
	if _, e = source.PrepareWindow(ctx, w, f.pin, f.window.StartSample, f.window.WindowSamples); e == nil {
		t.Fatal("lost response hidden")
	}
	last, e := source.PrepareWindow(ctx, w, f.pin, f.window.StartSample, f.window.WindowSamples)
	if e != nil {
		t.Fatal("retry failed window", e)
	}
	if e = last.Acknowledge(ctx); e != nil {
		t.Fatal(e)
	}
	if f.created != 1 || f.acknowledged != 1 {
		t.Fatal("wrong remote work count", f.created, f.acknowledged)
	}
	var units int
	var old string
	f.s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, w.ID).Scan(&units)
	f.s.DB.QueryRow(ctx, `SELECT remote_id FROM dubbing_operations WHERE key=$1`, f.failed).Scan(&old)
	if units != 182 || old != f.r.FailedRemote {
		t.Fatal("original evidence changed")
	}
}

func TestAssemblyWindowRecoveryRefusesUnsafeCopies(t *testing.T) {
	for _, bad := range []string{"cancelled", "version", "retired_pin", "live_pin", "acknowledged_failure", "diagnostic", "take_file", "source_file", "vad_file"} {
		t.Run(bad, func(t *testing.T) {
			f := makeAssemblyRecoveryFixture(t)
			ctx := context.Background()
			switch bad {
			case "cancelled":
				f.s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='cancelled' WHERE id=$1`, f.w.ID)
			case "version":
				f.s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{version}','2'::jsonb) WHERE id=$1`, f.w.ProjectID)
			case "retired_pin":
				f.s.DB.Exec(ctx, `UPDATE source_pin_operations SET state='retired' WHERE key=$1`, f.pin)
			case "live_pin":
				f.pinStage = "retired"
			case "acknowledged_failure":
				f.remoteState = "acknowledged"
			case "diagnostic":
				f.r.DiagnosticSHA = strings.Repeat("0", 64)
			case "take_file":
				u := f.w
				u.Ordinal = 0
				u.Phase = "synthesize"
				key, _ := dubbingOperationKey(u)
				os.WriteFile(filepath.Join(f.r.CheckpointRoot, key, "audio.wav"), []byte("changed"), 0600)
			case "source_file", "vad_file":
				root, name := f.r.SourceRoot, "source.flac"
				if bad == "vad_file" {
					root, name = f.r.VADRoot, "regions.json"
				}
				entries, _ := os.ReadDir(root)
				os.WriteFile(filepath.Join(root, entries[0].Name(), name), []byte("changed"), 0600)
			}
			if e := f.s.prepareAssemblyWindowRecovery(ctx, f.client, f.r); e == nil {
				t.Fatal("unsafe recovery accepted")
			}
			var n int
			f.s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_assembly_window_recoveries`).Scan(&n)
			if n != 0 || f.created != 0 || f.acknowledged != 0 {
				t.Fatal("failed preparation caused mutation/work")
			}
		})
	}
}

func TestAssemblyWindowRecoveryCommandRejectsProduction(t *testing.T) {
	t.Setenv("APP_MODE", "production")
	if DubbingAssemblyWindowRecoveryQualificationCommand(context.Background(), nil, nil) == nil {
		t.Fatal("production allowed")
	}
}
