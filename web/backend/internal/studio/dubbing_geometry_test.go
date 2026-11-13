package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestSourceGeometryStrictContract(t *testing.T) {
	p := Project{Media: "source.mp4", Generation: 1, Duration: 3612829, MediaIdentity: &MediaIdentity{Name: "source.mp4", Generation: 1, Size: 315186658, SHA256: strings.Repeat("a", 64)}}
	info := sourceGeometryInfo{Version: 1, SourceSHA256: p.MediaIdentity.SHA256, DurationMS: p.Duration, FPS: "24168000/1008263", Width: 1920, Height: 1080}
	raw, _ := json.Marshal(info)
	got, err := validateSourceGeometry(raw, p)
	if err != nil || got.FPS != info.FPS {
		t.Fatal(got, err)
	}
	q, err := directProjectGeometry(p, info.Width, info.Height)
	if err != nil || q.Width != 1920 || p.Width != 0 {
		t.Fatal("must only alter a local rendering view")
	}
	for _, tc := range []struct {
		name string
		edit func(*sourceGeometryInfo)
	}{
		{"wrong source", func(i *sourceGeometryInfo) { i.SourceSHA256 = strings.Repeat("b", 64) }},
		{"wrong duration", func(i *sourceGeometryInfo) { i.DurationMS += 101 }},
		{"partial", func(i *sourceGeometryInfo) { i.Height = 0 }},
		{"odd", func(i *sourceGeometryInfo) { i.Width = 1919 }},
		{"oversize", func(i *sourceGeometryInfo) { i.Width = 3840 }},
		{"bad fps", func(i *sourceGeometryInfo) { i.FPS = "nan" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := info
			tc.edit(&x)
			raw, _ := json.Marshal(x)
			if _, err := validateSourceGeometry(raw, p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	for _, raw := range [][]byte{append(append([]byte{}, raw...), []byte(`{}`)...), []byte(strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1)), []byte(strings.Replace(string(raw), `"version":1`, `"version":1,"extra":1`, 1))} {
		if _, err := validateSourceGeometry(raw, p); err == nil {
			t.Fatal("invalid JSON accepted")
		}
	}
	p.Width = 1280
	if _, err = validateSourceGeometry(raw, p); err == nil {
		t.Fatal("contradictory known width")
	}
	// Existing strict window contract remains unchanged; no optional geometry.
	m, _ := buildSourceWindowManifest(p, 0, 96000)
	legacy, _ := json.Marshal(directWindowInfo{Version: 1, SourceSHA256: p.MediaIdentity.SHA256, StartSample: 0, Samples: 96000, DurationMS: 2000, FPS: "24/1"})
	if _, err = validateDirectWindowInfo(legacy, p, m); err != nil {
		t.Fatal(err)
	}
	extra := strings.Replace(string(legacy), `"version":1`, `"version":1,"width":1920`, 1)
	if _, err = validateDirectWindowInfo([]byte(extra), p, m); err == nil {
		t.Fatal("legacy window schema widened")
	}
}

func TestSourceGeometryDurableBeforeAck(t *testing.T) {
	f := makeAssemblyRecoveryFixture(t)
	ctx := context.Background()
	if err := f.s.prepareAssemblyWindowRecovery(ctx, f.client, f.r); err != nil {
		t.Fatal(err)
	}
	w, err := f.s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w.Project.Width, w.Project.Height = 0, 0
	_, err = f.s.Mutate(ctx, w.Owner, w.ProjectID, func(p *Project, tx pgx.Tx) error { p.Width, p.Height = 0, 0; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.DB.Exec(ctx, `UPDATE dubbing_jobs SET input=jsonb_set(jsonb_set(input,'{project,width}','0'),'{project,height}','0') WHERE id=$1`, w.ID); err != nil {
		t.Fatal(err)
	}
	var beforeProject, beforeInput string
	f.s.DB.QueryRow(ctx, `SELECT document::text FROM projects WHERE id=$1`, w.ProjectID).Scan(&beforeProject)
	f.s.DB.QueryRow(ctx, `SELECT input::text FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&beforeInput)
	remote := id()
	state := "staging"
	var input []byte
	posts, acks := 0, 0
	loseAck := true
	proof, _ := json.Marshal(sourceGeometryInfo{Version: 1, SourceSHA256: w.Project.MediaIdentity.SHA256, DurationMS: w.Project.Duration, FPS: "24168000/1008263", Width: 1920, Height: 1080})
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, req *http.Request) {
		api := "/v1/jobs/" + remote
		switch {
		case req.Method == "POST" && req.URL.Path == "/v1/jobs":
			var r pinnedDirectRequest
			json.NewDecoder(req.Body).Decode(&r)
			if r.Profile != sourceInfoProfile || !strings.HasPrefix(r.Key, "info-v1-") || r.PinID != f.pin {
				t.Error("wrong metadata-only request")
			}
			posts++
			json.NewEncoder(out).Encode(remoteOperation{ID: remote, State: state})
		case req.Method == "PUT" && req.URL.Path == api+"/inputs/manifest.json":
			input, _ = io.ReadAll(req.Body)
			out.WriteHeader(204)
		case req.Method == "POST" && req.URL.Path == api+"/start":
			state = "succeeded"
			out.WriteHeader(204)
		case req.Method == "GET" && req.URL.Path == api:
			in := map[string]inputFingerprint{}
			if input != nil {
				in["manifest.json"] = inputFingerprint{int64(len(input)), shaHex(input)}
			}
			json.NewEncoder(out).Encode(map[string]any{"id": remote, "state": state, "inputs": in, "outputs": map[string]inputFingerprint{"source-info.json": {int64(len(proof)), shaHex(proof)}}})
		case req.Method == "GET" && req.URL.Path == api+"/outputs/source-info.json":
			out.Write(proof)
		case req.Method == "POST" && req.URL.Path == api+"/ack":
			var persisted bool
			if e := f.s.DB.QueryRow(ctx, `SELECT proof_sha256=$2 AND NOT acknowledged FROM dubbing_source_geometry WHERE job_id=$1`, w.ID, shaHex(proof)).Scan(&persisted); e != nil || !persisted {
				t.Error("ACK preceded durable proof", e)
			}
			acks++
			state = "acknowledged"
			if loseAck {
				loseAck = false
				http.Error(out, "response lost", 503)
			} else {
				out.WriteHeader(204)
			}
		default:
			t.Errorf("unexpected %s %s", req.Method, req.URL.Path)
			http.Error(out, "refused", 400)
		}
	}))
	defer server.Close()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	source := &brokerSourceAudio{Store: f.s, Client: client, Root: f.r.SourceRoot, Poll: time.Millisecond, AllowWindowQualification: true}
	renderer := &brokerDirectRenderer{Store: f.s, Source: source}
	if _, err = renderer.projectWithSourceGeometry(ctx, w, f.pin); !errors.Is(err, errDubbingAckPending) {
		t.Fatal("lost ACK must remain resumable without failing/retiring the job", err)
	}
	p, err := renderer.projectWithSourceGeometry(ctx, w, f.pin)
	if err != nil || p.Width != 1920 || p.Height != 1080 {
		t.Fatal(p.Width, p.Height, err)
	}
	if _, err = renderer.projectWithSourceGeometry(ctx, w, f.pin); err != nil {
		t.Fatal(err)
	}
	if posts != 1 || acks != 1 {
		t.Fatal("recomputed metadata after lost ACK", posts, acks)
	}
	var afterProject, afterInput string
	f.s.DB.QueryRow(ctx, `SELECT document::text FROM projects WHERE id=$1`, w.ProjectID).Scan(&afterProject)
	f.s.DB.QueryRow(ctx, `SELECT input::text FROM dubbing_jobs WHERE id=$1`, w.ID).Scan(&afterInput)
	if beforeProject != afterProject || beforeInput != afterInput {
		t.Fatal("historical document/input changed")
	}
	// The actual durable publication path must also use that local view,
	// rather than comparing against the unchanged legacy dimensions (0,0).
	key, e := dubbingOperationKey(w)
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.recordDubbingOperation(ctx, w, key, directDubbingProfile); e != nil {
		t.Fatal(e)
	}
	if e = f.s.recordDubbingRemote(ctx, w, key, "synthetic-geometry-render"); e != nil {
		t.Fatal(e)
	}
	voice := inputFingerprint{Size: 100, SHA256: strings.Repeat("b", 64)}
	ass := inputFingerprint{Size: 200, SHA256: strings.Repeat("c", 64)}
	manifest := directManifest{Version: 1, Source: inputFingerprint{Size: w.Project.MediaIdentity.Size, SHA256: w.Project.MediaIdentity.SHA256}, Voice: voice, Subtitles: ass, SourceMS: w.Project.Duration, OutputMS: w.Project.Duration, FPS: "24168000/1008263", Width: 1920, Height: 1080, Pieces: []directPiece{{SourceStart: 0, SourceEnd: w.Project.Duration, OutputStart: 0, OutputEnd: w.Project.Duration}}, Windows: [][]int64{}}
	manifestRaw, _ := json.Marshal(manifest)
	fps, _ := parseDirectFPS(manifest.FPS)
	frames, _ := new(big.Rat).Mul(fps, big.NewRat(manifest.OutputMS, 1000)).Float64()
	intent := directPublicationIntent{ID: id(), RenderKey: key, RemoteJobID: "synthetic-geometry-render", PinID: f.pin, Manifest: manifestRaw, Voice: voice, Subtitles: ass, Output: inputFingerprint{Size: 100, SHA256: strings.Repeat("d", 64)}, OutputMS: manifest.OutputMS, OutputFrames: int64(math.RoundToEven(frames))}
	if e = f.s.prepareDirectPublication(ctx, w, intent); e != nil {
		t.Fatal("legacy geometry publication", e)
	}
	// A publication validator gets the same authenticated local geometry.
	tx, e := f.s.DB.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	view, e := effectiveDirectProject(ctx, tx, w, w.Project, f.pin)
	if e != nil || view.Width != 1920 {
		t.Fatal(e)
	}
	if _, e = effectiveDirectProject(ctx, tx, w, w.Project, id()); e == nil {
		t.Fatal("wrong pin accepted")
	}
	if _, e = tx.Exec(ctx, `UPDATE dubbing_source_geometry SET proof_sha256=$2 WHERE job_id=$1`, w.ID, fmt.Sprintf("%064d", 0)); e != nil {
		t.Fatal(e)
	}
	if _, e = effectiveDirectProject(ctx, tx, w, w.Project, f.pin); e == nil {
		t.Fatal("altered proof accepted")
	}
}
