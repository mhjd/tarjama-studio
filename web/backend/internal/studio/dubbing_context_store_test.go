package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDubbingContextStoreFencesAndReplay(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	owner, p, job := enqueueSyntheticDubbing(t, s)
	w, err := s.ClaimDubbing(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// This fixture is synthetic; change only its copied job snapshot to make a
	// paragraph that can be split. No media or user project is touched.
	w.Paragraphs[0].Text = "Bonjour à tous, continuons ensemble."
	_, err = s.DB.Exec(ctx, `UPDATE dubbing_jobs SET input=jsonb_set(input,'{paragraphs,0,text}',to_jsonb($2::text)) WHERE id=$1`, job, w.Paragraphs[0].Text)
	if err != nil {
		t.Fatal(err)
	}
	var projectBefore string
	if err = s.DB.QueryRow(ctx, `SELECT document::text FROM projects WHERE id=$1`, p.ID).Scan(&projectBefore); err != nil {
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
	if err != nil || rev != 1 {
		t.Fatal("create", rev, err)
	}
	rev, err = s.saveDubbingContextTree(ctx, w, 0, tree)
	if err != nil || rev != 1 {
		t.Fatal("lost response", rev, err)
	}
	next := tree
	next.Nodes = append([]dubbingContextNode(nil), tree.Nodes...)
	if err = next.split(w.Paragraphs[0].Text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	rev, err = s.saveDubbingContextTree(ctx, w, 1, next)
	if err != nil || rev != 2 {
		t.Fatal("split", rev, err)
	}
	got, gotRev, err := s.loadDubbingContextTree(ctx, w)
	if err != nil || gotRev != 2 || !reflect.DeepEqual(got, next) {
		t.Fatal("reload", gotRev, err)
	}
	if _, err = s.saveDubbingContextTree(ctx, w, 0, next); err == nil {
		t.Fatal("stale revision accepted")
	}
	leaves, err := next.leaves(w.Paragraphs[0].Text)
	if err != nil {
		t.Fatal(err)
	}
	partial := next
	partial.Nodes = append([]dubbingContextNode(nil), next.Nodes...)
	if err = partial.complete(w.Paragraphs[0].Text, leaves[0].Path, strings.Repeat("a", 32), strings.Repeat("b", 64), 500, 100, "eos"); err != nil {
		t.Fatal(err)
	}
	rev, err = s.saveDubbingContextTree(ctx, w, 2, partial)
	if err != nil || rev != 3 {
		t.Fatal("checkpoint", rev, err)
	}
	if rev, err = s.saveDubbingContextTree(ctx, w, 2, partial); err != nil || rev != 3 {
		t.Fatal("checkpoint replay", rev, err)
	}
	var units int
	if err = s.DB.QueryRow(ctx, `SELECT count(*) FROM dubbing_units WHERE job_id=$1`, job).Scan(&units); err != nil || units != 0 {
		t.Fatal("parent checkpoints changed", units, err)
	}
	var projectAfter string
	if err = s.DB.QueryRow(ctx, `SELECT document::text FROM projects WHERE id=$1`, p.ID).Scan(&projectAfter); err != nil || projectBefore != projectAfter {
		t.Fatal("project changed", err)
	}
	var raw []byte
	if err = s.DB.QueryRow(ctx, `SELECT tree FROM dubbing_context_trees WHERE job_id=$1`, job).Scan(&raw); err != nil || !json.Valid(raw) || strings.Contains(string(raw), "Bonjour") {
		t.Fatal("raw text stored", err)
	}
	if err = s.CancelDubbing(ctx, owner, p.ID, job); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.loadDubbingContextTree(ctx, w); err == nil {
		t.Fatal("cancelled lease loaded")
	}
	if _, err = s.saveDubbingContextTree(ctx, w, 3, partial); err == nil {
		t.Fatal("cancelled lease accepted")
	}
}
