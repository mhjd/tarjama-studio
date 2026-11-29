package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type reviewChange struct {
	Version    int64  `json:"version"`
	Generation int64  `json:"generation"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Action     string `json:"action"`
	FirstID    string `json:"first_id,omitempty"`
	Start      *int64 `json:"start_ms,omitempty"`
	End        *int64 `json:"end_ms,omitempty"`
	Undo       string `json:"undo,omitempty"`
}

type reviewUndo struct {
	First         int       `json:"first"`
	Inserted      int       `json:"inserted"`
	Original      []Segment `json:"original"`
	ChangesArabic bool      `json:"changes_arabic,omitempty"`
}

const maxReviewUndo = 20

// Keep the head compatible with the single-operation receipts already stored.
type reviewUndoStack struct {
	reviewUndo
	Previous []reviewUndo `json:"previous,omitempty"`
}

func reviewChangeCurrent(p Project, b reviewChange) bool {
	return p.Version == b.Version && p.Generation == b.Generation &&
		(p.Stage == "review" || p.Stage == "ready") && p.TranslationSource > 0
}

func (a *API) changeReviewStructure(w http.ResponseWriter, r *http.Request) {
	var b reviewChange
	if err := decode(w, r, &b); err != nil {
		apiError(w, err)
		return
	}
	timing := b.Action == "timing" && b.Start != nil && b.End != nil
	simple := (b.Action == "merge" || b.Action == "delete") && b.Start == nil && b.End == nil
	undo := b.Action == "undo" && safeID.MatchString(b.Undo) && b.FirstID == "" && b.Start == nil && b.End == nil
	if !undo && (!(timing || simple) || !safeID.MatchString(b.FirstID) || b.Undo != "") {
		apiError(w, errors.New("Modification de sous-titre invalide"))
		return
	}

	ctx, owner, pid := r.Context(), who(r).User, r.PathValue("id")
	before, err := a.Store.Get(ctx, owner, pid)
	if err != nil {
		apiError(w, err)
		return
	}
	if !reviewChangeCurrent(before, b) || (!undo && (b.Width != before.Width || b.Height != before.Height)) {
		apiError(w, ErrConflict)
		return
	}
	var groups []reviewGroup
	if !undo {
		groups, err = a.reviewLayout(ctx, owner, before)
		if err != nil {
			apiError(w, err)
			return
		}
	}

	var token string
	var depth int
	p, err := a.Store.Mutate(ctx, owner, pid, func(p *Project, tx pgx.Tx) error {
		if !reviewChangeCurrent(*p, b) || p.Width != before.Width || p.Height != before.Height ||
			p.Duration != before.Duration || p.Stage != before.Stage {
			return ErrConflict
		}
		var stack reviewUndoStack
		var payload []byte
		var lastToken string
		err := tx.QueryRow(ctx, `SELECT token,delta FROM review_structure_undo
 WHERE project_id=$1 AND project_version=$2 AND generation=$3 AND expires_at>now()`,
			p.ID, p.Version, p.Generation).Scan(&lastToken, &payload)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if err := json.Unmarshal(payload, &stack); err != nil {
				return err
			}
		}

		changesArabic := b.Action == "delete" || b.Action == "merge"
		if undo {
			if b.Undo != lastToken {
				return ErrConflict
			}
			restoreReviewChange(p, stack.reviewUndo)
			changesArabic = stack.ChangesArabic
			if len(stack.Previous) == 0 {
				stack = reviewUndoStack{}
			} else {
				stack = reviewUndoStack{stack.Previous[0], stack.Previous[1:]}
			}
		} else {
			saved, err := applyReviewChange(p, groups, b)
			if err != nil || len(saved.Original) == 0 {
				return err
			}
			saved.ChangesArabic = changesArabic
			if lastToken != "" {
				stack.Previous = append([]reviewUndo{stack.reviewUndo}, stack.Previous...)
				if len(stack.Previous) >= maxReviewUndo {
					stack.Previous = stack.Previous[:maxReviewUndo-1]
				}
			}
			stack.reviewUndo = saved
		}

		if len(stack.Original) == 0 {
			_, err = tx.Exec(ctx, "DELETE FROM review_structure_undo WHERE project_id=$1", p.ID)
		} else {
			token = id()
			depth = 1 + len(stack.Previous)
			payload, err = json.Marshal(stack)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO review_structure_undo(project_id,token,project_version,generation,delta)
 VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(project_id) DO UPDATE SET token=EXCLUDED.token, project_version=EXCLUDED.project_version,
 generation=EXCLUDED.generation, delta=EXCLUDED.delta, expires_at=EXCLUDED.expires_at`,
				p.ID, token, p.Version+1, p.Generation, payload)
		}
		if err != nil {
			return err
		}
		// The ordinary version fences invalidate previous renders and stale
		// running jobs. Retiming never changes the source generation or audio.
		p.Version++
		p.ConfirmedReview = 0
		p.Stage = "review"
		if changesArabic {
			// Keep the existing French translation, as for direct Arabic edits.
			p.ArabicVersion++
			p.ConfirmedArabic = 0
		}
		return nil
	})
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, struct {
		Project   Project `json:"project"`
		Undo      string  `json:"undo,omitempty"`
		UndoDepth int     `json:"undo_depth,omitempty"`
	}{p, token, depth})
}

