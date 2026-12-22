package auth

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

// What people do to their own accounts, as the audit log names it. The audit
// package has the rest, and imports this one.
const (
	// AuditPasskeyAdd and AuditPasskeyRemove are also what admins do.
	AuditPasskeyAdd    = "user.passkey_add"
	AuditPasskeyRemove = "user.passkey_remove" //nolint:gosec // the name of an action

	auditPassword    = "user.password" //nolint:gosec // the name of an action
	auditProfile     = "user.profile"
	auditSignUp      = "user.sign_up"
	auditSlackLink   = "user.slack_link"
	auditVerifyEmail = "user.verify_email"
)

// recordOwn saves that u did action to their own account. They may not be
// signed in yet.
func recordOwn(ctx context.Context, q *db.Queries, u db.User, action string, details map[string]any) error {
	if details == nil {
		details = map[string]any{}
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("encode %s details: %w", action, err)
	}
	if err := q.InsertAuditEntry(ctx, db.InsertAuditEntryParams{
		Actor:      pgtype.UUID{Bytes: u.ID, Valid: true},
		ActorName:  u.Name,
		Action:     action,
		TargetType: "user",
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    raw,
		Ip:         ClientIP(ctx),
	}); err != nil {
		return fmt.Errorf("record %s: %w", action, err)
	}
	return nil
}

// profileChanges is empty if nothing changed. pending is the new email if it
// has to be verified first.
func profileChanges(before, after db.User, pending string) map[string]any {
	out := map[string]any{}
	add := func(field, from, to string) {
		if from != to {
			out[field] = from + " → " + to
		}
	}
	add("name", before.Name, after.Name)
	add("username", before.Username, after.Username)
	add("email", before.Email, after.Email)
	if pending != "" {
		out["verifying"] = pending
	}
	return out
}
