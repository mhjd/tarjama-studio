package studio

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func (a *API) session(w http.ResponseWriter, r *http.Request) {
	account := who(r)
	var powerUser *bool
	var value bool
	err := a.Store.DB.QueryRow(r.Context(), "SELECT power_user FROM account_review_preferences WHERE owner_id=$1", account.User).Scan(&value)
	if err == nil {
		powerUser = &value
	} else if !errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Lecture impossible", http.StatusServiceUnavailable)
		return
	}
	jsonOut(w, map[string]any{"id": account.User, "csrf": account.CSRF, "power_user": powerUser})
}

func (a *API) setReviewPreferences(w http.ResponseWriter, r *http.Request) {
	var input struct {
		PowerUser   *bool `json:"power_user"`
		OnlyIfUnset bool  `json:"only_if_unset"`
	}
	if err := decode(w, r, &input); err != nil {
		apiError(w, err)
		return
	}
	if input.PowerUser == nil {
		http.Error(w, "Choix du mode de relecture manquant", http.StatusBadRequest)
		return
	}
	var value bool
	err := a.Store.DB.QueryRow(r.Context(), `INSERT INTO account_review_preferences(owner_id,power_user)
 VALUES ($1,$2) ON CONFLICT(owner_id) DO UPDATE
 SET power_user=CASE WHEN $3 THEN account_review_preferences.power_user ELSE excluded.power_user END
 RETURNING power_user`, who(r).User, *input.PowerUser, input.OnlyIfUnset).Scan(&value)
	if err != nil {
		http.Error(w, "Enregistrement impossible", http.StatusServiceUnavailable)
		return
	}
	jsonOut(w, map[string]bool{"power_user": value})
}
