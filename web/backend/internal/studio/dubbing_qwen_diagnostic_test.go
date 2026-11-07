package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQwenDiagnosticCategoriesAreBounded(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`{"category":"out_of_memory","stderr":"private words and secret"}`, "out_of_memory"},
		{`{"category":"storage_full"}`, "storage_full"},
		{`{"category":"model_unavailable"}`, "model_unavailable"},
		{`{"category":"private text"}`, "unknown"},
		{`{"stderr":"out_of_memory"}`, "unknown"},
		{`not JSON`, "unknown"},
	} {
		if got := qwenDiagnosticCategory([]byte(tc.raw)); got != tc.want {
			t.Fatalf("category %s want %s", got, tc.want)
		}
	}
}

func TestQwenDiagnosticOversizeIsNotClassified(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"category":"out_of_memory","padding":"` + strings.Repeat("x", 32768) + `"}`))
	}))
	defer server.Close()
	c := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
	if got := c.qwenDiagnosticCategory(context.Background(), "remote"); got != "unavailable" {
		t.Fatal("oversized diagnostic classified", got)
	}
}

func TestQwenFailureDiagnosticBeforeAck(t *testing.T) {
	for _, mode := range []string{"response_lost", "ack_lost", "unknown", "already_acknowledged"} {
		t.Run(mode, func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			_, _, job := enqueueSyntheticDubbing(t, s)
			work, err := s.ClaimDubbing(ctx)
			if err != nil {
				t.Fatal(err)
			}
			key, err := dubbingOperationKey(work)
			if err != nil {
				t.Fatal(err)
			}
			remote := id()
			if err = s.recordDubbingOperation(ctx, work, key, "tarjama-tts-qwen-4cpu-v1"); err != nil {
				t.Fatal(err)
			}
			if err = s.recordDubbingRemote(ctx, work, key, remote); err != nil {
				t.Fatal(err)
			}
			if err = s.failDubbing(ctx, work, "interrupted"); err != nil {
				t.Fatal(err)
			}
			status, diagCalls, acks := "failed", 0, 0
			if mode == "already_acknowledged" {
				status = "acknowledged"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v1/jobs/"+remote && r.Method == "GET":
					_ = json.NewEncoder(w).Encode(map[string]any{"id": remote, "state": status, "final_state": "failed", "outputs": map[string]any{}})
				case r.URL.Path == "/v1/jobs/"+remote+"/diagnostics":
					diagCalls++
					if mode == "already_acknowledged" {
						http.Error(w, "missing", 404)
						return
					}
					if mode == "response_lost" && diagCalls == 1 {
						http.Error(w, "temporary", 503)
						return
					}
					category := "out_of_memory"
					if mode == "unknown" {
						category = "unknown secret"
					}
					fmt.Fprintf(w, `{"category":%q,"stderr":"private words and secret"}`, category)
				case r.URL.Path == "/v1/jobs/"+remote+"/ack":
					var category string
					if e := s.DB.QueryRow(ctx, `SELECT category FROM dubbing_qwen_failure_diagnostics WHERE operation_key=$1`, key).Scan(&category); e != nil || category != "out_of_memory" {
						t.Error("ACK before classification")
					}
					acks++
					status = "acknowledged"
					if mode == "ack_lost" && acks == 1 {
						http.Error(w, "response lost", 503)
						return
					}
					w.WriteHeader(204)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
			if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
				t.Fatal(err)
			}
			var category string
			var acked, retired bool
			query := func() {
				t.Helper()
				if e := s.DB.QueryRow(ctx, `SELECT d.category,d.ack_confirmed,o.retired FROM dubbing_qwen_failure_diagnostics d JOIN dubbing_operations o ON o.key=d.operation_key WHERE d.operation_key=$1`, key).Scan(&category, &acked, &retired); e != nil {
					t.Fatal(e)
				}
			}
			query()
			if mode == "unknown" {
				if category != "unknown" || acked || retired || acks != 0 {
					t.Fatal("unknown diagnostic not preserved")
				}
			} else if mode == "response_lost" || mode == "already_acknowledged" {
				if category != "unavailable" || acked || retired || acks != 0 {
					t.Fatal("lost diagnostic incorrectly ACKed")
				}
			} else if category != "out_of_memory" || acked || retired || acks != 1 {
				t.Fatal("lost ACK state incorrect")
			}
			if _, err = s.DB.Exec(ctx, `UPDATE dubbing_operations SET next_reconcile_at=now()-interval '1 second' WHERE key=$1`, key); err != nil {
				t.Fatal(err)
			}
			if err = s.ReconcileDubbingOperations(ctx, client); err != nil {
				t.Fatal(err)
			}
			query()
			if mode == "unknown" {
				if category != "unknown" || acked || retired || acks != 0 || diagCalls != 1 {
					t.Fatal("unknown changed without review")
				}
			} else if mode == "already_acknowledged" {
				if category != "unavailable" || acked || retired || acks != 0 {
					t.Fatal("unavailable historical diagnostic not preserved")
				}
			} else if category != "out_of_memory" || !acked || !retired || acks != 1 {
				t.Fatalf("recovery failed: %s %v %v %d", category, acked, retired, acks)
			}
			var stored string
			if err = s.DB.QueryRow(ctx, `SELECT row_to_json(d)::text FROM dubbing_qwen_failure_diagnostics d WHERE operation_key=$1`, key).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(stored, "private words") || strings.Contains(stored, "secret") {
				t.Fatal("raw diagnostic stored")
			}
			var state string
			if err = s.DB.QueryRow(ctx, `SELECT state FROM dubbing_jobs WHERE id=$1`, job).Scan(&state); err != nil || state != "failed" {
				t.Fatal("failed job resumed", err)
			}
		})
	}
}
