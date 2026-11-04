package studio

import (
	"context"
	"crypto/tls"
	"net/http"
	"os"
	"strings"
	"testing"
)

// Explicit, isolated pod test of an administrator-provided synthetic job.
// It does not test creation of the render or full worker execution.
func TestDubbingHandoffPodLive(t *testing.T) {
	if os.Getenv("TARJAMA_HANDOFF_POD_TEST") != "1" {
		t.Skip("qualification explicite requise")
	}
	job := os.Getenv("TARJAMA_HANDOFF_TEST_JOB")
	if !safeID.MatchString(job) {
		t.Fatal("identifiant du travail synthétique requis")
	}
	token, err := os.ReadFile("/run/vps-tts-test-client/token")
	if err != nil {
		t.Fatal("identité de test absente")
	}
	c, err := NewIsolatedMTLSClient("https://10.42.0.1:40006", strings.TrimSpace(string(token)), "/run/vps-tts-test-client/server.crt", "/run/vps-tts-test-client/client.crt", "/run/vps-tts-test-client/client.key")
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := c.HTTP.Transport.(*http.Transport)
	if !ok {
		t.Fatal("transport invalide")
	}
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	transport.TLSClientConfig.MinVersion = tls.VersionTLS12
	ctx := context.Background()
	op, err := c.status(ctx, job)
	if err != nil || op.State != "succeeded" {
		t.Fatal("travail synthétique non terminé", err)
	}
	receipt, err := c.directHandoff(ctx, job, true)
	if err != nil {
		t.Fatal("création de remise", err)
	}
	replayed, err := c.directHandoff(ctx, job, true)
	if err != nil || replayed != receipt {
		t.Fatal("reprise de remise", err)
	}
	fp := inputFingerprint{Size: receipt.Size, SHA256: receipt.SHA256}
	if err = verifyQuarantinedRender("/delivery", job, fp); err != nil {
		t.Fatal("fichier monté invalide", err)
	}
	if err = c.action(ctx, job, "ack"); err != nil {
		t.Fatal("ACK", err)
	}
	after, err := c.directHandoff(ctx, job, false)
	if err != nil || after != receipt {
		t.Fatal("remise perdue après ACK", err)
	}
	if err = verifyQuarantinedRender("/delivery", job, fp); err != nil {
		t.Fatal("fichier perdu après ACK", err)
	}
	// Keep the handoff for administrator-controlled cleanup; this test never
	// deletes it and never operates on a job discovered from a listing.
}
