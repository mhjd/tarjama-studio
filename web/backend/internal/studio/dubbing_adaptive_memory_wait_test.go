package studio

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func adaptiveMemoryFixture(t *testing.T, s *Store) (string, Project, DubbingWork, string) {
	t.Helper()
	ctx := context.Background()
	owner, p := fixture(t, s)
	media := id() + ".mp4"
	sha := strings.Repeat("a", 64)
	var original string
	var err error
	p, err = s.Mutate(ctx, owner, p.ID, func(q *Project, tx pgx.Tx) error {
		q.Stage = "ready"
		q.ConfirmedReview = q.Version
		q.Media = media
		q.MediaIdentity = &MediaIdentity{Name: media, SHA256: sha, Size: 100, Generation: q.Generation}
		q.Segments = []Segment{{ID: "one", Start: 0, End: 2000, Arabic: "نص", French: "Bonjour à tous, ensuite continuons ensemble.", Version: 1}}
		if e := enqueue(ctx, tx, owner, *q, "export_fr_low"); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE project_id=$1`, q.ID).Scan(&original); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE jobs SET state='succeeded' WHERE id=$1`, original); e != nil {
			return e
		}
		return enqueueDubbingRecipe(ctx, tx, owner, *q, original, "4482", "low", directDubbingRecipe)
	})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.ClaimDubbing(ctx)
	if err != nil || w.Ordinal != 0 || w.Phase != "synthesize" {
		t.Fatal("claim", err)
	}
	pin := id()
	if _, err = s.DB.Exec(ctx, `INSERT INTO source_pin_operations(key,owner_id,project_id,media,generation,source_version,job_id,state,size,sha256) VALUES($1,$2,$3,$4,$5,$6,$7,'committed',100,$8)`, pin, owner, p.ID, media, p.Generation, p.Version, w.ID, sha); err != nil {
		t.Fatal(err)
	}
	parent, err := contextParentKey(w)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := newDubbingContextTree(parent, w.Paragraphs[0].Text, w.Paragraphs[0].Start, w.Paragraphs[0].End)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := s.saveDubbingContextTree(ctx, w, 0, tree)
	if err != nil {
		t.Fatal(err)
	}
	next := cloneContext(tree)
	if err = next.split(w.Paragraphs[0].Text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	rev, err = s.saveDubbingContextTree(ctx, w, rev, next)
	if err != nil {
		t.Fatal(err)
	}
	leaves, err := next.leaves(w.Paragraphs[0].Text)
	if err != nil || len(leaves) != 2 {
		t.Fatal(err)
	}
	completed := cloneContext(next)
	if err = completed.completeGuarded(w.Paragraphs[0].Text, leaves[0].Path, strings.Repeat("b", 32), strings.Repeat("c", 64), 500, qualifiedContextRunnerSHA); err != nil {
		t.Fatal(err)
	}
	rev, err = s.saveDubbingContextTree(ctx, w, rev, completed)
	if err != nil {
		t.Fatal(err)
	}
	acked := cloneContext(completed)
	if err = acked.acknowledge(w.Paragraphs[0].Text, leaves[0].Path, strings.Repeat("b", 32)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.saveDubbingContextTree(ctx, w, rev, acked); err != nil {
		t.Fatal(err)
	}
	return owner, p, w, pin
}

func TestAdaptiveMemoryWaitTwoIncidentsPostgres(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p, w, pin := adaptiveMemoryFixture(t, s)
	var firstSibling string
	var keys []string
	states := map[string]string{}
	acks := 0
	broker := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		for remote, state := range states {
			switch {
			case r.Method == "GET" && r.URL.Path == "/v1/jobs/"+remote:
				_ = json.NewEncoder(out).Encode(map[string]any{"id": remote, "state": state, "final_state": "cancelled", "error": "memory_below_threshold", "outputs": map[string]any{}})
				return
			case r.Method == "POST" && r.URL.Path == "/v1/jobs/"+remote+"/ack":
				states[remote] = "acknowledged"
				acks++
				out.WriteHeader(204)
				return
			}
		}
		http.NotFound(out, r)
	}))
	defer broker.Close()
	client := &IsolatedClient{URL: broker.URL, Token: "synthetic", HTTP: broker.Client()}
	for attempt := 0; attempt < 2; attempt++ {
		tree, _, err := s.loadDubbingContextTree(ctx, w)
		if err != nil {
			t.Fatal(err)
		}
		leaves, err := tree.leaves(w.Paragraphs[0].Text)
		if err != nil || len(leaves) != 2 {
			t.Fatal(err)
		}
		sibling, err := contextFragmentKeyForWork(w, tree, w.Paragraphs[0].Text, leaves[0])
		if err != nil {
			t.Fatal(err)
		}
		if attempt == 0 {
			firstSibling = sibling
		} else if sibling != firstSibling {
			t.Fatal("completed sibling key changed")
		}
		key, err := contextFragmentKeyForWork(w, tree, w.Paragraphs[0].Text, leaves[1])
		if err != nil {
			t.Fatal(err)
		}
		if attempt > 0 && key == keys[0] {
			t.Fatal("retry repeated retired key")
		}
		keys = append(keys, key)
		remote := id()
		states[remote] = "cancelled"
		if err = s.recordDubbingOperation(ctx, w, key, "tarjama-tts-qwen-4cpu-v1"); err != nil {
			t.Fatal(err)
		}
		if err = s.recordDubbingRemote(ctx, w, key, remote); err != nil {
			t.Fatal(err)
		}
		if err = s.waitForDubbingMemory(ctx, w, &dubbingMemoryStop{key: key, remote: remote, reason: "memory_below_threshold"}); err != nil {
			t.Fatal(err)
		}
		if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
			t.Fatal(err)
		}
		if err = s.reconcileDubbingMemory(ctx, client); err != nil {
			t.Fatal(err)
		}
		if _, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET next_attempt_at=now()-interval '1 second' WHERE id=$1`, w.ID); err != nil {
			t.Fatal(err)
		}
		w, err = s.ClaimDubbing(ctx)
		if err != nil || w.Ordinal != 0 || w.Phase != "synthesize" {
			t.Fatal("reclaim", err)
		}
	}
	if acks != 2 || len(w.MemoryRetryChains[recoveryUnit{0, "synthesize"}]) != 2 {
		t.Fatal("retry chain", acks)
	}
	tree, _, err := s.loadDubbingContextTree(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	leaves, err := tree.leaves(w.Paragraphs[0].Text)
	if err != nil {
		t.Fatal(err)
	}
	third, err := contextFragmentKeyForWork(w, tree, w.Paragraphs[0].Text, leaves[1])
	if err != nil || third == keys[0] || third == keys[1] {
		t.Fatal("third key", third, err)
	}
	if key, err := contextFragmentKeyForWork(w, tree, w.Paragraphs[0].Text, leaves[0]); err != nil || key != firstSibling || !leaves[0].Acknowledged {
		t.Fatal("sibling lost", err)
	}
	var pinState string
	if err = s.DB.QueryRow(ctx, `SELECT state FROM source_pin_operations WHERE key=$1`, pin).Scan(&pinState); err != nil || pinState != "committed" {
		t.Fatal("pin", err)
	}
	if err = s.recordDubbingOperation(ctx, w, third, "tarjama-tts-qwen-4cpu-v1"); err != nil {
		t.Fatal(err)
	}
	lastRemote := id()
	if err = s.recordDubbingRemote(ctx, w, third, lastRemote); err != nil {
		t.Fatal(err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, w.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, w, &dubbingMemoryStop{key: third, remote: lastRemote, reason: "memory_below_threshold"}); !errors.Is(err, ErrConflict) {
		t.Fatal("user cancellation bypassed", err)
	}
}

func TestAdaptiveMemoryWaitRejectsChangedProjectPostgres(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, p, w, _ := adaptiveMemoryFixture(t, s)
	tree, _, err := s.loadDubbingContextTree(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	leaves, err := tree.leaves(w.Paragraphs[0].Text)
	if err != nil {
		t.Fatal(err)
	}
	key, err := contextFragmentKeyForWork(w, tree, w.Paragraphs[0].Text, leaves[1])
	if err != nil {
		t.Fatal(err)
	}
	if err = s.recordDubbingOperation(ctx, w, key, "tarjama-tts-qwen-4cpu-v1"); err != nil {
		t.Fatal(err)
	}
	remote := id()
	if err = s.recordDubbingRemote(ctx, w, key, remote); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DB.Exec(ctx, `UPDATE projects SET document=jsonb_set(document,'{version}',to_jsonb(((document->>'version')::bigint+1))) WHERE id=$1`, p.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.waitForDubbingMemory(ctx, w, &dubbingMemoryStop{key: key, remote: remote, reason: "memory_below_threshold"}); !errors.Is(err, ErrConflict) {
		t.Fatal("stale version accepted", err)
	}
	var waits int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_memory_waits WHERE job_id=$1`, w.ID).Scan(&waits); err != nil || waits != 0 {
		t.Fatal("stale wait persisted", waits, err)
	}
}
