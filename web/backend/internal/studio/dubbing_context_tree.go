package studio

// Inactive model of a resumable paragraph split. Persist and fence this state
// before connecting it to a worker or to a broker's completion signal.
import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type dubbingContextTree struct {
	Version       int                  `json:"version"`
	ParentKey     string               `json:"parent_key"`
	TextSHA256    string               `json:"text_sha256"`
	SourceStartMS int64                `json:"source_start_ms"`
	SourceEndMS   int64                `json:"source_end_ms"`
	Nodes         []dubbingContextNode `json:"nodes"`
}
type dubbingContextNode struct {
	Path                  string `json:"path"`
	Start                 int    `json:"start_byte"`
	End                   int    `json:"end_byte"`
	State                 string `json:"state"`
	FailureCategory       string `json:"failure_category,omitempty"`
	FailureRemoteID       string `json:"failure_remote_id,omitempty"`
	BudgetPromptPositions int    `json:"budget_prompt_positions,omitempty"`
	BudgetSafetyPositions int    `json:"budget_safety_positions,omitempty"`
	ArtifactSHA256        string `json:"artifact_sha256,omitempty"`
	ArtifactKey           string `json:"artifact_key,omitempty"`
	RemoteID              string `json:"remote_id,omitempty"`
	AudioMS               int64  `json:"audio_ms,omitempty"`
	Frames                int    `json:"frames,omitempty"`
	FinishReason          string `json:"finish_reason,omitempty"`
	RunnerSHA256          string `json:"runner_sha256,omitempty"`
	Acknowledged          bool   `json:"acknowledged,omitempty"`
}

