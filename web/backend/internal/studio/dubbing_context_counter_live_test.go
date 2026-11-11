package studio

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Explicit administrator-only qualification of vocabulary counting. This
// test never constructs a synthesis executor or starts a dubbing worker.
func TestContextCounterLiveOnly(t *testing.T) {
	if os.Getenv("TARJAMA_CONTEXT_COUNTER_LIVE") != "1" {
		t.Skip("explicit private counter qualification required")
	}
	address := os.Getenv("TARJAMA_CONTEXT_COUNTER_ADDRESS")
	if address == "" {
		address = "https://10.42.0.1:40007"
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || (u.Hostname() != "10.42.0.1" && u.Hostname() != "127.0.0.1") || u.Port() != "40007" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("private broker address required")
	}
	readPath := func(name string) string {
		p := os.Getenv(name)
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			t.Fatal("private identity path required", name)
		}
		return p
	}
	tokenPath := readPath("TARJAMA_CONTEXT_COUNTER_TOKEN_FILE")
	data, err := os.ReadFile(tokenPath)
	if err != nil || len(data) > 8192 || strings.TrimSpace(string(data)) == "" {
		t.Fatal("private credential unavailable")
	}
	client, err := NewIsolatedMTLSClient(address, strings.TrimSpace(string(data)), readPath("TARJAMA_CONTEXT_COUNTER_CA_FILE"), readPath("TARJAMA_CONTEXT_COUNTER_CERT_FILE"), readPath("TARJAMA_CONTEXT_COUNTER_KEY_FILE"))
	if err != nil {
		t.Fatal("private mTLS client refused")
	}
	defer client.HTTP.CloseIdleConnections()
	root := readPath("TARJAMA_CONTEXT_COUNTER_ROOT")
	if candidateDirectory(root) != nil {
		t.Fatal("private counter cache unavailable")
	}
	counter := brokerContextCounter{Client: client, Root: root}
	payload, err := contextRunnerPayload("Bonjour à tous. Une ligne\\nreste littérale.\nEt voici la suite.\n")
	if err != nil {
		t.Fatal("synthetic fixture refused")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	receipt, err := counter.Count(ctx, payload)
	if err != nil {
		t.Fatal("private counter qualification failed; preserve broker receipts")
	}
	replay, err := counter.Count(ctx, payload)
	if err != nil || receipt != replay {
		t.Fatal("private counter replay failed; preserve receipts")
	}
	t.Logf("wrapped_tokens=%d prompt_positions_with_voice=%d context_tokens=%d frame_limit=%d", receipt.WrappedTokens, receipt.PromptPositions, receipt.ContextTokens, receipt.FrameLimit)
	t.Log("PASS_PRIVATE_CONTEXT_COUNTER_ONLY; no synthesis or worker")
}
