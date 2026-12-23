package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
)

const (
	maxSentBody = 256 << 10
	// maxSends is how often an app can send one of its lists in an hour. It only
	// has to when it starts.
	maxSends = 60
)

// change saves what an app sent. The app is locked.
type change func(ctx context.Context, q *db.Queries, a db.App) error

// sentBy is who the audit log says made a change that an app sent.
func sentBy(a db.App) string { return a.Name + " (app)" }

// receive takes a list an app sends when it starts, signed in with its client ID
// and secret. An error from read is the app's to fix.
func receive(pool *pgxpool.Pool, what string, read func(body []byte) (change, error)) http.HandlerFunc {
	// Every change is audited, and an app could bury everything else in there.
	limit := auth.NewRequestLimit(maxSends, time.Hour, nil)
	return func(w http.ResponseWriter, r *http.Request) {
		answer := func(status int, msg string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		}
		fail := func(err error) {
			slog.ErrorContext(r.Context(), "save what an app sent", "what", what, "err", err)
			answer(http.StatusInternalServerError, "could not save the "+what+"; try again")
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
			answer(http.StatusTooManyRequests, "the app has sent its "+what+" too often; try again in an hour")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxSentBody))
		if err != nil {
			answer(http.StatusBadRequest, "could not read the body, or it's too long")
			return
		}
		save, err := read(body)
		if err != nil {
			answer(http.StatusBadRequest, err.Error())
			return
		}
		var conflict *preference.ConflictError
		switch err := apply(r.Context(), pool, id, save); {
		case errors.Is(err, pgx.ErrNoRows):
			answer(http.StatusUnauthorized, ErrWrongSecret.Error())
		case errors.As(err, &conflict):
			answer(http.StatusConflict, conflict.Error())
		case err != nil:
			fail(err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

func apply(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID, save change) error {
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
	if err := save(ctx, q, a); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}
