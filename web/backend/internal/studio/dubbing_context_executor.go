package studio

// Explicitly injected private candidate. Runtime configuration requires test
// mode and the qualified runner/count contract; public activation is refused.
import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type contextCountReceipt struct {
	RemoteID                                                  string
	WrappedTokens, PromptPositions, ContextTokens, FrameLimit int
}
type contextFragmentOutput struct {
	RemoteID, SHA256, FinishReason, RunnerSHA256 string
	Frames                                       int
	AudioMS                                      int64
}
type contextSubdivisionStop struct{ Category, RemoteID string }

func (e *contextSubdivisionStop) Error() string { return "Sous-partie vocale à subdiviser" }

type dubbingContextJournal interface {
	loadDubbingContextTree(context.Context, DubbingWork) (dubbingContextTree, int64, error)
	saveDubbingContextTree(context.Context, DubbingWork, int64, dubbingContextTree) (int64, error)
	HeartbeatDubbing(context.Context, DubbingWork) bool
}

// Implementations must verify authenticated receipts and durable audio bytes.
// No raw stderr or inferred duration may be used as a completion signal.
type dubbingContextServices interface {
	Count(context.Context, []byte) (contextCountReceipt, error)
	Synthesize(context.Context, DubbingWork, string, []byte) (contextFragmentOutput, error)
	Verify(context.Context, string, dubbingContextNode) error
	Acknowledge(context.Context, string) error
	Assemble(context.Context, DubbingWork, []dubbingContextNode) (PreparedDubbingUnit, error)
}

// Apply only the retry chain whose old key matches this pending leaf.
// A completed leaf uses its persisted artifact key, so siblings survive
// another memory stop without regenerating or changing path.
func contextFragmentKeyForWork(w DubbingWork, tree dubbingContextTree, text string, node dubbingContextNode) (string, error) {
	base, err := tree.fragmentKey(text, node.Path)
	if err != nil {
		return "", err
	}
	if node.State == "complete" {
		if node.ArtifactKey != "" {
			return node.ArtifactKey, nil
		}
		return base, nil
	}
	key := base
	for _, attempt := range w.MemoryRetryChains[recoveryUnit{w.Ordinal, w.Phase}] {
		if attempt.OldKey == key {
			if (!strings.HasPrefix(attempt.OldKey, "dub-") || !validSHA(strings.TrimPrefix(attempt.OldKey, "dub-"))) || !pinIDPattern.MatchString(attempt.Token) {
				return "", ErrConflict
			}
			// This persisted derivation domain is historical and opaque. Keep it
			// stable for work already admitted under earlier private trials.
			key = "dub-" + contextHash("tarjama-context-r6-retry-v1:"+key+":"+attempt.Token)
		}
	}
	return key, nil
}

type adaptiveDubbingExecutor struct {
	Journal  dubbingContextJournal
	Services dubbingContextServices
	// EOS safety is an explicit qualified contract parameter, never guessed.
	SafetyPositions int
}