func contextHash(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}
func newDubbingContextTree(parentKey, text string, start, end int64) (dubbingContextTree, error) {
	if (!strings.HasPrefix(parentKey, "dub-") || !validSHA(strings.TrimPrefix(parentKey, "dub-"))) || !utf8.ValidString(text) || strings.TrimSpace(text) == "" || len(text) > 16000 || start < 0 || end <= start {
		return dubbingContextTree{}, errors.New("invalid context tree")
	}
	return dubbingContextTree{Version: 1, ParentKey: parentKey, TextSHA256: contextHash(text), SourceStartMS: start, SourceEndMS: end, Nodes: []dubbingContextNode{{Path: "", Start: 0, End: len(text), State: "pending"}}}, nil
}
func (t dubbingContextTree) validate(text string) error {
	if t.Version != 1 || (!strings.HasPrefix(t.ParentKey, "dub-") || !validSHA(strings.TrimPrefix(t.ParentKey, "dub-"))) || !utf8.ValidString(text) || t.TextSHA256 != contextHash(text) || t.SourceStartMS < 0 || t.SourceEndMS <= t.SourceStartMS || len(text) > 16000 || len(t.Nodes) < 1 || len(t.Nodes) > 127 {
		return errors.New("invalid context tree identity")
	}
	nodes := make(map[string]dubbingContextNode, len(t.Nodes))
	remotes := make(map[string]bool)
	for _, n := range t.Nodes {
		if len(n.Path) > 6 || strings.Trim(n.Path, "01") != "" || n.Start < 0 || n.End <= n.Start || n.End > len(text) || !utf8.ValidString(text[n.Start:n.End]) || strings.TrimSpace(text[n.Start:n.End]) == "" {
			return errors.New("invalid context node")
		}
		if _, ok := nodes[n.Path]; ok {
			return errors.New("duplicate context node")
		}
		nodes[n.Path] = n
		switch n.State {
		case "pending", "split":
			if n.ArtifactSHA256 != "" || n.ArtifactKey != "" || n.RemoteID != "" || n.AudioMS != 0 || n.Frames != 0 || n.FinishReason != "" || n.RunnerSHA256 != "" || n.Acknowledged {
				return errors.New("uncommitted context artifact")
			}
			if n.State == "pending" && (n.FailureCategory != "" || n.FailureRemoteID != "" || n.BudgetPromptPositions != 0 || n.BudgetSafetyPositions != 0) {
				return errors.New("unconfirmed context failure")
			}
			if n.State == "split" && (!validContextSplitReason(n.FailureCategory, n.BudgetPromptPositions, n.BudgetSafetyPositions) || !safeID.MatchString(n.FailureRemoteID)) {
				return errors.New("invalid context failure")
			}
			if n.State == "split" && n.FailureCategory != "counted_prompt_budget" {
				if remotes[n.FailureRemoteID] {
					return errors.New("duplicate context remote")
				}
				remotes[n.FailureRemoteID] = true
			}
		case "complete":
			if n.FailureCategory != "" || n.FailureRemoteID != "" || n.BudgetPromptPositions != 0 || n.BudgetSafetyPositions != 0 {
				return errors.New("unexpected context failure")
			}
			if !validSHA(n.ArtifactSHA256) || (n.ArtifactKey != "" && (!strings.HasPrefix(n.ArtifactKey, "dub-") || !validSHA(strings.TrimPrefix(n.ArtifactKey, "dub-")))) || !safeID.MatchString(n.RemoteID) || n.AudioMS <= 0 || !validContextCompletion(n.Frames, n.FinishReason, n.RunnerSHA256) {
				return errors.New("invalid context artifact")
			}
			if remotes[n.RemoteID] {
				return errors.New("duplicate context remote")
			}
			remotes[n.RemoteID] = true
		default:
			return errors.New("invalid context state")
		}
	}
	root, ok := nodes[""]
	if !ok || root.Start != 0 || root.End != len(text) {
		return errors.New("context root differs")
	}
	for path, n := range nodes {
		if path != "" {
			p, ok := nodes[path[:len(path)-1]]
			if !ok || p.State != "split" {
				return errors.New("orphan context node")
			}
		}
		a, aok := nodes[path+"0"]
		b, bok := nodes[path+"1"]
		if n.State == "split" {
			if len(path) >= 6 || !aok || !bok || a.Start != n.Start || a.End != b.Start || b.End != n.End {
				return errors.New("context split differs")
			}
			// Never create a split inside a word; every byte stays in exactly one node.
			if a.End <= 0 || a.End >= len(text) {
				return errors.New("context split is not a word boundary")
			}
			last, _ := utf8.DecodeLastRuneInString(text[:a.End])
			if !unicode.IsSpace(last) {
				return errors.New("context split is not a word boundary")
			}
		} else if aok || bok {
			return errors.New("leaf has children")
		}
	}
	return nil
}
func validContextSplitReason(category string, prompt, safety int) bool {
	if category == "counted_prompt_budget" {
		return prompt > 0 && prompt <= 1<<20 && safety > 0 && safety < 768 && prompt > 1536-768-safety
	}
	return (category == "context_exhausted" || category == "generation_limit") && prompt == 0 && safety == 0
}
func (t *dubbingContextTree) split(text, path, category, failureRemote string) error {
	return t.splitRecorded(text, path, category, failureRemote, 0, 0)
}
func (t *dubbingContextTree) splitRecorded(text, path, category, failureRemote string, prompt, safety int) error {
	if !validContextSplitReason(category, prompt, safety) || !safeID.MatchString(failureRemote) {
		return errors.New("unconfirmed context failure")
	}
	if err := t.validate(text); err != nil {
		return err
	}
	for i, n := range t.Nodes {
		if n.Path != path {
			continue
		}
		if n.State != "pending" && n.State != "split" {
			return errors.New("context leaf not pending")
		}
		pieces, err := bisectDubbingContext(text[n.Start:n.End], t.SourceStartMS, t.SourceEndMS, len(path))
		if err != nil {
			return err
		}
		if n.State == "split" {
			if n.FailureCategory != category || n.FailureRemoteID != failureRemote || n.BudgetPromptPositions != prompt || n.BudgetSafetyPositions != safety {
				return errors.New("context failure conflict")
			}
			for _, child := range t.Nodes {
				if child.Path == path+"0" && child.End == n.Start+pieces[0].EndByte {
					return nil
				}
			}
			return errors.New("context split conflict")
		}
		next := append([]dubbingContextNode(nil), t.Nodes...)
		next[i].State = "split"
		next[i].FailureCategory = category
		next[i].FailureRemoteID = failureRemote
		next[i].BudgetPromptPositions = prompt
		next[i].BudgetSafetyPositions = safety
		next = append(next, dubbingContextNode{Path: path + "0", Start: n.Start + pieces[0].StartByte, End: n.Start + pieces[0].EndByte, State: "pending"}, dubbingContextNode{Path: path + "1", Start: n.Start + pieces[1].StartByte, End: n.Start + pieces[1].EndByte, State: "pending"})
		candidate := *t
		candidate.Nodes = next
		if err = candidate.validate(text); err != nil {
			return err
		}
		*t = candidate
		return nil
	}
	return errors.New("context leaf missing")
}
func (t dubbingContextTree) fragmentKey(text, path string) (string, error) {
	if err := t.validate(text); err != nil {
		return "", err
	}
	for _, n := range t.Nodes {
		if n.Path == path && n.State != "split" {
			return "dub-" + contextHash(fmt.Sprintf("tarjama-context-v1:%s:%s:%s", t.ParentKey, path, contextHash(text[n.Start:n.End]))), nil
		}
	}
	return "", errors.New("context leaf missing")
}

