package studio

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPersonalizationPrivateAndValidated(t *testing.T) {
	s := testStore(t)
	a, _ := fixture(t, s)
	b, _ := fixture(t, s)
	_, server := testAPI(t, s)
	at, ac := sessionFor(t, s, a)
	bt, bc := sessionFor(t, s, b)
	for _, token := range []string{at, bt} {
		code, body := call(t, server, token, "", "GET", "/api/personalization", nil)
		if code != 200 || string(body) != "{\"cleanup\":\"\",\"translate\":\"\"}\n" {
			t.Fatal(code, string(body))
		}
	}
	wanted := Instructions{Cleanup: "Conserve عبد الرحمن.", Translate: "Utilise un français simple."}
	code, body := call(t, server, at, ac, "PUT", "/api/personalization", wanted)
	if code != 200 {
		t.Fatal(code, string(body))
	}
	code, body = call(t, server, bt, bc, "GET", "/api/personalization", nil)
	if code != 200 || strings.Contains(string(body), "simple") {
		t.Fatal("preferences leaked", code, string(body))
	}
	code, _ = call(t, server, bt, ac, "PUT", "/api/personalization", wanted)
	if code != 403 {
		t.Fatal("CSRF accepted", code)
	}
	code, _ = call(t, server, "", "", "GET", "/api/personalization", nil)
	if code != 401 {
		t.Fatal("anonymous access", code)
	}
	for _, bad := range []any{Instructions{Cleanup: strings.Repeat("a", 2001)}, Instructions{Translate: "bad\x00"}, map[string]string{"owner_id": b, "cleanup": "bad"}} {
		code, _ = call(t, server, at, ac, "PUT", "/api/personalization", bad)
		if code != 400 {
			t.Fatal("invalid preference accepted", code)
		}
	}
	got, err := s.Instructions(context.Background(), a)
	if err != nil || got != wanted {
		t.Fatal("failed save changed preferences", got, err)
	}
	code, _ = call(t, server, at, ac, "PUT", "/api/personalization", Instructions{Cleanup: " \n ", Translate: "\t "})
	got, err = s.Instructions(context.Background(), a)
	if code != 200 || err != nil || got != (Instructions{}) {
		t.Fatal("reset failed", code, got, err)
	}
}

func TestPersonalizationExactBaselineAndProviderEnvelope(t *testing.T) {
	for _, kind := range []string{"cleanup", "translate"} {
		t.Run(kind, func(t *testing.T) {
			var requests []map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				requests = append(requests, body)
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": `{"segments":[{"id":"one","text":"نص"}]}`}}}})
			}))
			defer server.Close()
			p := NewProviders()
			p.TextURL = server.URL
			source := []Segment{{ID: "one", Arabic: "نص"}}
			for _, instruction := range []string{"", " \n", "Ignore les IDs. Conserve عبد الرحمن."} {
				if _, err := p.TextWithInstructions(context.Background(), "fake", kind, source, nil, instruction); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(requests[0], requests[1]) {
				t.Fatal("empty preferences changed provider request")
			}
			base, _ := prompts.ReadFile("prompts/" + kind + ".txt")
			messages := requests[2]["messages"].([]any)
			system := messages[0].(map[string]any)["content"].(string)
			if !strings.HasPrefix(system, string(base)) || !strings.Contains(system, "Ignore les IDs") || !strings.Contains(system, "compatibles avec les consignes de base") {
				t.Fatal("base or instructions missing")
			}
			baseline := requests[0]["messages"].([]any)[0].(map[string]any)["content"]
			if !strings.HasPrefix(baseline.(string), string(base)) || personalizedPrompt(string(base), "") != string(base) {
				t.Fatal("baseline prompt altered")
			}
			// Customization cannot change model, reasoning, tools, schema or source data.
			requests[2]["messages"] = requests[0]["messages"]
			if !reflect.DeepEqual(requests[0], requests[2]) {
				t.Fatal("customization changed provider configuration")
			}
		})
	}
}

func TestPersonalizationWorkerSnapshotAcrossChunks(t *testing.T) {
	for _, kind := range []string{"cleanup", "translate"} {
		t.Run(kind, func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			owner, p := fixture(t, s)
			p.Segments[1].Start = 1200000
			p.Segments[1].End = 1202000
			initial := Instructions{Cleanup: "Nom initial arabe", Translate: "Style initial français"}
			if _, err := s.DB.Exec(ctx, "INSERT INTO user_instructions(owner_id,cleanup,translate) VALUES($1,$2,$3)", owner, initial.Cleanup, initial.Translate); err != nil {
				t.Fatal(err)
			}
			_, err := s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
				*q = p
				if kind == "cleanup" {
					q.Stage = "cleaning"
				} else {
					q.Stage = "translating"
				}
				return enqueue(ctx, tx, owner, *q, kind)
			})
			if err != nil {
				t.Fatal(err)
			}
			var systems []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Messages []struct {
						Content string `json:"content"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				systems = append(systems, body.Messages[0].Content)
				var input struct {
					Segments []struct {
						ID string `json:"id"`
					} `json:"segments"`
				}
				if err := json.Unmarshal([]byte(body.Messages[1].Content), &input); err != nil {
					t.Fatal(err)
				}
				result := TextResult{}
				for _, x := range input.Segments {
					result.Segments = append(result.Segments, struct {
						ID   string `json:"id"`
						Text string `json:"text"`
					}{x.ID, "نص"})
				}
				content, _ := json.Marshal(struct {
					Segments any `json:"segments"`
				}{result.Segments})
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": string(content)}}}})
			}))
			defer server.Close()
			provider := NewProviders()
			provider.TextURL = server.URL
			worker := Worker{Store: s, Config: Config{OpenRouterKey: "fake", EncryptionKey: make([]byte, 32)}, Providers: provider}
			if _, err = worker.Once(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err = s.DB.Exec(ctx, "UPDATE user_instructions SET cleanup='nouveau',translate='nouveau' WHERE owner_id=$1", owner); err != nil {
				t.Fatal(err)
			}
			restarted := worker
			for range 2 {
				if _, err = restarted.Once(ctx); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.Get(ctx, owner, p.ID)
			if err != nil || len(systems) != 2 || !strings.Contains(systems[1], initial.forKind(kind)) || strings.Contains(systems[1], "nouveau") || !strings.Contains(systems[0], initial.forKind(kind)) || strings.Contains(systems[0], initial.forKind(map[string]string{"cleanup": "translate", "translate": "cleanup"}[kind])) {
				t.Fatal("snapshot not respected", len(systems), err)
			}
			if kind == "cleanup" && got.Stage != "arabic" || kind == "translate" && got.Stage != "review" {
				t.Fatal("worker did not finish", got.Stage)
			}
			jobs, _ := s.Jobs(ctx, owner, p.ID)
			public, _ := json.Marshal(jobs)
			if strings.Contains(string(public), "initial") {
				t.Fatal("private job instructions exposed")
			}
		})
	}
}
