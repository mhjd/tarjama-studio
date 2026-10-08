package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranslationResearchAndProvenance(t *testing.T) {
	for _, forged := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			tools, ok := body["tools"].([]any)
			if !ok || len(tools) != 0 {
				t.Error("unexpected network tool declarations")
			}
			encoded, _ := json.Marshal(tools)
			if strings.Contains(string(encoded), "web_search") || strings.Contains(string(encoded), "web_fetch") || body["plugins"] != nil {
				t.Error("Internet tools enabled")
			}
			instruction, _ := json.Marshal(body["messages"])
			for _, rule := range []string{"quran_fr", "Les outils de hadith sont désactivés", "Parallel"} {
				if !strings.Contains(string(instruction), rule) {
					t.Error("lost desktop rule", rule)
				}
			}
			for _, retired := range []string{"sahih_ar", "hadith_ar"} {
				if strings.Contains(string(instruction), retired) {
					t.Error("prompt still advertises a disabled tool", retired)
				}
			}
			content := `{"segments":[{"id":"a","text":"Bonjour"}]}`
			if forged {
				content = `{"segments":[{"id":"a","text":"Bonjour"}],"grounding":{"verified":true}}`
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
				"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": content},
				"groundingMetadata": map[string]any{"webSearchQueries": []string{"site:quran.com test"}},
			}}})
		}))
		p := NewProviders()
		p.TextURL = server.URL
		result, err := p.Text(context.Background(), "fixture", "translate", []Segment{{ID: "a", Arabic: "سلام"}}, nil)
		server.Close()
		if forged {
			if err == nil {
				t.Fatal("model forged provenance")
			}
			continue
		}
		if err != nil || !strings.Contains(string(result.Grounding), `"engine":"local-only"`) || strings.Contains(string(result.Grounding), "site:quran.com") {
			t.Fatal("native metadata was trusted or application audit lost", err)
		}
	}
}

func TestGeminiCredentialRemainsHistoricalOnly(t *testing.T) {
	s := testStore(t)
	owner, _ := fixture(t, s)
	a, server := testAPI(t, s)
	old, e := seal(a.Config.EncryptionKey, owner, "gemini", "historical-secret")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec(context.Background(), "INSERT INTO credentials(owner_id,provider,ciphertext) VALUES($1,'gemini',$2)", owner, old); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Key(context.Background(), a.Config, owner, "gemini"); e == nil {
		t.Fatal("retired credential used")
	}
	if e = s.SetKey(context.Background(), a.Config, owner, "gemini", "new-value"); e == nil {
		t.Fatal("retired provider accepted")
	}
	token, csrf := sessionFor(t, s, owner)
	code, body := call(t, server, token, csrf, "GET", "/api/credentials", nil)
	if code != 200 || strings.Contains(string(body), "gemini") || !strings.Contains(string(body), "openrouter") {
		t.Fatal(code, string(body))
	}
	if e = s.Migrate(context.Background()); e != nil {
		t.Fatal("migration is not repeatable", e)
	}
	var retained bool
	if e = s.DB.QueryRow(context.Background(), "SELECT EXISTS(SELECT 1 FROM credentials WHERE owner_id=$1 AND provider='gemini')", owner).Scan(&retained); e != nil || !retained {
		t.Fatal("legacy key deleted", e)
	}
}

func TestCorrectionAndTranslationKeepLocalToolsWithoutInternet(t *testing.T) {
	for _, kind := range []string{"cleanup", "translate"} {
		t.Run(kind, func(t *testing.T) {
			local := &auditReferenceTools{}
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Fatal("invalid request")
				}
				tools := body["tools"].([]any)
				if len(tools) != 1 || body["plugins"] != nil || body["max_tool_calls"] != nil {
					t.Fatal("Internet capability present")
				}
				tool := tools[0].(map[string]any)
				if tool["type"] != "function" || tool["function"].(map[string]any)["name"] != "quran_fr" {
					t.Error("unexpected tool")
				}
				if calls == 1 {
					auditToolResponse(w, 1)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": `{"segments":[{"id":"a","text":"نص"}]}`}}}})
			}))
			defer server.Close()
			provider := NewProviders()
			provider.TextURL = server.URL
			provider.References = local
			result, err := provider.Text(context.Background(), "fixture", kind, []Segment{{ID: "a", Arabic: "نص"}}, nil)
			if err != nil || calls != 2 || local.calls != 1 || len(result.Segments) != 1 || !strings.Contains(string(result.Grounding), `"engine":"local-only"`) {
				t.Fatal(result, err, calls, local.calls)
			}
		})
	}
}
