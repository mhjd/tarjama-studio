package studio

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestReviewPreferencesFollowAccount(t *testing.T) {
	s := testStore(t)
	alice, _ := fixture(t, s)
	bob, _ := fixture(t, s)
	_, server := testAPI(t, s)
	at, ac := sessionFor(t, s, alice)
	second, secondCSRF := sessionFor(t, s, alice)
	bt, bc := sessionFor(t, s, bob)
	const path = "/api/personalization/review"

	check := func(token string, expected string) {
		t.Helper()
		code, body := call(t, server, token, "", "GET", "/api/session", nil)
		var response map[string]json.RawMessage
		if code != http.StatusOK || json.Unmarshal(body, &response) != nil || string(response["power_user"]) != expected {
			t.Fatalf("session preference %s, expected %s (HTTP %d)", response["power_user"], expected, code)
		}
	}
	update := func(token, csrf string, payload any, want int) {
		t.Helper()
		code, body := call(t, server, token, csrf, "PUT", path, payload)
		if code != want {
			t.Fatalf("update returned HTTP %d, want %d: %s", code, want, body)
		}
	}

	on := map[string]any{"power_user": true}
	off := map[string]any{"power_user": false}
	legacyOn := map[string]any{"power_user": true, "only_if_unset": true}
	check(at, "null")
	update("", "", on, http.StatusUnauthorized)
	update(bt, ac, on, http.StatusForbidden)
	update(at, ac, map[string]any{"owner_id": bob, "power_user": true}, http.StatusBadRequest)
	update(at, ac, map[string]any{"power_user": nil}, http.StatusBadRequest)
	check(at, "null")

	update(at, ac, legacyOn, http.StatusOK)
	check(second, "true")
	check(bt, "null")
	update(second, secondCSRF, off, http.StatusOK)
	update(at, ac, legacyOn, http.StatusOK)
	check(at, "false")

	update(bt, bc, on, http.StatusOK)
	check(at, "false")
	check(bt, "true")
}
