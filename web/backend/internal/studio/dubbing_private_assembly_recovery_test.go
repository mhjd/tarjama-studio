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
)

func makePrivateAssemblyFixture(t *testing.T) (*assemblyRecoveryFixture, privateAssemblyRecoveryRequest) {
	t.Helper()
	f := makeAssemblyRecoveryFixture(t)
	ctx := context.Background()
	if err := f.s.prepareAssemblyWindowRecovery(ctx, f.client, f.r); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source := brokerSourceAudio{Store: f.s, Client: f.client, Root: f.r.SourceRoot, Poll: time.Millisecond, AllowWindowQualification: true}
	prepared, err := source.PrepareWindow(ctx, w, f.pin, f.window.StartSample, f.window.WindowSamples)
	if err != nil {
		t.Fatal(err)
	}
	if err = prepared.Acknowledge(ctx); err != nil {
		t.Fatal(err)
	}
	// Full window set is durable; there is no failed operation to re-create.
	r := privateAssemblyRecoveryRequest{Job: w.ID, Token: id(), Reason: "legacy_geometry_missing", ReviewSHA: strings.Repeat("c", 64), CheckpointRoot: f.r.CheckpointRoot, SourceRoot: f.r.SourceRoot, VADRoot: f.r.VADRoot, ComposeRoot: t.TempDir(), DeliveryRoot: t.TempDir()}
	key, remote := "compose-"+strings.Repeat("c", 64), id()
	audio := []byte("synthetic batch FLAC")
	writeAssemblyFixture(t, r.ComposeRoot, key, "voice.flac", audio)
	_, err = f.s.DB.Exec(ctx, `INSERT INTO dubbing_composed_audio_checkpoints(operation_key,job_id,owner_id,project_id,pin_id,source_version,generation,manifest_sha256,remote_id,output_sha256,output_size,acknowledged) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true)`, key, w.ID, w.Owner, w.ProjectID, f.pin, w.Version, w.Generation, strings.Repeat("c", 64), remote, shaHex(audio), len(audio))
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.s.DB.Exec(ctx, `INSERT INTO dubbing_audio_batch_checkpoints(job_id,ordinal,owner_id,project_id,source_version,generation,pin_id,plan_sha256,start_ms,end_ms,remote_id,output_sha256,output_size) VALUES($1,0,$2,$3,$4,$5,$6,$7,0,1000,$8,$9,$10)`, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, f.pin, strings.Repeat("c", 64), remote, shaHex(audio), len(audio))
	if err != nil {
		t.Fatal(err)
	}
	final := []byte("synthetic full FLAC")
	finalRemote := id()
	plan := variableAudioManifest{Version: 2, SampleRate: 48000, OutputSamples: 48000, Parts: []variableAudioPart{{Kind: "audio", Name: "part-0000.flac", Size: int64(len(audio)), SHA256: shaHex(audio), Samples: 48000}}}
	manifestRaw, _ := json.Marshal(plan)
	manifest := shaHex(manifestRaw)
	tarFP, e := streamDubbingPartsTar(ctx, io.Discard, plan, map[string]string{"part-0000.flac": filepath.Join(r.ComposeRoot, key, "voice.flac")})
	if e != nil {
		t.Fatal(e)
	}
	tarKey := "onepass-tar-" + shaHex([]byte("onepass-tar-v1/"+f.base+"/"+f.pin+"/"+manifest+"/"+tarFP.SHA256))
	def, _ := json.Marshal(struct {
		Request  operationRequest `json:"request"`
		Manifest []byte           `json:"manifest"`
		Tar      inputFingerprint `json:"tar"`
	}{operationRequest{Key: tarKey, Profile: tarAudioProfile, Params: map[string]string{}}, manifestRaw, tarFP})
	if _, e = f.s.DB.Exec(ctx, `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) VALUES($1,$2,$3)`, tarKey, w.ID, def); e != nil {
		t.Fatal(e)
	}
	if err = os.WriteFile(filepath.Join(r.DeliveryRoot, finalRemote+".flac"), final, 0444); err != nil {
		t.Fatal(err)
	}
	_, err = f.s.DB.Exec(ctx, `INSERT INTO dubbing_audio_handoffs(operation_key,job_id,owner_id,project_id,source_version,generation,pin_id,remote_id,manifest_sha256,samples,output_size,output_sha256,state,acknowledged) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,48000,$10,$11,'committed',true)`, tarKey, w.ID, w.Owner, w.ProjectID, w.Version, w.Generation, f.pin, finalRemote, manifest, len(final), shaHex(final))
	if err != nil {
		t.Fatal(err)
	}
	// Only GET is accepted during generic recovery, including the old diagnostic.
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" {
			t.Errorf("recovery mutated broker: %s %s", req.Method, req.URL.Path)
			http.Error(out, "refused", 400)
			return
		}
		if req.URL.Path == "/v1/pins/"+f.pin {
			json.NewEncoder(out).Encode(map[string]any{"id": f.pin, "owner": w.Owner, "project": w.ProjectID, "media": w.Project.Media, "generation": w.Generation, "size": w.Project.MediaIdentity.Size, "sha256": w.Project.MediaIdentity.SHA256, "stage": f.pinStage})
			return
		}
		if req.URL.Path == "/v1/jobs/"+finalRemote+"/handoff" {
			json.NewEncoder(out).Encode(audioHandoffReceipt{JobID: finalRemote, Name: finalRemote + ".flac", Size: int64(len(final)), SHA256: shaHex(final), ManifestSHA256: manifest, Samples: 48000})
			return
		}
		t.Errorf("unexpected broker read %s", req.URL.Path)
		http.Error(out, "refused", 400)
	}))
	t.Cleanup(server.Close)
	f.client = &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	_, err = f.s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL WHERE id=$1`, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	return f, r
}

func privateRecoveryPrefix(t *testing.T, f *assemblyRecoveryFixture) string {
	t.Helper()
	var sha string
	err := f.s.DB.QueryRow(context.Background(), `SELECT md5(COALESCE(jsonb_agg(to_jsonb(u) ORDER BY ordinal,phase)::text,'')) FROM dubbing_units u WHERE job_id=$1`, f.w.ID).Scan(&sha)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func TestPrivateAssemblyRecoveryReplayAndBounds(t *testing.T) {
	f, r := makePrivateAssemblyFixture(t)
	ctx := context.Background()
	prefix := privateRecoveryPrefix(t, f)
	for i := 0; i < 2; i++ {
		if err := f.s.Migrate(ctx); err != nil {
			t.Fatal("migration replay", err)
		}
	}
	if prefix != privateRecoveryPrefix(t, f) {
		t.Fatal("migration replay changed acquired units")
	}
	for attempt := 1; attempt <= 3; attempt++ {
		if err := f.s.preparePrivateAssemblyRecovery(ctx, f.client, r); err != nil {
			t.Fatal(attempt, err)
		}
		// Lost commit response is replayed against exactly the same evidence.
		if err := f.s.preparePrivateAssemblyRecovery(ctx, f.client, r); err != nil {
			t.Fatal("replay", err)
		}
		var n int
		f.s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_private_assembly_recoveries WHERE job_id=$1`, f.w.ID).Scan(&n)
		if n != attempt {
			t.Fatal(n, attempt)
		}
		w, err := f.s.ClaimDubbing(ctx)
		if err != nil || w.Phase != "assemble" || w.Ordinal != 91 {
			t.Fatal(w.Phase, w.Ordinal, err)
		}
		key, err := dubbingOperationKey(w)
		if err != nil || key != f.base {
			t.Fatal("cache parent changed", err)
		}
		dir, err := f.s.privateAssemblyArtifactDirectory(ctx, w, key)
		if err != nil || !strings.HasSuffix(dir, r.Token) {
			t.Fatal(dir, err)
		}
		if prefix != privateRecoveryPrefix(t, f) {
			t.Fatal("182 checkpoints changed")
		}
		if _, err = f.s.DB.Exec(ctx, `UPDATE dubbing_jobs SET state='failed',lease='',lease_until=NULL WHERE id=$1`, w.ID); err != nil {
			t.Fatal(err)
		}
		r.Token = id()
	}
	if err := f.s.preparePrivateAssemblyRecovery(ctx, f.client, r); err == nil {
		t.Fatal("fourth retry accepted")
	}
}

