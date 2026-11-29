package studio

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

type reviewGroup struct {
	IDs      []string `json:"ids"`
	Versions []int64  `json:"versions"`
	Start    int64    `json:"start_ms"`
	End      int64    `json:"end_ms"`
	Arabic   string   `json:"arabic"`
	French   string   `json:"french"`
}

// The bilingual review uses the complete subtitles prepared for French export.
// The source segments remain available for alignment and ongoing jobs.
func (a *API) reviewGroups(w http.ResponseWriter, r *http.Request) {
	p, err := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	groups, err := a.reviewLayout(r.Context(), who(r).User, p)
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, map[string]any{"version": p.Version, "generation": p.Generation, "width": p.Width, "height": p.Height, "groups": groups})
}

func makeReviewGroups(ctx context.Context, p Project) ([]reviewGroup, error) {
	if p.Stage == "cleaning" || p.Stage == "transcribing" {
		return nil, ErrConflict
	}
	groups := []reviewGroup{}
	complete := len(p.Segments) > 0 && p.TranslationSource > 0 && p.Stage != "translating"
	for _, s := range p.Segments {
		if strings.TrimSpace(s.French) == "" {
			complete = false
		}
	}
	if complete {
		width, height := p.Width, p.Height
		if width < 2 || height < 2 {
			width, height = 1920, 1080
		}
		cues, err := sentenceExportCues(ctx, p.Segments, width, height)
		if err != nil {
			return nil, err
		}
		for _, cue := range cues {
			segments := p.Segments[cue.First : cue.Last+1]
			ids := make([]string, 0, len(segments))
			versions := make([]int64, 0, len(segments))
			arabic := make([]string, 0, len(segments))
			for _, s := range segments {
				ids = append(ids, s.ID)
				versions = append(versions, s.Version)
				arabic = append(arabic, strings.TrimSpace(s.Arabic))
			}
			groups = append(groups, reviewGroup{
				IDs: ids, Versions: versions, Start: cue.Start, End: cue.End,
				Arabic: strings.Join(arabic, " "), French: cue.Text,
			})
		}
	} else {
		for _, s := range p.Segments {
			groups = append(groups, reviewGroup{
				IDs: []string{s.ID}, Versions: []int64{s.Version}, Start: s.Start, End: s.End,
				Arabic: s.Arabic, French: s.French,
			})
		}
	}
	return groups, nil
}

// Save the visible bilingual cue as one timed subtitle. Unedited groups remain
// views over their source segments. The versions prevent stale drafts from
// overwriting a change to either language of any member of the visible cue.
func (a *API) editReviewGroup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs        []string `json:"ids"`
		Versions   []int64  `json:"versions"`
		Generation int64    `json:"generation"`
		Field      string   `json:"field"`
		Text       string   `json:"text"`
	}
	if err := decode(w, r, &b); err != nil {
		apiError(w, err)
		return
	}
	if len(b.IDs) == 0 || len(b.IDs) != len(b.Versions) || b.IDs[0] != r.PathValue("segment") ||
		(b.Field != "arabic" && b.Field != "french") || strings.TrimSpace(b.Text) == "" || len(b.Text) > 16000 {
		apiError(w, errors.New("Sous-titre invalide"))
		return
	}
	ctx, owner, pid := r.Context(), who(r).User, r.PathValue("id")
	before, err := a.Store.Get(ctx, owner, pid)
	if err != nil {
		apiError(w, err)
		return
	}
	if before.Generation != b.Generation || (before.Stage != "ready" && before.Stage != "review") || before.TranslationSource == 0 {
		apiError(w, ErrConflict)
		return
	}
	first := slices.IndexFunc(before.Segments, func(s Segment) bool { return s.ID == b.IDs[0] })
	if first < 0 || len(b.IDs) > len(before.Segments)-first {
		apiError(w, ErrConflict)
		return
	}
	for i, s := range before.Segments[first : first+len(b.IDs)] {
		if s.ID != b.IDs[i] || s.Version != b.Versions[i] {
			apiError(w, ErrConflict)
			return
		}
	}
	beforeSegment := before.Segments[first]
	group := reviewGroup{End: beforeSegment.End, Arabic: beforeSegment.Arabic, French: beforeSegment.French}
	if !beforeSegment.ReviewBoundary {
		groups, err := a.reviewLayout(ctx, owner, before)
		if err != nil {
			apiError(w, err)
			return
		}
		i := slices.IndexFunc(groups, func(group reviewGroup) bool { return slices.Equal(group.IDs, b.IDs) })
		if i < 0 {
			apiError(w, ErrConflict)
			return
		}
		group = groups[i]
	} else if len(b.IDs) != 1 {
		apiError(w, ErrConflict)
		return
	}
	if (b.Field == "arabic" && group.Arabic == b.Text) || (b.Field == "french" && group.French == b.Text) {
		jsonOut(w, before)
		return
	}
	if (b.Field == "arabic" && len(group.French) > 16000) || (b.Field == "french" && len(group.Arabic) > 16000) {
		apiError(w, errors.New("Sous-titre trop volumineux"))
		return
	}
	p, err := a.Store.Mutate(ctx, owner, pid, func(p *Project, _ pgx.Tx) error {
		if p.Version != before.Version || p.Generation != before.Generation || p.Stage != before.Stage ||
			p.Width != before.Width || p.Height != before.Height {
			return ErrConflict
		}
		s := &p.Segments[first]
		s.End, s.Arabic, s.French, s.ReviewBoundary = group.End, group.Arabic, group.French, true
		updateSubtitleText(p, s, b.Field, b.Text)
		p.Segments = slices.Delete(p.Segments, first+1, first+len(b.IDs))
		return nil
	})
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, p)
}

