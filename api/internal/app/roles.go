package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	maxRoles       = 50
	maxPermissions = 50
	maxPermission  = 200
	maxRolesBody   = 256 << 10
	// maxRoleCalls is how often an app can send its roles in an hour. It only has
	// to when it starts.
	maxRoleCalls = 60
)

// RoleSpec describes one of an app's roles.
type RoleSpec struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
}

var roleKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}$`)

func cleanRoles(roles []RoleSpec) ([]RoleSpec, error) {
	if len(roles) > maxRoles {
		return nil, fmt.Errorf("an app can have at most %d roles", maxRoles)
	}
	out := make([]RoleSpec, len(roles))
	seen := map[string]bool{}
	for i, r := range roles {
		if !roleKey.MatchString(r.Key) {
			return nil, fmt.Errorf("%q can't be a role's key: use up to 64 letters, digits, and _ . : -", r.Key)
		}
		if seen[r.Key] {
			return nil, fmt.Errorf("the role %q is listed twice", r.Key)
		}
		seen[r.Key] = true
		r.Label = strings.TrimSpace(r.Label)
		if r.Label == "" || utf8.RuneCountInString(r.Label) > maxName {
			return nil, fmt.Errorf("the role %q needs a label of 1 to %d characters", r.Key, maxName)
		}
		permissions := []string{}
		for _, p := range r.Permissions {
			if p = strings.TrimSpace(p); p == "" {
				continue
			}
			if utf8.RuneCountInString(p) > maxPermission {
				return nil, fmt.Errorf("a permission of the role %q is over %d characters", r.Key, maxPermission)
			}
			permissions = append(permissions, p)
		}
		if len(permissions) > maxPermissions {
			return nil, fmt.Errorf("the role %q has over %d permissions", r.Key, maxPermissions)
		}
		r.Permissions = permissions
		out[i] = r
	}
	return out, nil
}

// setRoles makes roles the app's whole list, lowest first. The app must be
// locked. A role left out is deleted, unless someone has it. Then it's only marked
// as removed, and they keep it.
func setRoles(ctx context.Context, q *db.Queries, a db.App, roles []RoleSpec, by string) error {
	rows, err := q.ListAppRoles(ctx, pgtype.UUID{Bytes: a.ID, Valid: true})
	if err != nil {
		return fmt.Errorf("list roles: %w", err)
	}
	before := map[string]RoleSpec{}
	var oldOrder []string
	for _, r := range rows {
		if !r.RemovedAt.Valid {
			before[r.Key] = RoleSpec{Key: r.Key, Label: r.Label, Permissions: r.Permissions}
			oldOrder = append(oldOrder, r.Key)
		}
	}
	keys := make([]string, len(roles))
	var added, changed, removed []string
	for i, r := range roles {
		keys[i] = r.Key
		old, ok := before[r.Key]
		switch {
		case !ok:
			added = append(added, r.Key)
		case old.Label != r.Label || !slices.Equal(old.Permissions, r.Permissions):
			changed = append(changed, r.Key)
		}
	}
	for _, key := range oldOrder {
		if !slices.Contains(keys, key) {
			removed = append(removed, key)
		}
	}
	if len(added)+len(changed)+len(removed) == 0 && slices.Equal(keys, oldOrder) {
		return nil
	}

	if err := q.RemoveAppRoles(ctx, db.RemoveAppRolesParams{AppID: a.ID, Keys: keys}); err != nil {
		return fmt.Errorf("remove roles: %w", err)
	}
	for i, r := range roles {
		if err := q.SaveAppRole(ctx, db.SaveAppRoleParams{
			AppID: a.ID, Key: r.Key, Label: r.Label, Permissions: r.Permissions,
			Position: int32(i), //nolint:gosec // cleanRoles limits how many there are
		}); err != nil {
			return fmt.Errorf("save role: %w", err)
		}
	}
	if err := q.DeleteUnusedRoles(ctx, a.ID); err != nil {
		return fmt.Errorf("delete unused roles: %w", err)
	}
	details := map[string]any{"from": oldOrder, "to": keys}
	if len(changed) > 0 {
		details["edited"] = changed
	}
	return audit.Record(ctx, q, audit.Entry{
		Action:     audit.AppRoles,
		TargetType: audit.TargetApp,
		TargetID:   a.ID.String(),
		TargetName: a.Name,
		Details:    details,
		By:         by,
	})
}

// RolesHandler takes the list of roles an app sends when it starts, signed in
// with its client ID and secret. An app can only describe its own roles, not
// give them to anyone.
func RolesHandler(pool *pgxpool.Pool) http.HandlerFunc {
	// Every change is audited, and an app could bury everything else in there.
	limit := auth.NewRequestLimit(maxRoleCalls, time.Hour, nil)
	return func(w http.ResponseWriter, r *http.Request) {
		answer := func(status int, msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		fail := func(err error) {
			slog.ErrorContext(r.Context(), "save an app's roles", "err", err)
			answer(http.StatusInternalServerError, "could not save the roles; try again")
		}

		rawID, secret, _ := r.BasicAuth()
		id, err := uuid.Parse(rawID)
		if err == nil {
			err = CheckSecret(r.Context(), db.New(pool), id, secret)
			if err != nil && !errors.Is(err, ErrWrongSecret) {
				fail(err)
				return
			}
		}
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="client ID and secret"`)
			answer(http.StatusUnauthorized, ErrWrongSecret.Error())
			return
		}
		if !limit.AllowKey(id.String()) {
			answer(http.StatusTooManyRequests, "the app has sent its roles too often; try again in an hour")
			return
		}

		var body struct {
			Roles []RoleSpec `json:"roles"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRolesBody)).Decode(&body); err != nil {
			answer(http.StatusBadRequest, "the body must be JSON like {\"roles\": [{\"key\": \"admin\", \"label\": \"Admin\", \"permissions\": []}]}")
			return
		}
		// Almost certainly a bug in the app, and taking it at its word would
		// remove every role.
		if len(body.Roles) == 0 {
			answer(http.StatusBadRequest, "the list of roles is empty")
			return
		}
		roles, err := cleanRoles(body.Roles)
		if err != nil {
			answer(http.StatusBadRequest, err.Error())
			return
		}
		err = receiveRoles(r.Context(), pool, id, roles)
		if errors.Is(err, pgx.ErrNoRows) {
			answer(http.StatusUnauthorized, ErrWrongSecret.Error())
			return
		}
		if err != nil {
			fail(err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func receiveRoles(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID, roles []RoleSpec) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	a, err := q.LockApp(ctx, id)
	if err != nil {
		return fmt.Errorf("lock app: %w", err)
	}
	if err := setRoles(ctx, q, a, roles, a.Name+" (app)"); err != nil {
		return err
	}
	if err := q.MarkAppRolesSent(ctx, a.ID); err != nil {
		return fmt.Errorf("mark roles sent: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