type reviewTiming struct {
	start, end             int64
	movePrevious, moveNext bool
}

func planReviewTiming(groups []reviewGroup, i int, start, end, duration int64) (reviewTiming, error) {
	plan := reviewTiming{start: start, end: end}
	if start < 0 {
		return plan, errors.New("Le début doit être à 00:00:00,000 ou après.")
	}
	if start >= end {
		return plan, errors.New("La fin doit être au moins 1 ms après le début.")
	}
	if duration > 0 && end > duration {
		return plan, fmt.Errorf("La fin doit être à %s ou avant, à la fin de la vidéo.", srtTime(duration))
	}
	if i > 0 && start < groups[i-1].End {
		previous := groups[i-1]
		if start <= previous.Start {
			return plan, fmt.Errorf("Le début doit être à %s ou après pour conserver le sous-titre précédent.", srtTime(previous.Start+1))
		}
		plan.movePrevious = true
	}
	if i+1 < len(groups) && end > groups[i+1].Start {
		next := groups[i+1]
		if end >= next.End {
			return plan, fmt.Errorf("La fin doit être à %s ou avant pour conserver le sous-titre suivant.", srtTime(next.End-1))
		}
		plan.moveNext = true
	}
	return plan, nil
}

func applyReviewChange(p *Project, groups []reviewGroup, b reviewChange) (reviewUndo, error) {
	var saved reviewUndo
	at := slices.IndexFunc(groups, func(g reviewGroup) bool { return g.IDs[0] == b.FirstID })
	if at < 0 {
		return saved, ErrConflict
	}
	first, last := at, at
	var plan reviewTiming
	switch b.Action {
	case "merge":
		if at+1 == len(groups) {
			return saved, errors.New("Il n’y a pas de sous-titre suivant.")
		}
		last++
	case "timing":
		var err error
		plan, err = planReviewTiming(groups, at, *b.Start, *b.End, p.Duration)
		if err != nil {
			return saved, err
		}
		if plan.start == groups[at].Start && plan.end == groups[at].End {
			return saved, nil
		}
		if plan.movePrevious {
			first--
		}
		if plan.moveNext {
			last++
		}
	}
	begin := slices.IndexFunc(p.Segments, func(s Segment) bool { return s.ID == groups[first].IDs[0] })
	if begin < 0 {
		return saved, ErrConflict
	}
	end := begin
	var replacement []Segment
	for i := first; i <= last; i++ {
		g := groups[i]
		for j, id := range g.IDs {
			if end+j >= len(p.Segments) || p.Segments[end+j].ID != id || p.Segments[end+j].Version != g.Versions[j] {
				return saved, ErrConflict
			}
		}
		if b.Action != "delete" {
			row := p.Segments[end]
			row.Start, row.End = g.Start, g.End
			// A single source row may carry intentional whitespace.
			if len(g.IDs) > 1 {
				row.Arabic, row.French = g.Arabic, g.French
			}
			row.ReviewBoundary = true
			row.Version++
			replacement = append(replacement, row)
		}
		end += len(g.IDs)
	}
	switch b.Action {
	case "timing":
		target := &replacement[at-first]
		target.Start, target.End = plan.start, plan.end
		if plan.movePrevious {
			replacement[0].End = plan.start
		}
		if plan.moveNext {
			replacement[len(replacement)-1].Start = plan.end
		}
	case "merge":
		left, right := replacement[0], replacement[1]
		left.End = right.End
		left.Arabic = strings.TrimSpace(left.Arabic) + " " + strings.TrimSpace(right.Arabic)
		left.French = strings.TrimSpace(left.French) + " " + strings.TrimSpace(right.French)
		replacement = []Segment{left}
	case "delete":
		// Keep both neighbours' timings and prevent either export grouper
		// from spanning the new blank, even when it is less than 500 ms.
		if begin > 0 && end < len(p.Segments) {
			next := p.Segments[end]
			next.ReviewBreakBefore = true
			next.Version++
			replacement = []Segment{next}
			end++
		}
	}
	if len(replacement) > 0 {
		if err := ValidateSegments(replacement); err != nil {
			return saved, errors.New("Ces sous-titres ne peuvent pas être réunis ou modifiés sans dépasser leurs limites de texte ou de minutage.")
		}
	}
	saved = reviewUndo{First: begin, Inserted: len(replacement), Original: slices.Clone(p.Segments[begin:end])}
	p.Segments = slices.Replace(p.Segments, begin, end, replacement...)
	return saved, nil
}

func restoreReviewChange(p *Project, saved reviewUndo) {
	for i := range saved.Original {
		row := &saved.Original[i]
		for _, current := range p.Segments[saved.First : saved.First+saved.Inserted] {
			if current.ID == row.ID {
				row.Version = max(row.Version, current.Version)
				break
			}
		}
		row.Version++
	}
	p.Segments = slices.Replace(p.Segments, saved.First, saved.First+saved.Inserted, saved.Original...)
}
