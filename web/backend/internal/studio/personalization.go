package studio

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Instructions belong to an identity, never to the shared provider configuration.
type Instructions struct {
	Cleanup   string `json:"cleanup"`
	Translate string `json:"translate"`
}

func (v Instructions) forKind(kind string) string {
	if kind == "cleanup" {
		return v.Cleanup
	}
	if kind == "translate" {
		return v.Translate
	}
	return ""
}

func (v *Instructions) normalize() error {
	v.Cleanup = strings.TrimSpace(v.Cleanup)
	v.Translate = strings.TrimSpace(v.Translate)
	for _, text := range []string{v.Cleanup, v.Translate} {
		if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 2000 || len(text) > 8000 {
			return errors.New("Limitez chaque champ à 2 000 caractères")
		}
		for _, r := range text {
			if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
				return errors.New("Caractère non autorisé")
			}
		}
	}
	return nil
}

func (s *Store) Instructions(ctx context.Context, owner string) (Instructions, error) {
	var v Instructions
	err := s.DB.QueryRow(ctx, "SELECT cleanup,translate FROM user_instructions WHERE owner_id=$1", owner).Scan(&v.Cleanup, &v.Translate)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	return v, err
}

func (a *API) getInstructions(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.Instructions(r.Context(), who(r).User)
	if err != nil {
		http.Error(w, "Lecture impossible", 503)
		return
	}
	jsonOut(w, v)
}

func (a *API) setInstructions(w http.ResponseWriter, r *http.Request) {
	var v Instructions
	if err := decode(w, r, &v); err != nil {
		apiError(w, err)
		return
	}
	if err := v.normalize(); err != nil {
		apiError(w, err)
		return
	}
	_, err := a.Store.DB.Exec(r.Context(), `INSERT INTO user_instructions(owner_id,cleanup,translate) VALUES($1,$2,$3)
 ON CONFLICT(owner_id) DO UPDATE SET cleanup=excluded.cleanup,translate=excluded.translate`, who(r).User, v.Cleanup, v.Translate)
	if err != nil {
		http.Error(w, "Enregistrement impossible", 503)
		return
	}
	jsonOut(w, v)
}
