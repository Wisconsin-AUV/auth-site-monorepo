package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
)

var (
	errInviteUsed = errors.New("this invite has expired or been used up. Ask an admin for a new one")
	errClosed     = errors.New("only people with an invite can sign up. Ask an admin for one")
)

// NewInviteToken returns a token for an invite link and the hash to store.
func NewInviteToken() (token string, hash []byte, err error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("read invite token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(token), nil
}

// HashInviteToken is how an invite token is stored.
func HashInviteToken(token string) []byte {
	return hashToken(token)
}

// signupRules are what an account needs to sign up without an invite or a
// pre-approved email.
type signupRules struct {
	allowSignup bool
	// emailDomain is empty when any email may be used.
	emailDomain string
}

// grant is what to do for a new account once it exists. redeem adds what it did
// to details, for the audit log.
type grant struct {
	redeem func(ctx context.Context, q *db.Queries, userID uuid.UUID, details map[string]any) error
}

// grantSignup decides whether an account with email may sign up. An invite
// token or a pre-approved email skips the rules, but only an invite can add to
// groups: an approved email is easy to guess and may not be verified. Without
// checkApproved a pre-approval is ignored, for emails Slack hasn't verified.
// The first admin is made on the server with `auth user create`.
//
// It runs in the sign-up's transaction. A used invite or pre-approval stays
// locked until it commits, so it can't be used twice at once.
func grantSignup(ctx context.Context, q *db.Queries, rules signupRules, token, email string, checkApproved bool) (grant, error) {
	if token != "" {
		inv, err := q.UseInvite(ctx, hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return grant{}, errInviteUsed
		}
		if err != nil {
			return grant{}, fmt.Errorf("use invite: %w", err)
		}
		return grant{
			redeem: func(ctx context.Context, q *db.Queries, userID uuid.UUID, details map[string]any) error {
				if err := q.AddInviteUse(ctx, db.AddInviteUseParams{InviteID: inv.ID, UserID: userID}); err != nil {
					return err
				}
				groups, err := q.JoinInviteGroups(ctx, db.JoinInviteGroupsParams{InviteID: inv.ID, UserID: userID})
				details["invite"] = inv.ID
				if err != nil {
					return err
				}
				if len(groups) > 0 {
					details["groups"] = groups
				}
				values, err := q.CopyInviteAttributes(ctx, db.CopyInviteAttributesParams{InviteID: inv.ID, UserID: userID})
				for _, v := range values {
					noteAttribute(details, v.Label, v.Value)
				}
				return err
			},
		}, nil
	}

	if checkApproved {
		_, err := q.LockApprovedEmail(ctx, email)
		if err == nil {
			return grant{
				redeem: func(ctx context.Context, q *db.Queries, userID uuid.UUID, details map[string]any) error {
					details["approved email"] = true
					values, err := q.CopyApprovedEmailAttributes(ctx, db.CopyApprovedEmailAttributesParams{Email: email, UserID: userID})
					if err != nil {
						return err
					}
					for _, v := range values {
						noteAttribute(details, v.Label, v.Value)
					}
					return q.UseApprovedEmail(ctx, db.UseApprovedEmailParams{Email: email, UsedBy: pgtype.UUID{Bytes: userID, Valid: true}})
				},
			}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return grant{}, fmt.Errorf("check approved email: %w", err)
		}
	}

	if !InEmailDomain(email, rules.emailDomain) {
		return grant{}, errDomain{rules.emailDomain}
	}
	if !rules.allowSignup {
		return grant{}, errClosed
	}
	return grant{}, nil
}

func noteAttribute(details map[string]any, label string, value []byte) {
	noted, _ := details["attributes"].([]string)
	details["attributes"] = append(noted, label+": "+field.Format(value))
}

type errDomain struct{ domain string }

func (e errDomain) Error() string {
	return "that email isn't at " + e.domain + ". Use your @" + e.domain + " email, or ask an admin for an invite"
}

// record finishes the sign-up of u, who signs in with method.
func (g grant) record(ctx context.Context, q *db.Queries, u db.User, method string) error {
	details := map[string]any{"email": u.Email, "with": method}
	if g.redeem != nil {
		if err := g.redeem(ctx, q, u.ID, details); err != nil {
			return fmt.Errorf("record invite use: %w", err)
		}
	}
	return recordOwn(ctx, q, u, auditSignUp, details)
}