func TestPrivateAssemblyRecoveryRejectsUnsafeCopies(t *testing.T) {
	cases := []struct {
		name, sql string
		file      string
	}{
		{"user cancelled", `UPDATE dubbing_jobs SET state='cancelled'`, ""},
		{"live lease", `UPDATE dubbing_jobs SET lease='active',lease_until=now()+interval '1 hour'`, ""},
		{"stale generation", `UPDATE dubbing_jobs SET generation=generation+1`, ""},
		{"retired pin", `UPDATE source_pin_operations SET state='retired'`, ""},
		{"missing voice checkpoint", `DELETE FROM dubbing_units WHERE ordinal=0 AND phase='align'`, ""},
		{"unacked cache", `UPDATE dubbing_source_audio_checkpoints SET acknowledged=false`, ""},
		{"changed cache", `UPDATE dubbing_source_audio_checkpoints SET flac_sha256=repeat('f',64)`, ""},
		{"new unresolved broker failure", `INSERT INTO dubbing_operations(key,job_id,owner_id,project_id,ordinal,phase,profile,voice_id,remote_id) SELECT 'new-failed-media',id,owner_id,project_id,91,'assemble','tarjama-source-window-test-v1',voice_id,repeat('f',32) FROM dubbing_jobs`, ""},
		{"render already submitted", `INSERT INTO dubbing_direct_submissions(operation_key,job_id,definition) SELECT $1,id,'{}'::bytea FROM dubbing_jobs`, ""},
		{"cache symlink", "", "symlink"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, r := makePrivateAssemblyFixture(t)
			if tc.sql != "" {
				var err error
				if strings.Contains(tc.sql, "$1") {
					_, err = f.s.DB.Exec(context.Background(), tc.sql, f.base)
				} else {
					_, err = f.s.DB.Exec(context.Background(), tc.sql)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if tc.file != "" {
				path := filepath.Join(r.SourceRoot, sourceWindowOperationKey(f.base, f.pin, func() string {
					m, _ := buildSourceWindowManifest(f.w.Project, 0, 96000)
					raw, _ := json.Marshal(m)
					return shaHex(raw)
				}()), "source.flac")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("/dev/null", path); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.s.preparePrivateAssemblyRecovery(context.Background(), f.client, r); err == nil {
				t.Fatal("unsafe recovery accepted")
			}
			var n int
			f.s.DB.QueryRow(context.Background(), `SELECT count(*) FROM dubbing_private_assembly_recoveries`).Scan(&n)
			if n != 0 {
				t.Fatal("partial recovery committed", n)
			}
		})
	}
}

func TestPrivateAssemblyCommandIsTestOnly(t *testing.T) {
	for _, mode := range []string{"", "production"} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			t.Setenv("APP_MODE", mode)
			if err := DubbingPrivateAssemblyRecoveryQualificationCommand(context.Background(), nil, nil); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestPrivateAssemblyRecoveryUsesVariableTARWithoutLegacyLots(t *testing.T) {
	f, r := makePrivateAssemblyFixture(t)
	ctx := context.Background()
	if _, err := f.s.DB.Exec(ctx, `DELETE FROM dubbing_audio_batch_checkpoints WHERE job_id=$1`, f.w.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.preparePrivateAssemblyRecovery(ctx, f.client, r); err != nil {
		t.Fatal("real variable path has no legacy batch rows", err)
	}
}
