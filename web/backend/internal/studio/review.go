package studio

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type reviewGroup struct {
	IDs    []string `json:"ids"`
	Start  int64    `json:"start_ms"`
	End    int64    `json:"end_ms"`
	Arabic string   `json:"arabic"`
	French string   `json:"french"`
}

// The bilingual review uses the complete subtitles prepared for French export.
// The source segments remain available for alignment and ongoing jobs.
func (a *API) reviewGroups(w http.ResponseWriter, r *http.Request) {
	p, err := a.Store.Get(r.Context(), who(r).User, r.PathValue("id"))
	if err != nil {
		apiError(w, err)
		return
	}
	if p.Stage == "cleaning" || p.Stage == "transcribing" {
		apiError(w, ErrConflict)
		return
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
		cues, e := sentenceExportCues(r.Context(), p.Segments, width, height)
		if e != nil {
			apiError(w, e)
			return
		}
		for _, cue := range cues {
			segments := p.Segments[cue.First : cue.Last+1]
			ids := make([]string, 0, len(segments))
			arabic := make([]string, 0, len(segments))
			for _, s := range segments {
				ids = append(ids, s.ID)
				arabic = append(arabic, strings.TrimSpace(s.Arabic))
			}
			groups = append(groups, reviewGroup{
				IDs: ids, Start: cue.Start, End: cue.End,
				Arabic: strings.Join(arabic, " "), French: cue.Text,
			})
		}
	} else {
		for _, s := range p.Segments {
			groups = append(groups, reviewGroup{
				IDs: []string{s.ID}, Start: s.Start, End: s.End,
				Arabic: s.Arabic, French: s.French,
			})
		}
	}
	jsonOut(w, map[string]any{"version": p.Version, "groups": groups})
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
