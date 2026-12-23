package openid

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
)

// maxPreferenceSaves is how often an app can change one person's preferences in
// an hour.
const maxPreferenceSaves = 600

// getPreferences gives an app the preferences of the person its access token is
// for. /userinfo has them too, but this is all an app needs to ask for on each
// page.
func (p *Provider) getPreferences(w http.ResponseWriter, r *http.Request) {
	if row, ok := p.tokenUser(w, r); ok {
		p.writePreferences(w, r, row)
	}
}

func (p *Provider) writePreferences(w http.ResponseWriter, r *http.Request, row db.GetAccessTokenUserRow) {
	values, err := preference.Values(r.Context(), p.q, row.AppID, row.User.ID)
	if err != nil {
		failLoading(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(values)
}

// savePreferences changes the ones in the body, and answers like getPreferences.
func (p *Provider) savePreferences(w http.ResponseWriter, r *http.Request) {
	row, ok := p.tokenUser(w, r)
	if !ok {
		return
	}
	refuse := func(status int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	if !p.saves.AllowKey(row.AppID.String() + " " + row.User.ID.String()) {
		refuse(http.StatusTooManyRequests, "this person's preferences were changed too often; try again later")
		return
	}
	var changes map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&changes); err != nil || changes == nil {
		refuse(http.StatusBadRequest, `the body must be JSON like {"theme": "dark"}`)
		return
	}
	err := preference.Save(r.Context(), p.pool, row.AppID, row.User.ID, changes)
	var invalid *preference.InvalidError
	if errors.As(err, &invalid) {
		refuse(http.StatusBadRequest, invalid.Error())
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "save preferences", "err", err)
		refuse(http.StatusInternalServerError, "could not save the preferences; try again")
		return
	}
	p.writePreferences(w, r, row)
}
