package studio

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

type memoryContextJournal struct {
	tree              dubbingContextTree
	revision          int64
	alive             bool
	failAfterComplete bool
}

func cloneContext(t dubbingContextTree) dubbingContextTree {
	t.Nodes = append([]dubbingContextNode(nil), t.Nodes...)
	return t
}
func (j *memoryContextJournal) HeartbeatDubbing(context.Context, DubbingWork) bool { return j.alive }
func (j *memoryContextJournal) loadDubbingContextTree(context.Context, DubbingWork) (dubbingContextTree, int64, error) {
	if !j.alive {
		return dubbingContextTree{}, 0, errDubbingLeaseLost
	}
	if j.revision == 0 {
		return dubbingContextTree{}, 0, pgx.ErrNoRows
	}
	return cloneContext(j.tree), j.revision, nil
}
func (j *memoryContextJournal) saveDubbingContextTree(_ context.Context, w DubbingWork, rev int64, next dubbingContextTree) (int64, error) {
	if !j.alive {
		return 0, errDubbingLeaseLost
	}
	if j.revision == rev+1 && reflect.DeepEqual(j.tree, next) {
		return j.revision, nil
	}
	if rev != j.revision {
		return 0, ErrConflict
	}
	if j.revision > 0 {
		if err := validateContextAdvance(j.tree, next, w.Paragraphs[w.Ordinal].Text); err != nil {
			return 0, err
		}
	}
	j.tree = cloneContext(next)
	j.revision++
	if j.failAfterComplete {
		for _, n := range next.Nodes {
			if n.State == "complete" && !n.Acknowledged {
				j.failAfterComplete = false
				return 0, errors.New("lost save response")
			}
		}
	}
	return j.revision, nil
}

type contextTestResult struct{ cp DubbingCheckpoint }

func (u contextTestResult) Checkpoint() DubbingCheckpoint     { return u.cp }
func (u contextTestResult) Acknowledge(context.Context) error { return nil }

type contextTestServices struct {
	preflight      bool
	results        map[string]contextFragmentOutput
	synth          map[string]int
	ack            map[string]int
	failures       map[string]bool
	ackFail        bool
	cancelOnVerify *memoryContextJournal
	category       string
	truncated      bool
}

