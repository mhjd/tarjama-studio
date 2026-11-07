package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLongPinGetReceiptDecodes(t *testing.T) {
	var got struct {
		sourcePinReceipt
		Stage string `json:"stage"`
	}
	if err := json.Unmarshal([]byte(`{"id":"1234","stage":"ready","size":315186658}`), &got); err != nil || got.ID != "1234" || got.Stage != "ready" || got.Size != 315186658 {
		t.Fatal("GET receipt decoding failed", got, err)
	}
}

// Opt-in private broker test; never invoked by the application or ordinary tests.
func TestPrivateLongPinRealClient(t *testing.T) {
	if os.Getenv("TARJAMA_LONG_PIN_LIVE") != "confirmed-private-qualification" {
		t.Skip("explicit private long-pin qualification required")
	}
	identity := qualificationMTLSIdentity{Address: "https://10.42.0.1:40007", TokenFile: "/run/tarjama-pin-candidate/token", CAFile: "/run/tarjama-pin-candidate/server.crt", CertFile: "/run/tarjama-pin-candidate/client.crt", KeyFile: "/run/tarjama-pin-candidate/client.key"}
	client, err := identity.client()
	if err != nil {
		t.Fatal("private client unavailable")
	}
	defer client.HTTP.CloseIdleConnections()
	req := sourcePinRequest{Key: os.Getenv("TARJAMA_LONG_PIN_KEY"), Owner: os.Getenv("TARJAMA_LONG_PIN_OWNER"), Project: os.Getenv("TARJAMA_LONG_PIN_PROJECT"), Media: "137c057111f14904aba9086d91713665.mp4", Generation: 1, ExpectedSHA256: "81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa"}
	journal := os.Getenv("TARJAMA_PIN_JOURNAL_DIR")
	if !validPinRequest(req) || !filepath.IsAbs(journal) {
		t.Fatal("private identities and journal required")
	}
	info, err := os.Lstat(journal)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatal("private journal unavailable")
	}
	// Persist the exact intent before admission: never guess whether a timed-out
	// request reached the broker. The admin reconciles failures using this key.
	path := filepath.Join(journal, "long-pin-"+req.Key+".json")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal("new journal required; reconcile any existing intent")
	}
	if err = json.NewEncoder(f).Encode(req); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal("cannot persist intent")
	}
	d, err := os.Open(journal)
	if err != nil {
		t.Fatal("cannot sync journal")
	}
	err = d.Sync()
	d.Close()
	if err != nil {
		t.Fatal("cannot sync journal")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	started := time.Now()
	var receipt sourcePinReceipt
	if err := client.json(ctx, "POST", "/v1/pins", req, &receipt); err != nil {
		t.Fatal("pin creation unconfirmed: preserve journal and reconcile", err)
	}
	elapsed := time.Since(started)
	if !validPinReceipt(receipt, req) || receipt.Size != 315186658 {
		t.Fatal("pin receipt mismatch; preserve journal and reconcile")
	}
	var current struct {
		sourcePinReceipt
		Stage string `json:"stage"`
	}
	if err := client.json(ctx, "GET", "/v1/pins/"+req.Key, nil, &current); err != nil || current.Stage != "ready" || !validPinReceipt(current.sourcePinReceipt, req) || current.Size != receipt.Size {
		t.Fatal("pin GET mismatch; preserve journal")
	}
	if err := client.json(ctx, "POST", "/v1/pins/"+req.Key+"/commit", nil, nil); err != nil {
		t.Fatal("pin commit unconfirmed; preserve journal", err)
	}
	for {
		var status struct {
			ID    string `json:"id"`
			State string `json:"state"`
		}
		if err := client.json(ctx, "POST", "/v1/pins/"+req.Key+"/retire-safe-v1", nil, &status); err != nil {
			t.Fatal("pin retirement unconfirmed; preserve journal", err)
		}
		if status.ID != req.Key {
			t.Fatal("retirement identity mismatch")
		}
		if status.State == "retired" {
			break
		}
		if status.State != "closing" {
			t.Fatal("unexpected retirement state")
		}
		select {
		case <-ctx.Done():
			t.Fatal("retirement pending; preserve journal")
		case <-time.After(time.Second):
		}
	}
	current = struct {
		sourcePinReceipt
		Stage string `json:"stage"`
	}{}
	if err := client.json(ctx, "GET", "/v1/pins/"+req.Key, nil, &current); err != nil || current.ID != req.Key || current.Stage != "retired" {
		t.Fatal("retired pin unconfirmed; preserve journal")
	}
	fmt.Printf("PASS_PRIVATE_LONG_PIN_REAL_CLIENT post_ms=%d over_30_seconds=%t\n", elapsed.Milliseconds(), elapsed > 30*time.Second)
}
