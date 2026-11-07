package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDubbingCancelByKeyReceipts(t *testing.T) {
	key := "dub-" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{"no job", 200, `{"fence":"closed"}`, true},
		{"job closing", 200, `{"key":"` + key + `","fence":"closed","job_id":"abc","job_state":"running"}`, true},
		{"job cancelling", 200, `{"fence":"closed","job_id":"abc","job_state":"cancelling"}`, true},
		{"job acknowledged", 200, `{"fence":"closed","job_id":"abc","job_state":"acknowledged"}`, true},
		{"wrong key", 200, `{"key":"dub-` + strings.Repeat("b", 64) + `","fence":"closed"}`, false},
		{"no fence", 200, `{"fence":"open"}`, false},
		{"job without state", 200, `{"fence":"closed","job_id":"abc"}`, false},
		{"state without job", 200, `{"fence":"closed","job_state":"running"}`, false},
		{"unknown fields", 200, `{"fence":"closed","extra":true}`, false},
		{"trailing", 200, `{"fence":"closed"}{}`, false},
		{"bad job", 200, `{"fence":"closed","job_id":"../x","job_state":"running"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/jobs/cancel-by-key" {
					t.Error("unexpected request")
				}
				var in map[string]string
				if json.NewDecoder(r.Body).Decode(&in) != nil || len(in) != 1 || in["key"] != key {
					t.Error("bad key request")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			c := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
			_, err := c.cancelDubbingByKey(context.Background(), key)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected receipt: %v", err)
			}
		})
	}
	c := &IsolatedClient{}
	if _, err := c.cancelDubbingByKey(context.Background(), "../bad"); err == nil {
		t.Fatal("unsafe key accepted")
	}
}

func TestDubbingKeyFenceReconciliation(t *testing.T) {
	for _, hasJob := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "existing"}[hasJob], func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			owner, p, job := enqueueSyntheticDubbing(t, s)
			w, err := s.ClaimDubbing(ctx)
			if err != nil {
				t.Fatal(err)
			}
			key, err := dubbingOperationKey(w)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.recordDubbingOperation(ctx, w, key, "tarjama-tts-qwen-v1"); err != nil {
				t.Fatal(err)
			}
			if err = s.CancelDubbing(ctx, owner, p.ID, job); err != nil {
				t.Fatal(err)
			}
			remote := id()
			ack := 0
			create := 0
			server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v1/jobs/cancel-by-key":
					if hasJob {
						json.NewEncoder(out).Encode(map[string]string{"fence": "closed", "job_id": remote, "job_state": "cancelling"})
					} else {
						json.NewEncoder(out).Encode(map[string]string{"fence": "closed"})
					}
				case r.URL.Path == "/v1/jobs/"+remote && r.Method == "GET":
					json.NewEncoder(out).Encode(map[string]string{"id": remote, "state": "cancelled"})
				case r.URL.Path == "/v1/jobs/"+remote+"/ack":
					ack++
					out.WriteHeader(204)
				default:
					create++
					http.Error(out, "unexpected", 500)
				}
			}))
			defer server.Close()
			c := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}
			if err = s.reconcileDubbingOperations(ctx, c, true); err != nil {
				t.Fatal(err)
			}
			var retired bool
			var stored string
			if err = s.DB.QueryRow(ctx, `SELECT retired,remote_id FROM dubbing_operations WHERE key=$1`, key).Scan(&retired, &stored); err != nil {
				t.Fatal(err)
			}
			if hasJob {
				if retired || stored != remote || ack != 0 {
					t.Fatal("fence mistaken for terminal")
				}
				if err = s.reconcileDubbingOperations(ctx, c, true); err != nil {
					t.Fatal(err)
				}
				if err = s.DB.QueryRow(ctx, `SELECT retired FROM dubbing_operations WHERE key=$1`, key).Scan(&retired); err != nil || !retired || ack != 1 {
					t.Fatalf("job not acknowledged: %v %d %v", retired, ack, err)
				}
			} else if !retired || stored != "" {
				t.Fatal("empty fenced job not retired")
			}
			if create != 0 {
				t.Fatal("unexpected create")
			}
		})
	}
}