func (e *adaptiveDubbingExecutor) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if e.Journal == nil || e.Services == nil || e.SafetyPositions <= 0 || w.Phase != "synthesize" || w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) {
		return nil, ErrConflict
	}
	p := w.Paragraphs[w.Ordinal]
	if err := validateDubbingSpeechParagraph(p); err != nil {
		return nil, err
	}
	text := p.Text
	tree, rev, err := e.Journal.loadDubbingContextTree(ctx, w)
	if errors.Is(err, pgx.ErrNoRows) {
		parent, x := contextParentKey(w)
		if x != nil {
			return nil, x
		}
		tree, err = newDubbingContextTree(parent, text, p.Start, p.End)
		if err != nil {
			return nil, err
		}
		rev, err = e.Journal.saveDubbingContextTree(ctx, w, 0, tree)
	}
	if err != nil {
		return nil, err
	}
	save := func(next dubbingContextTree) error {
		r, x := e.Journal.saveDubbingContextTree(ctx, w, rev, next)
		if x == nil {
			tree = next
			rev = r
		}
		return x
	}
	// At most 63 splits, 64 completions and 64 ACK commits; bound malformed
	// services and interrupted state replay without permitting an endless loop.
	for step := 0; step < 256; step++ {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !e.Journal.HeartbeatDubbing(ctx, w) {
			return nil, errDubbingLeaseLost
		}
		leaves, x := tree.leaves(text)
		if x != nil {
			return nil, x
		}
		if tree.ready(text) {
			for _, n := range leaves {
				key, x := contextFragmentKeyForWork(w, tree, text, n)
				if x != nil {
					return nil, x
				}
				if x = e.Services.Verify(ctx, key, n); x != nil {
					return nil, x
				}
			}
			var totalMS int64
			for _, n := range leaves {
				if n.AudioMS <= 0 || n.AudioMS > 60000 || totalMS > 60000-n.AudioMS {
					return nil, errors.New("Audio du paragraphe hors limite qualifiée")
				}
				totalMS += n.AudioMS
			}
			result, x := e.Services.Assemble(ctx, w, leaves)
			if x != nil {
				return nil, x
			}
			if result == nil || result.Checkpoint().TextChars != utf8.RuneCountInString(text) || result.Checkpoint().SourceMS != p.End-p.Start || (result.Checkpoint().AudioMS-totalMS > int64(len(leaves)) || totalMS-result.Checkpoint().AudioMS > int64(len(leaves))) || !validSHA(result.Checkpoint().ArtifactSHA256) {
				return nil, errors.New("Assemblage vocal incomplet")
			}
			if !e.Journal.HeartbeatDubbing(ctx, w) {
				return nil, errDubbingLeaseLost
			}
			return result, nil
		}
		var leaf dubbingContextNode
		found := false
		for _, n := range leaves {
			if n.State != "complete" || !n.Acknowledged {
				leaf = n
				found = true
				break
			}
		}
		if !found {
			return nil, ErrConflict
		}
		key, x := contextFragmentKeyForWork(w, tree, text, leaf)
		if x != nil {
			return nil, x
		}
		next := tree
		next.Nodes = append([]dubbingContextNode(nil), tree.Nodes...)
		if leaf.State == "complete" {
			if x = e.Services.Verify(ctx, key, leaf); x != nil {
				return nil, x
			}
			if x = e.Services.Acknowledge(ctx, leaf.RemoteID); x != nil {
				return nil, x
			}
			if x = next.acknowledge(text, leaf.Path, leaf.RemoteID); x != nil {
				return nil, x
			}
			if x = save(next); x != nil {
				return nil, x
			}
			continue
		}
		payload, x := contextRunnerPayload(text[leaf.Start:leaf.End])
		if x != nil {
			return nil, x
		}
		count, x := e.Services.Count(ctx, payload)
		if x != nil {
			return nil, x
		}
		if !safeID.MatchString(count.RemoteID) || count.WrappedTokens <= 0 || count.PromptPositions < count.WrappedTokens || count.ContextTokens != 1536 || count.FrameLimit != 768 {
			return nil, errors.New("Comptage vocal non qualifié")
		}
		// The count is a prefill fact, not a prediction of speech duration. Refuse
		// when no generation position remains; never invent a runtime failure.
		if e.SafetyPositions >= 768 {
			return nil, ErrConflict
		}
		if count.PromptPositions > count.ContextTokens-count.FrameLimit-e.SafetyPositions {
			if x = next.splitRecorded(text, leaf.Path, "counted_prompt_budget", count.RemoteID, count.PromptPositions, e.SafetyPositions); x != nil {
				return nil, x
			}
			if x = save(next); x != nil {
				return nil, x
			}
			continue
		}
		if !e.Journal.HeartbeatDubbing(ctx, w) {
			return nil, errDubbingLeaseLost
		}
		output, x := e.Services.Synthesize(ctx, w, key, payload)
		if x != nil {
			var stop *contextSubdivisionStop
			if !errors.As(x, &stop) || (stop.Category != "context_exhausted" && stop.Category != "generation_limit") || !safeID.MatchString(stop.RemoteID) {
				return nil, x
			}
			if x = next.split(text, leaf.Path, stop.Category, stop.RemoteID); x != nil {
				return nil, x
			}
			// Failed diagnostics stay unacknowledged. Persist before child creation.
			if x = save(next); x != nil {
				return nil, x
			}
			continue
		}
		if output.Frames > count.ContextTokens-count.PromptPositions-e.SafetyPositions {
			return nil, errors.New("Sortie vocale hors contexte attesté")
		}
		if output.FinishReason == "runner_guard_passed" {
			baseKey, keyErr := tree.fragmentKey(text, leaf.Path)
			if keyErr != nil {
				return nil, keyErr
			}
			artifactKey := ""
			if key != baseKey {
				artifactKey = key
			}
			x = next.completeGuarded(text, leaf.Path, output.RemoteID, output.SHA256, output.AudioMS, output.RunnerSHA256, artifactKey)
		} else {
			x = next.complete(text, leaf.Path, output.RemoteID, output.SHA256, output.AudioMS, output.Frames, output.FinishReason)
		}
		if x != nil {
			return nil, x
		}
		node := next.Nodes[0]
		for _, n := range next.Nodes {
			if n.Path == leaf.Path {
				node = n
				break
			}
		}
		if x = e.Services.Verify(ctx, key, node); x != nil {
			return nil, x
		}
		if x = save(next); x != nil {
			return nil, x
		}
	}
	return nil, errors.New("Limite de subdivision vocale atteinte")
}

// Keep exact payload semantics visible to test adapters and prohibit accidental
// trim/unescape transformations on the byte contract.
func contextTextFromPayload(payload []byte) (string, error) {
	if len(payload) == 0 || payload[len(payload)-1] != '\n' {
		return "", ErrConflict
	}
	text := string(payload[:len(payload)-1])
	if !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
		return "", ErrConflict
	}
	return text, nil
}

// The private harness injects this inside pinnedDubbingModels, preserving the
// existing source-pin fence around both synthesis and alignment.
type adaptiveDubbingModels struct{ Base, Adaptive DubbingUnitExecutor }

func (r adaptiveDubbingModels) Prepare(ctx context.Context, w DubbingWork) (PreparedDubbingUnit, error) {
	if w.Phase == "synthesize" && r.Adaptive != nil {
		return r.Adaptive.Prepare(ctx, w)
	}
	if r.Base == nil {
		return nil, ErrConflict
	}
	return r.Base.Prepare(ctx, w)
}