func (s *contextTestServices) Count(_ context.Context, p []byte) (contextCountReceipt, error) {
	if _, err := contextTextFromPayload(p); err != nil {
		return contextCountReceipt{}, err
	}
	if s.preflight {
		text, _ := contextTextFromPayload(p)
		if len(strings.Fields(text)) > 3 {
			return contextCountReceipt{RemoteID: "count-" + contextHash(text), WrappedTokens: 800, PromptPositions: 803, ContextTokens: 1536, FrameLimit: 768}, nil
		}
	}
	return contextCountReceipt{RemoteID: "counter", WrappedTokens: 10, PromptPositions: 13, ContextTokens: 1536, FrameLimit: 768}, nil
}
func (s *contextTestServices) Synthesize(_ context.Context, _ DubbingWork, key string, p []byte) (contextFragmentOutput, error) {
	s.synth[key]++
	text, err := contextTextFromPayload(p)
	if err != nil {
		return contextFragmentOutput{}, err
	}
	if len(strings.Fields(text)) > 3 {
		s.failures[key] = true
		category := s.category
		if category == "" {
			category = "context_exhausted"
		}
		return contextFragmentOutput{}, &contextSubdivisionStop{Category: category, RemoteID: key}
	}
	out := contextFragmentOutput{RemoteID: key, SHA256: contextHash(text), Frames: 20, FinishReason: "eos", AudioMS: 500}
	if s.truncated {
		out.Frames = 768
		out.FinishReason = "limit"
	}
	s.results[key] = out
	return out, nil
}
func (s *contextTestServices) Verify(_ context.Context, key string, n dubbingContextNode) error {
	if s.cancelOnVerify != nil {
		s.cancelOnVerify.alive = false
	}
	out, ok := s.results[key]
	if !ok || out.SHA256 != n.ArtifactSHA256 || out.RemoteID != n.RemoteID {
		return errors.New("artifact changed")
	}
	return nil
}
func (s *contextTestServices) Acknowledge(_ context.Context, id string) error {
	if s.failures[id] {
		return errors.New("failed diagnostic ACK forbidden")
	}
	s.ack[id]++
	if s.ackFail {
		s.ackFail = false
		return errors.New("lost ACK")
	}
	return nil
}
func (s *contextTestServices) Assemble(_ context.Context, w DubbingWork, nodes []dubbingContextNode) (PreparedDubbingUnit, error) {
	var duration int64
	for _, n := range nodes {
		duration += n.AudioMS
	}
	p := w.Paragraphs[w.Ordinal]
	return contextTestResult{DubbingCheckpoint{ArtifactSHA256: contextHash(p.Text), AudioMS: duration, SourceMS: p.End - p.Start, TextChars: utf8.RuneCountInString(p.Text)}}, nil
}
func contextExecutionFixture() (DubbingWork, *memoryContextJournal, *contextTestServices) {
	w := DubbingWork{ID: "job", Owner: "owner", ProjectID: "project", Version: 1, Generation: 1, Voice: "4482", Quality: "low", Recipe: directDubbingRecipe, Ordinal: 0, Phase: "synthesize", Paragraphs: []DubbingParagraph{{Text: "Un jour, le père revint enfin.", Start: 1200, End: 6000}}}
	return w, &memoryContextJournal{alive: true}, &contextTestServices{results: map[string]contextFragmentOutput{}, synth: map[string]int{}, ack: map[string]int{}, failures: map[string]bool{}}
}
func TestAdaptiveContextExecutorResumeAndDiagnostics(t *testing.T) {
	for _, mode := range []string{"save_lost", "ack_lost", "normal"} {
		t.Run(mode, func(t *testing.T) {
			w, j, s := contextExecutionFixture()
			j.failAfterComplete = mode == "save_lost"
			s.ackFail = mode == "ack_lost"
			e := adaptiveDubbingExecutor{Journal: j, Services: s, SafetyPositions: 1}
			result, err := e.Prepare(context.Background(), w)
			if mode != "normal" {
				if err == nil {
					t.Fatal("lost response hidden")
				}
				result, err = e.Prepare(context.Background(), w)
			}
			if err != nil || result == nil || !j.tree.ready(w.Paragraphs[0].Text) {
				t.Fatal("resume", err)
			}
			for key, n := range s.synth {
				if n != 1 {
					t.Fatal("recalculated", key, n)
				}
			}
			for key := range s.failures {
				if s.ack[key] != 0 {
					t.Fatal("diagnostic acknowledged")
				}
			}
		})
	}
}
func TestAdaptiveContextExecutorCancellationAndTruncation(t *testing.T) {
	for _, mode := range []string{"cancel", "truncated", "memory"} {
		t.Run(mode, func(t *testing.T) {
			w, j, s := contextExecutionFixture()
			if mode == "cancel" {
				s.cancelOnVerify = j
			}
			if mode == "truncated" {
				s.truncated = true
			}
			if mode == "memory" {
				s.category = "memory_below_threshold"
			}
			e := adaptiveDubbingExecutor{Journal: j, Services: s, SafetyPositions: 1}
			if result, err := e.Prepare(context.Background(), w); err == nil || result != nil {
				t.Fatal("unsafe result published")
			}
			for _, n := range s.ack {
				if n != 0 {
					t.Fatal("ACK after refusal")
				}
			}
		})
	}
}

