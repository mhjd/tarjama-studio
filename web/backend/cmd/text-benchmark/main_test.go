package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReasoningOverrideAuditsTheActualWireBody(t *testing.T) {
	var received []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received, _ = io.ReadAll(r.Body)
		if r.ContentLength != int64(len(received)) {
			t.Error("wrong HTTP content length")
		}
		var body map[string]any
		if json.Unmarshal(received, &body) != nil {
			t.Error("invalid wire JSON")
		}
		effort, _ := body["reasoning"].(map[string]any)
		if effort["effort"] != "medium" {
			t.Error("reasoning override lost")
		}
		w.Write([]byte(`{"usage":{"cost":0}}`))
	}))
	defer server.Close()
	dir := t.TempDir()
	transport := auditTransport{dir: dir, base: http.DefaultTransport, reasoning: "medium"}
	req, _ := http.NewRequest("POST", server.URL, bytes.NewReader([]byte(`{"model":"fixture"}`)))
	req.Header.Set("Authorization", "Bearer secret-fixture")
	response, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	saved, err := os.ReadFile(filepath.Join(dir, "request-01.json"))
	if err != nil || !bytes.Equal(saved, received) || bytes.Contains(saved, []byte("secret-fixture")) {
		t.Fatal("audit must match sent body and omit credentials", err)
	}
}
