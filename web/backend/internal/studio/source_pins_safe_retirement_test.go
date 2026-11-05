package studio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSafePinRetirementRequiresTerminalReceipt(t *testing.T) {
	key := strings.Repeat("a", 32)
	for _, tc := range []struct {
		name   string
		status int
		body   string
		valid  bool
	}{
		{"in progress", 202, `{"id":"` + key + `","state":"closing"}`, false},
		{"missing", 404, "", false},
		{"empty", 200, "", false},
		{"wrong identity", 200, `{"id":"` + strings.Repeat("b", 32) + `","state":"retired"}`, false},
		{"wrong state", 200, `{"id":"` + key + `","state":"pending"}`, false},
		{"trailing data", 200, `{"id":"` + key + `","state":"retired"} {}`, false},
		{"confirmed", 200, `{"id":"` + key + `","state":"retired"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/v1/pins/"+key+"/retire-safe-v1" {
					t.Error("wrong request")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			c := SourcePinCoordinator{Client: &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: server.Client()}}
			err := c.retirePinSafely(context.Background(), key)
			if (err == nil) != tc.valid {
				t.Fatal("unexpected outcome", err)
			}
		})
	}
}

func TestSafeRetirementPersistsIntentBeforeRemoteAndRetries(t *testing.T) {
	s, owner, p, _, _ := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	fake, client := newPinFake(t)
	c := SourcePinCoordinator{Store: s, Client: client}
	key, err := c.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if state, e := c.Advance(ctx, key); e != nil || state != "committed" {
		t.Fatal(state, e)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, w.ID); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/pins/"+key+"/retire-safe-v1" {
			t.Error("wrong operation")
			out.WriteHeader(404)
			return
		}
		var state string
		if e := s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, key).Scan(&state); e != nil || state != "retire_requested" {
			t.Error("intent missing", state, e)
		}
		attempts++
		if attempts == 1 {
			out.WriteHeader(202)
			return
		}
		_, _ = fmt.Fprintf(out, `{"id":%q,"state":"retired"}`, key)
	}))
	defer srv.Close()
	c.Client = &IsolatedClient{URL: srv.URL, Token: "synthetic", HTTP: srv.Client()}
	c.SafeRetirement = true
	if err = c.ReconcilePending(ctx); err != nil {
		t.Fatal("pending retirement blocked the worker", err)
	}
	if state := pinState(t, s, key); state != "retire_requested" {
		t.Fatal(state)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET next_attempt_at=now() WHERE key=$1`, key); err != nil {
		t.Fatal(err)
	}
	if err = c.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "retired" || attempts != 2 {
		t.Fatal("retry failed", err)
	}
	// This fake represents the old pin API: the new retirement test is deliberately
	// independent from its legacy /retire semantics.
	_ = fake
}

func TestSafeRetirementNeverClosesActiveJob(t *testing.T) {
	s, owner, p, _, _ := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	_, client := newPinFake(t)
	c := SourcePinCoordinator{Store: s, Client: client}
	key, err := c.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if state, e := c.Advance(ctx, key); e != nil || state != "committed" {
		t.Fatal(state, e)
	}
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) { called = true; out.WriteHeader(500) }))
	defer srv.Close()
	c.Client = &IsolatedClient{URL: srv.URL, Token: "synthetic", HTTP: srv.Client()}
	c.SafeRetirement = true
	if err = c.ReconcilePending(ctx); err != nil || called || pinState(t, s, key) != "committed" {
		t.Fatal("active pin closed", err)
	}
}

func TestSafeRetirementSurvivesDeletionAndLostResponse(t *testing.T) {
	s, owner, p, _, _ := pinFixture(t)
	ctx := context.Background()
	w := pinDubbingWork(t, s, owner, p)
	_, client := newPinFake(t)
	c := SourcePinCoordinator{Store: s, Client: client}
	key, err := c.BeginDubbing(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	if state, e := c.Advance(ctx, key); e != nil || state != "committed" {
		t.Fatal(state, e)
	}
	if _, err = s.DB.Exec(ctx, `DELETE FROM projects WHERE id=$1 AND owner_id=$2`, p.ID, owner); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			h := out.(http.Hijacker)
			conn, _, e := h.Hijack()
			if e != nil {
				t.Error(e)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = fmt.Fprintf(out, `{"id":%q,"state":"retired"}`, key)
	}))
	defer srv.Close()
	c.Client = &IsolatedClient{URL: srv.URL, Token: "synthetic", HTTP: srv.Client()}
	c.SafeRetirement = true
	if err = c.ReconcilePending(ctx); err == nil || pinState(t, s, key) != "retire_requested" {
		t.Fatal("lost response discarded", err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE source_pin_operations SET next_attempt_at=now() WHERE key=$1`, key); err != nil {
		t.Fatal(err)
	}
	if err = c.ReconcilePending(ctx); err != nil || pinState(t, s, key) != "retired" || attempts != 2 {
		t.Fatal("resume after deletion", err)
	}
}
