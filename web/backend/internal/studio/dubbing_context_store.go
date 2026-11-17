package studio

// The private adaptive worker uses this store. Its fence and CAS preserve
// original paragraph/checkpoint identities across split recovery.
import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/jackc/pgx/v5"
)

func validateContextAdvance(previous, next dubbingContextTree, text string) error {
	if err := previous.validate(text); err != nil {
		return err
	}
	if err := next.validate(text); err != nil {
		return err
	}
	if previous.Version != next.Version || previous.ParentKey != next.ParentKey || previous.TextSHA256 != next.TextSHA256 || previous.SourceStartMS != next.SourceStartMS || previous.SourceEndMS != next.SourceEndMS {
		return errors.New("context identity changed")
	}
	if reflect.DeepEqual(previous, next) {
		return nil
	}
	// Permit exactly one operation: split a pending leaf, commit one complete
	// output, or record one ACK. Reconstruct it using the same validators.
	for _, n := range previous.Nodes {
		candidate := previous
		candidate.Nodes = append([]dubbingContextNode(nil), previous.Nodes...)
		if n.State == "pending" {
			for _, wanted := range next.Nodes {
				if wanted.Path == n.Path && wanted.State == "split" {
					if candidate.splitRecorded(text, n.Path, wanted.FailureCategory, wanted.FailureRemoteID, wanted.BudgetPromptPositions, wanted.BudgetSafetyPositions) == nil && reflect.DeepEqual(candidate, next) {
						return nil
					}
				}
			}
			for _, wanted := range next.Nodes {
				if wanted.Path == n.Path && wanted.State == "complete" {
					if wanted.FinishReason == "runner_guard_passed" && candidate.completeGuarded(text, n.Path, wanted.RemoteID, wanted.ArtifactSHA256, wanted.AudioMS, wanted.RunnerSHA256, wanted.ArtifactKey) == nil && reflect.DeepEqual(candidate, next) {
						return nil
					}
					if candidate.complete(text, n.Path, wanted.RemoteID, wanted.ArtifactSHA256, wanted.AudioMS, wanted.Frames, wanted.FinishReason) == nil && reflect.DeepEqual(candidate, next) {
						return nil
					}
				}
			}
		}
		if n.State == "complete" && !n.Acknowledged {
			if candidate.acknowledge(text, n.Path, n.RemoteID) == nil && reflect.DeepEqual(candidate, next) {
				return nil
			}
		}
	}
	return errors.New("invalid context transition")
}

// contextParentKey is stable across broker retry tokens for the same parent.
func contextParentKey(w DubbingWork) (string, error) {
	w.RecoveryToken = ""
	w.MemoryRetryTokens = nil
	return dubbingOperationKey(w)
}