func TestAdaptiveContextPreflightSplitsBeforeSynthesis(t *testing.T) {
	w, j, s := contextExecutionFixture()
	s.preflight = true
	e := adaptiveDubbingExecutor{Journal: j, Services: s, SafetyPositions: 32}
	if _, err := e.Prepare(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	if len(s.failures) != 0 || j.tree.Nodes[0].FailureCategory != "counted_prompt_budget" || j.tree.Nodes[0].BudgetPromptPositions != 803 {
		t.Fatal("preflight misclassified")
	}
	root, _ := contextParentKey(w)
	initial, _ := newDubbingContextTree(root, w.Paragraphs[0].Text, w.Paragraphs[0].Start, w.Paragraphs[0].End)
	rootFragment, _ := initial.fragmentKey(w.Paragraphs[0].Text, "")
	if s.synth[rootFragment] != 0 {
		t.Fatal("synthesis occurred before admission")
	}
}

type twiceMemoryContextServices struct {
	*contextTestServices
	remaining int
}

func (s *twiceMemoryContextServices) Synthesize(_ context.Context, _ DubbingWork, key string, payload []byte) (contextFragmentOutput, error) {
	s.synth[key]++
	text, err := contextTextFromPayload(payload)
	if err != nil {
		return contextFragmentOutput{}, err
	}
	if s.remaining > 0 {
		s.remaining--
		return contextFragmentOutput{}, &dubbingMemoryStop{key: key, remote: strings.Repeat(string(rune('a'+s.remaining)), 32), reason: "memory_below_threshold"}
	}
	out := contextFragmentOutput{RemoteID: strings.Repeat("c", 32), SHA256: contextHash(text), FinishReason: "runner_guard_passed", RunnerSHA256: qualifiedContextRunnerSHA, AudioMS: 500}
	s.results[key] = out
	return out, nil
}

func TestAdaptiveContextTwoMemoryStopsThenCrashBeforeACK(t *testing.T) {
	w, j, base := contextExecutionFixture()
	w.Paragraphs[0].Text = "Bonjour."
	s := &twiceMemoryContextServices{contextTestServices: base, remaining: 2}
	e := adaptiveDubbingExecutor{Journal: j, Services: s, SafetyPositions: 1}
	chain := make([]recoveryAttempt, 0, 2)
	keys := make([]string, 0, 3)
	for attempt := 0; attempt < 2; attempt++ {
		w.MemoryRetryChains = map[recoveryUnit][]recoveryAttempt{{0, "synthesize"}: append([]recoveryAttempt(nil), chain...)}
		_, err := e.Prepare(context.Background(), w)
		var stop *dubbingMemoryStop
		if !errors.As(err, &stop) {
			t.Fatal("memory stop", attempt, err)
		}
		keys = append(keys, stop.key)
		chain = append(chain, recoveryAttempt{OldKey: stop.key, Token: strings.Repeat(string(rune('1'+attempt)), 32)})
	}
	w.MemoryRetryChains = map[recoveryUnit][]recoveryAttempt{{0, "synthesize"}: chain}
	leaf := j.tree.Nodes[0]
	key, err := contextFragmentKeyForWork(w, j.tree, w.Paragraphs[0].Text, leaf)
	if err != nil || key == keys[0] || key == keys[1] {
		t.Fatal("retry chain", key, err)
	}
	keys = append(keys, key)
	j.failAfterComplete = true
	if _, err = e.Prepare(context.Background(), w); err == nil {
		t.Fatal("lost save response not simulated")
	}
	if j.tree.Nodes[0].State != "complete" || j.tree.Nodes[0].Acknowledged || j.tree.Nodes[0].ArtifactKey != key {
		t.Fatal("durable output before ACK lost")
	}
	result, err := e.Prepare(context.Background(), w)
	if err != nil || result == nil || !j.tree.ready(w.Paragraphs[0].Text) {
		t.Fatal("automatic recovery", err)
	}
	if base.ack[strings.Repeat("c", 32)] != 1 {
		t.Fatal("ACK not replayed")
	}
	for _, key := range keys {
		if base.synth[key] != 1 {
			t.Fatal("duplicate synthesis", key, base.synth[key])
		}
	}
}
