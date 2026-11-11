package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type contextMockJob struct {
	id, profile, state, category string
	input                        []byte
	outputs                      map[string][]byte
}

func TestContextBrokerWorkerPipeline142(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, p, job := enqueueSyntheticDubbing(t, s)
	w, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w.Ordinal = 71
	w.Paragraphs = make([]DubbingParagraph, 72)
	for i := range w.Paragraphs {
		w.Paragraphs[i] = DubbingParagraph{Text: "Un jour, le père revint enfin.", Start: int64(i * 6000), End: int64(i*6000 + 5000)}
	}
	paragraphs, _ := json.Marshal(w.Paragraphs)
	if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET input=jsonb_set(input,'{paragraphs}',$2::jsonb) WHERE id=$1`, job, paragraphs); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `INSERT INTO dubbing_units(job_id,ordinal,phase,checkpoint,elapsed_ms,audio_ms,text_chars,source_ms) SELECT $1,n,phase,'{"acknowledged":true}'::jsonb,0,100,1,100 FROM generate_series(0,70)n CROSS JOIN (VALUES('synthesize'),('align'))p(phase)`, job); err != nil {
		t.Fatal(err)
	}
	var before string
	if err = s.DB.QueryRow(ctx, `SELECT md5(string_agg(checkpoint::text||ordinal::text||phase,',' ORDER BY ordinal,phase)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&before); err != nil {
		t.Fatal(err)
	}
	jobs := map[string]*contextMockJob{}
	keys := map[string]string{}
	failedACKs := 0
	lostACK := false
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/jobs" && r.Method == "POST" {
			var req operationRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil {
				http.Error(out, "bad", 400)
				return
			}
			id := keys[req.Key]
			if id == "" {
				id = fmt.Sprintf("remote%d", len(jobs)+1)
				keys[req.Key] = id
				jobs[id] = &contextMockJob{id: id, profile: req.Profile, state: "staging", outputs: map[string][]byte{}}
				creates++
			}
			json.NewEncoder(out).Encode(map[string]any{"id": id, "state": jobs[id].state})
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/jobs/"), "/")
		remote := jobs[parts[0]]
		if remote == nil {
			http.NotFound(out, r)
			return
		}
		if len(parts) == 1 && r.Method == "GET" {
			inputs := map[string]inputFingerprint{}
			if remote.input != nil {
				inputs["text.txt"] = inputFingerprint{Size: int64(len(remote.input)), SHA256: contextHash(string(remote.input))}
			}
			outputs := map[string]inputFingerprint{}
			for n, b := range remote.outputs {
				outputs[n] = inputFingerprint{Size: int64(len(b)), SHA256: contextHash(string(b))}
			}
			json.NewEncoder(out).Encode(map[string]any{"id": remote.id, "state": remote.state, "error": "operation failed", "inputs": inputs, "outputs": outputs})
			return
		}
		if len(parts) == 3 && parts[1] == "inputs" && r.Method == "PUT" {
			remote.input, _ = io.ReadAll(r.Body)
			out.WriteHeader(204)
			return
		}
		if len(parts) == 2 && parts[1] == "start" {
			text, _ := contextTextFromPayload(remote.input)
			words := len(strings.Fields(text))
			remote.state = "succeeded"
			switch remote.profile {
			case contextVocabProfile:
				wrapped := 10
				if words > 4 {
					wrapped = 800
				}
				b, _ := json.Marshal(contextCountJSON{Version: 1, Wrapped: wrapped, Prompt: wrapped + 3, Context: 1536, Frames: 768})
				remote.outputs["token-count.json"] = b
			case "tarjama-tts-qwen-4cpu-v1":
				if words > 2 {
					remote.state = "failed"
					remote.category = "generation_limit"
				} else {
					audio := contextTestWAV(make([]byte, 4800))
					remote.outputs["audio.wav"] = audio
					m, _ := json.Marshal(map[string]any{"audio_seconds": 0.1, "audio_sha256": contextHash(string(audio)), "voice_id": "4482", "voice_sha256": "93fc6d6cfaf93382c9a841fd16f30130ac8051e1e273251aa3e89ec184494792", "recipe": "qwen-b11669-q4-v1"})
					remote.outputs["manifest.json"] = m
				}
			default:
				t.Error("unexpected model profile", remote.profile)
				http.Error(out, "bad", 400)
				return
			}
			out.WriteHeader(204)
			return
		}
		if len(parts) == 3 && parts[1] == "outputs" {
			b, ok := remote.outputs[parts[2]]
			if !ok {
				http.NotFound(out, r)
				return
			}
			out.Header().Set("X-Content-SHA256", contextHash(string(b)))
			out.Header().Set("Content-Length", fmt.Sprint(len(b)))
			out.Write(b)
			return
		}
		if len(parts) == 2 && parts[1] == "diagnostics" {
			json.NewEncoder(out).Encode(map[string]any{"event": "qwen_engine_failed", "category": remote.category, "frame_limit": 768, "context_tokens": 1536})
			return
		}
		if len(parts) == 2 && parts[1] == "ack" {
			if remote.state == "failed" {
				failedACKs++
				http.Error(out, "forbidden", 400)
				return
			}
			remote.state = "acknowledged"
			if remote.profile == "tarjama-tts-qwen-4cpu-v1" && !lostACK {
				lostACK = true
				http.Error(out, "lost ACK", 503)
				return
			}
			out.WriteHeader(204)
			return
		}
		t.Error("unexpected broker request", r.Method, r.URL.Path)
		http.Error(out, "bad", 400)
	}))
	defer server.Close()
	root := t.TempDir()
	client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	models := &BrokerDubbingExecutor{Operations: s, Client: client, Root: root, LoadCheckpoint: s.LoadDubbingCheckpoint, QwenProfile: "tarjama-tts-qwen-4cpu-v1", Poll: time.Millisecond}
	services := &brokerContextServices{Counter: &brokerContextCounter{Client: client, Root: t.TempDir(), Poll: time.Millisecond}, Models: models, RunnerSHA256: qualifiedContextRunnerSHA}
	executor := &adaptiveDubbingExecutor{Journal: s, Services: services, SafetyPositions: 32}
	if _, err = executor.Prepare(ctx, w); err == nil {
		t.Fatal("lost ACK not reported")
	}
	result, err := executor.Prepare(ctx, w)
	if err != nil {
		t.Fatal("resume", err)
	}
	if result == nil {
		t.Fatal("no parent")
	}
	// The genuine unit runner commits only the assembled parent checkpoint. Its
	// second Prepare reuses every child without any additional synthesis.
	createsBefore := creates
	if err = runDubbingUnit(ctx, s, adaptiveDubbingModels{Base: models, Adaptive: executor}, w, time.Hour); err != nil {
		t.Fatal("unit runner", err)
	}
	if creates != createsBefore || failedACKs != 0 {
		t.Fatal("recomputed or ACKed failure", creates, createsBefore, failedACKs)
	}
	var count int
	var after string
	if err = s.DB.QueryRow(ctx, `SELECT count(*),md5(string_agg(checkpoint::text||ordinal::text||phase,',' ORDER BY ordinal,phase) FILTER(WHERE ordinal<71)) FROM dubbing_units WHERE job_id=$1`, job).Scan(&count, &after); err != nil || count != 143 || after != before {
		t.Fatal("142 checkpoints changed", count, err)
	}
	path := result.(contextAssembledUnit).path
	if _, err = os.Stat(path); err != nil {
		t.Fatal("parent WAV absent", err)
	}
	if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
		t.Fatal("reconcile", err)
	}
	if failedACKs != 0 {
		t.Fatal("context failure ACKed")
	}
	next, err := s.ClaimDubbing(ctx)
	if err != nil || next.Ordinal != 71 || next.Phase != "align" {
		t.Fatal("alignment not scheduled", err)
	}
	_ = p
}