// This explicit CSRF-protected transition also recovers old Arabic-only projects.
// It never replaces an existing French translation or human French edits.
func (a *API) prepareReview(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Version int64 `json:"version"`
	}
	if err := decode(w, r, &b); err != nil {
		apiError(w, err)
		return
	}
	p, err := a.Store.Mutate(r.Context(), who(r).User, r.PathValue("id"), func(p *Project, tx pgx.Tx) error {
		if p.Version != b.Version {
			return ErrConflict
		}
		if p.Stage != "arabic" || p.TranslationSource > 0 {
			return nil
		}
		if err := ValidateSegments(p.Segments); err != nil {
			return err
		}
		for _, s := range p.Segments {
			if strings.TrimSpace(s.French) != "" {
				return ErrConflict
			}
		}
		p.ConfirmedArabic = p.ArabicVersion
		p.Stage = "translating"
		return enqueue(r.Context(), tx, who(r).User, *p, "translate")
	})
	if err != nil {
		apiError(w, err)
		return
	}
	jsonOut(w, p)
}

// Backfill is explicit and bounded; run the dry report before a separately
// authorized rollout. No inference is performed by this command itself.
func (s *Store) BackfillReview(ctx context.Context, apply bool, limit int) (int, error) {
	if limit < 1 || limit > 1000 {
		return 0, errors.New("Limite de reprise invalide")
	}
	rows, err := s.DB.Query(ctx, `SELECT owner_id,id FROM projects
 WHERE document->>'stage'='arabic'
 AND COALESCE((document->>'translation_source')::bigint,0)=0
 AND NOT EXISTS (
   SELECT 1 FROM jsonb_array_elements(COALESCE(document->'segments','[]'::jsonb)) seg
   WHERE btrim(COALESCE(seg->>'french',''))<>''
 ) ORDER BY id LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	type entry struct{ owner, id string }
	entries := []entry{}
	for rows.Next() {
		var e entry
		if err = rows.Scan(&e.owner, &e.id); err != nil {
			rows.Close()
			return 0, err
		}
		entries = append(entries, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	if !apply {
		return len(entries), nil
	}
	count := 0
	for _, e := range entries {
		_, err = s.Mutate(ctx, e.owner, e.id, func(p *Project, tx pgx.Tx) error {
			if p.Stage != "arabic" || p.TranslationSource > 0 {
				return nil
			}
			if err := ValidateSegments(p.Segments); err != nil {
				return err
			}
			for _, seg := range p.Segments {
				if strings.TrimSpace(seg.French) != "" {
					return nil
				}
			}
			p.ConfirmedArabic = p.ArabicVersion
			p.Stage = "translating"
			if err := enqueue(ctx, tx, e.owner, *p, "translate"); err != nil {
				return err
			}
			count++
			return nil
		})
		if err != nil {
			return count, err
		}
	}
	return count, nil
}
