package studio

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContextCounterStrictJSON(t *testing.T) {
	good := `{"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":205,"context_tokens":1536,"frame_limit":768}`
	for _, raw := range []string{good, `{"version":1,"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":205,"context_tokens":1536,"frame_limit":768}`, `{"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":206,"context_tokens":1536,"frame_limit":768}`, `{"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":205,"context_tokens":768,"frame_limit":768}`, `{"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":205,"context_tokens":1536,"frame_limit":768,"text":"private"}`} {
		_, err := decodeContextCount([]byte(raw))
		if (err == nil) != (raw == good) {
			t.Fatal("invalid count acceptance", err)
		}
	}
}
func TestContextCounterCacheBeforeAckAndExactPayload(t *testing.T) {
	for _, mode := range []string{"normal", "ack_lost", "bad_hash", "bad_json"} {
		t.Run(mode, func(t *testing.T) {
			payload := []byte("  à\\nparler\n\n")
			inputSum := sha256.Sum256(payload)
			inputSHA := hex.EncodeToString(inputSum[:])
			raw := []byte(`{"version":1,"wrapped_tokens":202,"prompt_positions_with_voice":205,"context_tokens":1536,"frame_limit":768}`)
			if mode == "bad_json" {
				raw = []byte(`{"version":1}`)
			}
			outputSum := sha256.Sum256(raw)
			outputSHA := hex.EncodeToString(outputSum[:])
			if mode == "bad_hash" {
				outputSHA = inputSHA
			}
			state := "staging"
			creates, uploads, acks := 0, 0, 0
			inputs := map[string]inputFingerprint{}
			server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v1/jobs" && r.Method == "POST":
					creates++
					var req operationRequest
					if json.NewDecoder(r.Body).Decode(&req) != nil || req.Profile != contextVocabProfile || len(req.Params) != 0 {
						t.Error("wrong count request")
					}
					json.NewEncoder(out).Encode(map[string]any{"id": "countjob", "state": state})
				case r.URL.Path == "/v1/jobs/countjob" && r.Method == "GET":
					outputs := map[string]inputFingerprint{}
					if state == "succeeded" {
						outputs["token-count.json"] = inputFingerprint{Size: int64(len(raw)), SHA256: outputSHA}
					}
					json.NewEncoder(out).Encode(map[string]any{"id": "countjob", "state": state, "inputs": inputs, "outputs": outputs})
				case r.URL.Path == "/v1/jobs/countjob/inputs/text.txt" && r.Method == "PUT":
					uploads++
					body, _ := io.ReadAll(r.Body)
					if string(body) != string(payload) || r.Header.Get("X-Content-SHA256") != inputSHA {
						t.Error("payload changed")
					}
					inputs["text.txt"] = inputFingerprint{Size: int64(len(payload)), SHA256: inputSHA}
					out.WriteHeader(204)
				case r.URL.Path == "/v1/jobs/countjob/start" && r.Method == "POST":
					state = "succeeded"
					out.WriteHeader(204)
				case r.URL.Path == "/v1/jobs/countjob/outputs/token-count.json" && r.Method == "GET":
					out.Write(raw)
				case r.URL.Path == "/v1/jobs/countjob/ack" && r.Method == "POST":
					acks++
					if mode == "ack_lost" && acks == 1 {
						http.Error(out, "lost", 503)
						return
					}
					state = "acknowledged"
					out.WriteHeader(204)
				default:
					t.Error("unexpected count operation", r.Method, r.URL.Path)
					http.Error(out, "forbidden", 400)
				}
			}))
			defer server.Close()
			counter := brokerContextCounter{Client: &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}, Root: t.TempDir()}
			receipt, err := counter.Count(context.Background(), payload)
			if mode == "bad_json" || mode == "bad_hash" {
				if err == nil || acks != 0 {
					t.Fatal("invalid result ACKed")
				}
				return
			}
			if mode == "ack_lost" {
				if err == nil {
					t.Fatal("lost ACK hidden")
				}
				receipt, err = counter.Count(context.Background(), payload)
			}
			if err != nil || receipt.PromptPositions != 205 {
				t.Fatal("count failed", err)
			}
			receipt, err = counter.Count(context.Background(), payload)
			if err != nil || creates != 1 || uploads != 1 {
				t.Fatal("recomputed count after durable cache", err, creates, uploads)
			}
		})
	}
}
