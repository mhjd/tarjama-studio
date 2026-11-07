package studio

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestKnownOversizedUploadIsRejectedBeforeProjectMutation(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/api/projects/synthetic/media", nil)
	req.ContentLength = MaxMediaBytes + 1
	w := httptest.NewRecorder()
	// No identity or store: reaching either would panic, so rejection is early.
	(&API{}).upload(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "1 Gio") {
		t.Fatalf("oversized upload response %d: %s", w.Code, w.Body.String())
	}
}
