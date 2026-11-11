package studio

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestContextTreeReplayAndPreserveText(t *testing.T) {
	text := "Un jour, le père était parti. Puis il revint."
	tree, err := newDubbingContextTree("dub-"+strings.Repeat("a", 64), text, 1200, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if err = tree.split(text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	if err = tree.split(text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal("idempotent split", err)
	}
	if err = tree.split(text, "0", "generation_limit", strings.Repeat("e", 32)); err != nil {
		t.Fatal(err)
	}
	leaves, err := tree.leaves(text)
	if err != nil || len(leaves) != 3 {
		t.Fatal("leaves", err)
	}
	var joined strings.Builder
	for _, n := range leaves {
		joined.WriteString(text[n.Start:n.End])
	}
	if joined.String() != text {
		t.Fatal("text lost")
	}
	before, err := tree.fragmentKey(text, leaves[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	var restored dubbingContextTree
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	after, err := restored.fragmentKey(text, leaves[0].Path)
	if err != nil || before != after || !reflect.DeepEqual(tree, restored) {
		t.Fatal("replay differs", err)
	}
	if restored.SourceStartMS != 1200 || restored.SourceEndMS != 8000 {
		t.Fatal("timestamps differ")
	}
	if restored.ready(text) {
		t.Fatal("partial tree ready")
	}
	for i, n := range leaves {
		remote := strings.Repeat(string(rune('a'+i)), 32)
		sha := strings.Repeat(string(rune('a'+i)), 64)
		if err = restored.complete(text, n.Path, remote, sha, 1000, 768, "limit"); err == nil {
			t.Fatal("truncated result accepted")
		}
		if err = restored.complete(text, n.Path, remote, sha, 1000, 0, "eos"); err == nil {
			t.Fatal("missing frame count accepted")
		}
		if err = restored.complete(text, n.Path, remote, sha, 1000, 768, "eos"); err == nil {
			t.Fatal("frame limit accepted")
		}
		if err = restored.complete(text, n.Path, remote, sha, 1000, 100, "unknown"); err == nil {
			t.Fatal("missing EOS accepted")
		}
		if err = restored.complete(text, n.Path, remote, sha, 1000, 100, "eos"); err != nil {
			t.Fatal(err)
		}
		if err = restored.complete(text, n.Path, remote, sha, 1000, 100, "eos"); err != nil {
			t.Fatal("replay", err)
		}
		if restored.ready(text) {
			t.Fatal("unacknowledged output accepted")
		}
		if err = restored.acknowledge(text, n.Path, remote); err != nil {
			t.Fatal(err)
		}
	}
	if !restored.ready(text) {
		t.Fatal("complete tree not ready")
	}
	if restored.ready(text + " autre") {
		t.Fatal("changed text accepted")
	}
}

func TestContextTreeRejectsInvalidCheckpoints(t *testing.T) {
	text := "une phrase, puis une autre"
	tree, err := newDubbingContextTree("dub-"+strings.Repeat("a", 64), text, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err = tree.split(text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	leaves, err := tree.leaves(text)
	if err != nil {
		t.Fatal(err)
	}
	remote := strings.Repeat("b", 32)
	sha := strings.Repeat("c", 64)
	if err = tree.complete(text, leaves[0].Path, remote, sha, 100, 100, "eos"); err != nil {
		t.Fatal(err)
	}
	if err = tree.complete(text, leaves[1].Path, remote, sha, 100, 100, "eos"); err == nil {
		t.Fatal("duplicate remote accepted")
	}
	if err = tree.acknowledge(text, leaves[0].Path, strings.Repeat("d", 32)); err == nil {
		t.Fatal("wrong ACK accepted")
	}
	if err = tree.complete(text, leaves[0].Path, remote, strings.Repeat("e", 64), 100, 100, "eos"); err == nil {
		t.Fatal("conflicting replay accepted")
	}
	tampered := tree
	tampered.Nodes = append([]dubbingContextNode(nil), tree.Nodes...)
	tampered.Nodes[1].End--
	if err = tampered.validate(text); err == nil {
		t.Fatal("gap accepted")
	}
}

func TestContextTreeAdvanceRequiresOneDurableStep(t *testing.T) {
	text := "Bonjour à tous, ensuite continuons ensemble."
	initial, err := newDubbingContextTree("dub-"+strings.Repeat("f", 64), text, 0, 2000)
	if err != nil {
		t.Fatal(err)
	}
	split := initial
	split.Nodes = append([]dubbingContextNode(nil), initial.Nodes...)
	if err = split.split(text, "", "context_exhausted", strings.Repeat("f", 32)); err != nil {
		t.Fatal(err)
	}
	if err = validateContextAdvance(initial, split, text); err != nil {
		t.Fatal(err)
	}
	leaves, err := split.leaves(text)
	if err != nil {
		t.Fatal(err)
	}
	first := split
	first.Nodes = append([]dubbingContextNode(nil), split.Nodes...)
	if err = first.complete(text, leaves[0].Path, strings.Repeat("a", 32), strings.Repeat("b", 64), 700, 100, "eos"); err != nil {
		t.Fatal(err)
	}
	if err = validateContextAdvance(split, first, text); err != nil {
		t.Fatal(err)
	}
	acked := first
	acked.Nodes = append([]dubbingContextNode(nil), first.Nodes...)
	if err = acked.acknowledge(text, leaves[0].Path, strings.Repeat("a", 32)); err != nil {
		t.Fatal(err)
	}
	if err = validateContextAdvance(first, acked, text); err != nil {
		t.Fatal(err)
	}
	if err = validateContextAdvance(split, acked, text); err == nil {
		t.Fatal("combined commit and ACK accepted")
	}
	if err = validateContextAdvance(acked, split, text); err == nil {
		t.Fatal("rollback accepted")
	}
}

func TestContextParentKeyIgnoresRetries(t *testing.T) {
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Version: 1, Generation: 1, Voice: "4482", Quality: "low", Recipe: "recipe", Phase: "synthesize", Ordinal: 71}
	one, err := contextParentKey(w)
	if err != nil {
		t.Fatal(err)
	}
	w.RecoveryToken = strings.Repeat("a", 32)
	w.RecoveryOrdinal = 71
	w.RecoveryPhase = "synthesize"
	w.MemoryRetryTokens = map[recoveryUnit]string{{71, "synthesize"}: strings.Repeat("b", 32)}
	two, err := contextParentKey(w)
	if err != nil || one != two {
		t.Fatal("parent changed across retry", err)
	}
}

func TestContextTreeKeepsFailureReasonsDistinct(t *testing.T) {
	text := "un deux trois quatre"
	base, err := newDubbingContextTree("dub-"+strings.Repeat("a", 64), text, 0, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"unknown", "engine_failed", "memory_below_threshold", ""} {
		tree := base
		tree.Nodes = append([]dubbingContextNode(nil), base.Nodes...)
		if err = tree.split(text, "", reason, strings.Repeat("b", 32)); err == nil {
			t.Fatal("unverified failure triggered split", reason)
		}
	}
	for _, reason := range []string{"context_exhausted", "generation_limit"} {
		tree := base
		tree.Nodes = append([]dubbingContextNode(nil), base.Nodes...)
		if err = tree.split(text, "", reason, strings.Repeat("b", 32)); err != nil {
			t.Fatal(reason, err)
		}
		if tree.Nodes[0].FailureCategory != reason {
			t.Fatal("failure reason lost")
		}
		other := "generation_limit"
		if reason == other {
			other = "context_exhausted"
		}
		if err = tree.split(text, "", other, strings.Repeat("b", 32)); err == nil {
			t.Fatal("changed reason accepted")
		}
	}
}