// frames and finishReason must come from the future authenticated runner
// receipt, never duration heuristics. Record and ACK remain separate.
func (t *dubbingContextTree) complete(text, path, remote, artifact string, audioMS int64, frames int, finishReason string) error {
	if err := t.validate(text); err != nil {
		return err
	}
	if finishReason != "eos" || frames <= 0 || frames >= 768 || !safeID.MatchString(remote) || !validSHA(artifact) || audioMS <= 0 {
		return errors.New("incomplete context output")
	}
	for _, n := range t.Nodes {
		if n.Path != path && ((n.State == "complete" && n.RemoteID == remote) || (n.State == "split" && n.FailureCategory != "counted_prompt_budget" && n.FailureRemoteID == remote)) {
			return errors.New("duplicate context remote")
		}
	}
	for i, n := range t.Nodes {
		if n.Path == path {
			if n.State == "complete" {
				if n.RemoteID == remote && n.ArtifactSHA256 == artifact && n.AudioMS == audioMS && n.Frames == frames && n.FinishReason == finishReason {
					return nil
				}
				return errors.New("context artifact conflict")
			}
			if n.State != "pending" {
				return errors.New("context leaf not pending")
			}
			t.Nodes[i].State = "complete"
			t.Nodes[i].RemoteID = remote
			t.Nodes[i].ArtifactSHA256 = artifact
			t.Nodes[i].AudioMS = audioMS
			t.Nodes[i].Frames = frames
			t.Nodes[i].FinishReason = finishReason
			return nil
		}
	}
	return errors.New("context leaf missing")
}
func (t *dubbingContextTree) acknowledge(text, path, remote string) error {
	if err := t.validate(text); err != nil {
		return err
	}
	for i, n := range t.Nodes {
		if n.Path == path {
			if n.State != "complete" || n.RemoteID != remote {
				return errors.New("context ACK mismatch")
			}
			t.Nodes[i].Acknowledged = true
			return nil
		}
	}
	return errors.New("context leaf missing")
}
func (t dubbingContextTree) ready(text string) bool {
	if t.validate(text) != nil {
		return false
	}
	for _, n := range t.Nodes {
		if n.State != "split" && (n.State != "complete" || !n.Acknowledged) {
			return false
		}
	}
	return true
}

// leaves returns the original text order, independently of the order in which
// recursive splits were persisted or individual results completed.
func (t dubbingContextTree) leaves(text string) ([]dubbingContextNode, error) {
	if err := t.validate(text); err != nil {
		return nil, err
	}
	var out []dubbingContextNode
	for _, n := range t.Nodes {
		if n.State != "split" {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out, nil
}

const qualifiedContextRunnerSHA = "5cb8ecab6cea1e3c849868de4108629739da81693721a0d4d322d8f93c3ffea5"

func validContextCompletion(frames int, reason, runner string) bool {
	if reason == "runner_guard_passed" {
		return frames == 0 && runner == qualifiedContextRunnerSHA
	}
	return reason == "eos" && frames > 0 && frames < 768 && runner == ""
}

// This records the configured qualified profile guarantee, not an EOS or a
// frame counter observed in manifest.json. The broker/profile binding is
// provisioned and reviewed separately by the administrator.
func (t *dubbingContextTree) completeGuarded(text, path, remote, artifact string, audioMS int64, runnerSHA string, artifactKey ...string) error {
	key := ""
	if len(artifactKey) > 1 {
		return ErrConflict
	}
	if len(artifactKey) == 1 {
		key = artifactKey[0]
	}
	if key != "" && (!strings.HasPrefix(key, "dub-") || !validSHA(strings.TrimPrefix(key, "dub-"))) {
		return ErrConflict
	}
	if err := t.validate(text); err != nil {
		return err
	}
	if runnerSHA != qualifiedContextRunnerSHA || !safeID.MatchString(remote) || !validSHA(artifact) || audioMS <= 0 {
		return errors.New("unqualified runner completion")
	}
	for _, n := range t.Nodes {
		if n.Path != path && ((n.State == "complete" && n.RemoteID == remote) || (n.State == "split" && n.FailureCategory != "counted_prompt_budget" && n.FailureRemoteID == remote)) {
			return errors.New("duplicate context remote")
		}
	}
	for i, n := range t.Nodes {
		if n.Path == path {
			if n.State == "complete" {
				if n.RemoteID == remote && n.ArtifactSHA256 == artifact && n.AudioMS == audioMS && n.RunnerSHA256 == runnerSHA && n.FinishReason == "runner_guard_passed" && n.ArtifactKey == key {
					return nil
				}
				return errors.New("context artifact conflict")
			}
			if n.State != "pending" {
				return errors.New("context leaf not pending")
			}
			t.Nodes[i].State = "complete"
			t.Nodes[i].RemoteID = remote
			t.Nodes[i].ArtifactSHA256 = artifact
			t.Nodes[i].ArtifactKey = key
			t.Nodes[i].AudioMS = audioMS
			t.Nodes[i].FinishReason = "runner_guard_passed"
			t.Nodes[i].RunnerSHA256 = runnerSHA
			return nil
		}
	}
	return errors.New("context leaf missing")
}
