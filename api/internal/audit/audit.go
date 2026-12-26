// Package audit records who changed what. Services record an entry with the
// same queries as the change, inside its transaction, so a change that rolls
// back leaves no entry.
package audit

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const (
	AppCreate           = "app.create"
	AppDelete           = "app.delete"
	AppOpen             = "app.open"
	AppRoles            = "app.roles"
	AppPreferences      = "app.preferences"
	AppSecretAdd        = "app.secret_add"    //nolint:gosec // the name of an action
	AppSecretRemove     = "app.secret_remove" //nolint:gosec // the name of an action
	AppUpdate           = "app.update"
	ApprovedEmailAdd    = "approved_email.add"
	ApprovedEmailRemove = "approved_email.remove"
	AttributeCreate     = "attribute.create"
	AttributeDelete     = "attribute.delete"
	AttributeUpdate     = "attribute.update"
	BackupCreate        = "backup.create"
	BackupDownload      = "backup.download"
	BackupDelete        = "backup.delete"
	GroupAccess         = "group.access"
	GroupCreate         = "group.create"
	GroupDelete         = "group.delete"
	GroupMemberAdd      = "group.member_add"
	GroupMemberRemove   = "group.member_remove"
	GroupUpdate         = "group.update"
	InviteCreate        = "invite.create"
	InviteRevoke        = "invite.revoke"
	SessionRevoke       = "session.revoke"
	SettingUpdate       = "setting.update"
	SigningKeyAdd       = "signing_key.add"
	SigningKeyReplace   = "signing_key.replace"
	UserAccess          = "user.access"
	UserAttributes      = "user.attributes"
	UserCreate          = "user.create"
	UserDelete          = "user.delete"
	UserDisable         = "user.disable"
	UserEnable          = "user.enable"
	UserPasskeyRemove   = auth.AuditPasskeyRemove
	UserPassword        = "user.password"
	UserPasswordReset   = "user.password_reset"
	UserSignOut         = "user.sign_out"
	UserVerifyEmail     = "user.verify_email"
)

const (
	TargetApp           = "app"
	TargetApprovedEmail = "approved_email"
	TargetAttribute     = "attribute"
	TargetBackup        = "backup"
	TargetGroup         = "group"
	TargetInvite        = "invite"
	TargetSetting       = "setting"
	TargetSigningKey    = "signing_key"
	TargetUser          = "user"
)

type Entry struct {
	Action     string
	TargetType string
	TargetID   string
	// TargetName is how the target reads to a person, kept so the entry
	// still makes sense after the target is renamed or deleted.
	TargetName string
	// Details is stored as JSON. Never put a secret in it.
	Details any
	// By names who did it when nobody is signed in, such as an app.
	By string
}

// Change is the details of an entry that changed one value.
func Change(from, to any) map[string]any {
	return map[string]any{"from": from, "to": to}
}

// Record saves e as done by the signed-in caller from their address, or with no
// actor when nobody is signed in, which the audit log shows as e.By or System.
func Record(ctx context.Context, q *db.Queries, e Entry) error {
	details := []byte("{}")
	if e.Details != nil {
		var err error
		if details, err = json.Marshal(e.Details); err != nil {
			return fmt.Errorf("encode %s details: %w", e.Action, err)
		}
	}
	s, signedIn := auth.SessionFrom(ctx)
	err := q.InsertAuditEntry(ctx, db.InsertAuditEntryParams{
		Actor:      pgtype.UUID{Bytes: s.User.ID, Valid: signedIn},
		ActorName:  cmp.Or(s.User.Name, e.By),
		Action:     e.Action,
		TargetType: e.TargetType,
		TargetID:   e.TargetID,
		TargetName: e.TargetName,
		Details:    details,
		Ip:         auth.ClientIP(ctx),
	})
	if err != nil {
		return fmt.Errorf("record %s: %w", e.Action, err)
	}
	return nil
}
