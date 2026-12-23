package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
)

// PreferencesHandler takes the list of preferences an app shares with the
// others, which it sends when it starts. Settings that only matter in one app
// belong in its own database. An empty list is fine: the app stopped using them.
func PreferencesHandler(pool *pgxpool.Pool) http.HandlerFunc {
	return receive(pool, "preferences", func(body []byte) (change, error) {
		var sent struct {
			Preferences *[]preference.Preference `json:"preferences"`
		}
		if json.Unmarshal(body, &sent) != nil || sent.Preferences == nil {
			return nil, errors.New(`the body must be JSON like {"preferences": [{"key": "reduce_motion", "label": "Reduce motion", "type": "boolean", "default": false}]}`)
		}
		list, err := preference.Clean(*sent.Preferences)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, q *db.Queries, a db.App) error {
			change, err := preference.Replace(ctx, q, a.ID, list)
			if err != nil || change == nil {
				return err
			}
			details := map[string]any{"from": change.From, "to": change.To}
			if len(change.Edited) > 0 {
				details["edited"] = change.Edited
			}
			return audit.Record(ctx, q, audit.Entry{
				Action:     audit.AppPreferences,
				TargetType: audit.TargetApp,
				TargetID:   a.ID.String(),
				TargetName: a.Name,
				Details:    details,
				By:         sentBy(a),
			})
		}, nil
	})
}
