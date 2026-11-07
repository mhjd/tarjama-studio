package studio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPinCreateUsesDedicatedBoundedHeaderDeadline(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(80 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	transport := &http.Transport{ResponseHeaderTimeout: 20 * time.Millisecond}
	original := &http.Client{Transport: transport, Timeout: time.Minute}
	c := &IsolatedClient{URL: server.URL, Token: "synthetic", HTTP: original}
	specialized, closeIdle := c.clientForRequest(http.MethodPost, "/v1/pins")
	defer closeIdle()
	cloned, ok := specialized.Transport.(*http.Transport)
	if !ok || specialized == original || cloned == transport || cloned.ResponseHeaderTimeout != 4*time.Minute || specialized.Timeout != original.Timeout || !cloned.DisableKeepAlives {
		t.Fatal("incorrect dedicated pin client")
	}
	if transport.ResponseHeaderTimeout != 20*time.Millisecond {
		t.Fatal("shared transport was modified")
	}
	for _, x := range []struct{ method, path string }{{http.MethodGet, "/v1/pins"}, {http.MethodPost, "/v1/pins/abc/commit"}, {http.MethodPost, "/v1/jobs"}} {
		got, closeFn := c.clientForRequest(x.method, x.path)
		closeFn()
		if got != original {
			t.Fatal("unrelated operation received pin timeout", x)
		}
	}
	if _, err := c.do(context.Background(), http.MethodPost, "/v1/jobs", nil, 0, nil); err == nil {
		t.Fatal("ordinary deadline did not expire")
	}
	response, err := c.do(context.Background(), http.MethodPost, "/v1/pins", nil, 0, nil)
	if err != nil {
		t.Fatal("pin creation timed out", err)
	}
	response.Body.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = c.do(ctx, http.MethodPost, "/v1/pins", nil, 0, nil); err != context.Canceled {
		t.Fatal("cancellation not propagated", err)
	}
}

func TestSourcePinDelayedReceiptUsesOneDurableIntent(t *testing.T) {
	store, owner, project, fake, coordinator := pinFixture(t)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/pins" {
			time.Sleep(80 * time.Millisecond)
		}
		fake.serve(w, r)
	}))
	defer slow.Close()
	coordinator.Client = &IsolatedClient{URL: slow.URL, Token: "synthetic", HTTP: &http.Client{Timeout: time.Second, Transport: &http.Transport{ResponseHeaderTimeout: 20 * time.Millisecond}}}
	key, err := coordinator.BeginBackfill(context.Background(), owner, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := coordinator.Advance(context.Background(), key)
	if err != nil || state != "retired" {
		t.Fatal("delayed pin not recovered", state, err)
	}
	var count int
	if err = store.DB.QueryRow(context.Background(), `SELECT count(*) FROM source_pin_operations WHERE project_id=$1`, project.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("duplicate pin intent", count, err)
	}
	fake.mu.Lock()
	requests := len(fake.requests)
	fake.mu.Unlock()
	if requests != 1 {
		t.Fatal("unexpected remote pin creations", requests)
	}
}