// saveDubbingContextTree persists one candidate transition under the current
// job lease and project generation. The caller authenticates the qualified
// runner's completion/context signal before invoking it. No text is stored here.
func (s *Store) saveDubbingContextTree(ctx context.Context, w DubbingWork, expected int64, next dubbingContextTree) (int64, error) {
	if s == nil || s.DB == nil || w.Phase != "synthesize" || w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) || expected < 0 {
		return 0, ErrConflict
	}
	parent, err := contextParentKey(w)
	if err != nil || parent != next.ParentKey {
		return 0, ErrConflict
	}
	p := w.Paragraphs[w.Ordinal]
	if next.SourceStartMS != p.Start || next.SourceEndMS != p.End {
		return 0, ErrConflict
	}
	if err = next.validate(p.Text); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return 0, err
	}
	var revision int64
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	err = func() error {
		var valid bool
		var input []byte
		err := tx.QueryRow(ctx, `SELECT d.state='running' AND d.lease=$2 AND d.lease_until>now() AND d.source_version=$3 AND d.generation=$4 AND d.owner_id=$5 AND d.project_id=$6 AND (p.document->>'version')::bigint=$3 AND (p.document->>'generation')::bigint=$4 AND d.recipe=$7, d.input FROM dubbing_jobs d JOIN projects p ON p.id=d.project_id AND p.owner_id=d.owner_id WHERE d.id=$1 FOR UPDATE OF d,p`, w.ID, w.Lease, w.Version, w.Generation, w.Owner, w.ProjectID, w.Recipe).Scan(&valid, &input)
		if err != nil || !valid {
			return ErrConflict
		}
		var snapshot struct {
			Paragraphs []DubbingParagraph `json:"paragraphs"`
		}
		if json.Unmarshal(input, &snapshot) != nil || w.Ordinal >= len(snapshot.Paragraphs) || !reflect.DeepEqual(snapshot.Paragraphs[w.Ordinal], p) {
			return ErrConflict
		}
		phases, e := dubbingPhases(w.Recipe)
		if e != nil {
			return ErrConflict
		}
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM dubbing_units WHERE job_id=$1)=$3 AND NOT EXISTS(SELECT 1 FROM dubbing_units WHERE job_id=$1 AND ordinal=$2 AND phase='synthesize')`, w.ID, w.Ordinal, w.Ordinal*len(phases)).Scan(&valid); err != nil || !valid {
			return ErrConflict
		}
		var currentRaw []byte
		var currentRev int64
		var key string
		e = tx.QueryRow(ctx, `SELECT revision,parent_key,tree FROM dubbing_context_trees WHERE job_id=$1 AND ordinal=$2 FOR UPDATE`, w.ID, w.Ordinal).Scan(&currentRev, &key, &currentRaw)
		if errors.Is(e, pgx.ErrNoRows) {
			if expected != 0 || len(next.Nodes) != 1 || next.Nodes[0].State != "pending" {
				return ErrConflict
			}
			_, e = tx.Exec(ctx, `INSERT INTO dubbing_context_trees(job_id,ordinal,source_version,generation,parent_key,revision,tree) VALUES($1,$2,$3,$4,$5,1,$6)`, w.ID, w.Ordinal, w.Version, w.Generation, parent, raw)
			revision = 1
			return e
		}
		if e != nil {
			return e
		}
		if key != parent {
			return ErrConflict
		}
		var previous dubbingContextTree
		if json.Unmarshal(currentRaw, &previous) != nil {
			return ErrConflict
		}
		if currentRev == expected+1 && reflect.DeepEqual(previous, next) {
			revision = currentRev
			return nil
		}
		if currentRev != expected {
			return ErrConflict
		}
		if err := validateContextAdvance(previous, next, p.Text); err != nil {
			return err
		}
		if reflect.DeepEqual(previous, next) {
			revision = currentRev
			return nil
		}
		tag, e := tx.Exec(ctx, `UPDATE dubbing_context_trees SET revision=revision+1,tree=$4,updated_at=now() WHERE job_id=$1 AND ordinal=$2 AND revision=$3`, w.ID, w.Ordinal, expected, raw)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return ErrConflict
		}
		revision = currentRev + 1
		return nil
	}()
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return revision, err
}

// loadDubbingContextTree returns only a tree for the currently leased job and
// matching source generation. A missing tree is an ordinary first attempt.
func (s *Store) loadDubbingContextTree(ctx context.Context, w DubbingWork) (dubbingContextTree, int64, error) {
	var tree dubbingContextTree
	if s == nil || s.DB == nil || w.Phase != "synthesize" || w.Ordinal < 0 || w.Ordinal >= len(w.Paragraphs) {
		return tree, 0, ErrConflict
	}
	parent, err := contextParentKey(w)
	if err != nil {
		return tree, 0, err
	}
	var raw []byte
	var revision int64
	var valid bool
	err = s.DB.QueryRow(ctx, `SELECT t.tree,t.revision,d.state='running' AND d.lease=$3 AND d.lease_until>now() AND d.source_version=$4 AND d.generation=$5 AND p.owner_id=$6 AND (p.document->>'version')::bigint=$4 AND (p.document->>'generation')::bigint=$5 AND t.source_version=$4 AND t.generation=$5 AND t.parent_key=$7 AND NOT EXISTS(SELECT 1 FROM dubbing_units u WHERE u.job_id=d.id AND u.ordinal=$2 AND u.phase='synthesize') FROM dubbing_context_trees t JOIN dubbing_jobs d ON d.id=t.job_id JOIN projects p ON p.id=d.project_id WHERE t.job_id=$1 AND t.ordinal=$2`, w.ID, w.Ordinal, w.Lease, w.Version, w.Generation, w.Owner, parent).Scan(&raw, &revision, &valid)
	if err != nil {
		return tree, 0, err
	}
	if !valid || json.Unmarshal(raw, &tree) != nil || tree.ParentKey != parent || tree.SourceStartMS != w.Paragraphs[w.Ordinal].Start || tree.SourceEndMS != w.Paragraphs[w.Ordinal].End {
		return dubbingContextTree{}, 0, ErrConflict
	}
	if err = tree.validate(w.Paragraphs[w.Ordinal].Text); err != nil {
		return dubbingContextTree{}, 0, err
	}
	return tree, revision, nil
}
