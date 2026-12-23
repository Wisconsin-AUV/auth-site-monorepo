// Package invite manages invite links and pre-approved emails. Signing up
// with them is in package auth.
package invite

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/attribute"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	maxUses         = 100
	maxExpiry       = 90 * 24 * time.Hour
	maxNoteLen      = 200
	maxGroups       = 50
	maxEmailsAtOnce = 200
)

type Options struct {
	// Mailer is nil when the API can't send email.
	Mailer    email.Sender
	PublicURL string
	TeamName  string
}

type Service struct {
	authv1connect.UnimplementedInviteServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
	opts func() Options
}

func NewService(pool *pgxpool.Pool, opts func() Options) *Service {
	return &Service{pool: pool, q: db.New(pool), opts: opts}
}

func state(i db.Invite, now time.Time) authv1.InviteState {
	switch {
	case i.RevokedAt.Valid:
		return authv1.InviteState_INVITE_STATE_REVOKED
	case i.Uses >= i.MaxUses:
		return authv1.InviteState_INVITE_STATE_USED_UP
	case !i.ExpiresAt.Time.After(now):
		return authv1.InviteState_INVITE_STATE_EXPIRED
	}
	return authv1.InviteState_INVITE_STATE_ACTIVE
}

// profile is a user joined with LEFT JOIN, unset when the user is gone.
func profile(id pgtype.UUID, name, username pgtype.Text, createdAt pgtype.Timestamptz) *authv1.Profile {
	if !id.Valid || !name.Valid {
		return nil
	}
	return auth.PublicProfile(id.Bytes, name.String, username.String, createdAt)
}

func timestamp(t pgtype.Timestamptz) *timestamppb.Timestamp {
	if !t.Valid {
		return nil
	}
	return timestamppb.New(t.Time)
}

// extras is what an invite's own row doesn't have.
type extras struct {
	uses       map[int64][]*authv1.InviteUse
	groups     map[int64][]*authv1.Group
	attributes map[int64][]*authv1.AttributeValue
}

func toProto(i db.Invite, creator *authv1.Profile, x extras) *authv1.Invite {
	return &authv1.Invite{
		Id:         i.ID,
		MaxUses:    i.MaxUses,
		Uses:       i.Uses,
		Note:       i.Note,
		Email:      i.Email,
		ExpiresAt:  timestamp(i.ExpiresAt),
		RevokedAt:  timestamp(i.RevokedAt),
		CreatedAt:  timestamp(i.CreatedAt),
		CreatedBy:  creator,
		UsedBy:     x.uses[i.ID],
		Groups:     x.groups[i.ID],
		Attributes: x.attributes[i.ID],
		State:      state(i, time.Now()),
	}
}

func listExtras(ctx context.Context, q *db.Queries, ids []int64) (x extras, err error) {
	if x.uses, err = listUses(ctx, q, ids); err != nil {
		return x, rpc.Internal(err, "list invite uses")
	}
	if x.groups, err = listGroups(ctx, q, ids); err != nil {
		return x, rpc.Internal(err, "list invite groups")
	}
	rows, err := q.ListInviteAttributes(ctx, ids)
	if err != nil {
		return x, rpc.Internal(err, "list invite attributes")
	}
	x.attributes = map[int64][]*authv1.AttributeValue{}
	for _, r := range rows {
		x.attributes[r.InviteID] = append(x.attributes[r.InviteID], attribute.ValueProto(r.AttributeID, r.Value))
	}
	return x, nil
}

func listUses(ctx context.Context, q *db.Queries, ids []int64) (map[int64][]*authv1.InviteUse, error) {
	rows, err := q.ListInviteUses(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64][]*authv1.InviteUse{}
	for _, r := range rows {
		out[r.InviteID] = append(out[r.InviteID], &authv1.InviteUse{
			User:   auth.PublicProfile(r.ID, r.Name, r.Username, r.CreatedAt),
			UsedAt: timestamp(r.UsedAt),
		})
	}
	return out, nil
}

func listGroups(ctx context.Context, q *db.Queries, ids []int64) (map[int64][]*authv1.Group, error) {
	rows, err := q.ListInviteGroups(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64][]*authv1.Group{}
	for _, r := range rows {
		out[r.InviteID] = append(out[r.InviteID], &authv1.Group{Id: r.ID.String(), Name: r.Name})
	}
	return out, nil
}

func (s *Service) ListInvites(ctx context.Context, _ *authv1.ListInvitesRequest) (*authv1.ListInvitesResponse, error) {
	rows, err := s.q.ListInvites(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list invites")
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.Invite.ID
	}
	x, err := listExtras(ctx, s.q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*authv1.Invite, len(rows))
	for i, r := range rows {
		creator := profile(r.Invite.CreatedBy, r.CreatorName, r.CreatorUsername, r.CreatorCreatedAt)
		out[i] = toProto(r.Invite, creator, x)
	}
	return &authv1.ListInvitesResponse{Invites: out}, nil
}

func (s *Service) CreateInvite(ctx context.Context, req *authv1.CreateInviteRequest) (*authv1.CreateInviteResponse, error) {
	if req.GetMaxUses() < 1 || req.GetMaxUses() > maxUses {
		return nil, rpc.Invalid("uses must be from 1 to %d", maxUses)
	}
	expiry := time.Duration(req.GetExpiresInHours()) * time.Hour
	if expiry < time.Hour || expiry > maxExpiry {
		return nil, rpc.Invalid("expiry must be from 1 hour to 90 days")
	}
	note := strings.TrimSpace(req.GetNote())
	if utf8.RuneCountInString(note) > maxNoteLen {
		return nil, rpc.Invalid("note must be at most %d characters", maxNoteLen)
	}
	if len(req.GetGroupIds()) > maxGroups {
		return nil, rpc.Invalid("an invite can add to at most %d groups", maxGroups)
	}
	groupIDs := map[uuid.UUID]bool{}
	for _, raw := range req.GetGroupIds() {
		id, err := rpc.ParseID(raw, "group")
		if err != nil {
			return nil, err
		}
		groupIDs[id] = true
	}
	opts := s.opts()
	var to string
	if req.GetEmail() != "" {
		var err error
		if to, err = auth.NormalizeEmail(req.GetEmail()); err != nil {
			return nil, rpc.Invalid("%s", err)
		}
		if opts.Mailer == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this server can't send email"))
		}
	}
	token, hash, err := auth.NewInviteToken()
	if err != nil {
		return nil, rpc.Internal(err, "create token")
	}
	url := strings.TrimRight(opts.PublicURL, "/") + "/register?invite=" + token
	expires := time.Now().Add(expiry)

	sess, _ := auth.SessionFrom(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	values, err := attribute.Parse(ctx, q, req.GetAttributes())
	if err != nil {
		return nil, err
	}
	groupNames := make([]string, 0, len(groupIDs))
	var inv db.Invite
	// The groups can make whoever uses the invite an admin.
	err = access.Guard(ctx, q, func() (err error) {
		if inv, err = q.CreateInvite(ctx, db.CreateInviteParams{
			TokenHash: hash,
			MaxUses:   req.GetMaxUses(),
			Note:      note,
			Email:     to,
			ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
			CreatedBy: pgtype.UUID{Bytes: sess.User.ID, Valid: sess.User.ID != uuid.Nil},
		}); err != nil {
			return rpc.Internal(err, "create invite")
		}
		for id := range groupIDs {
			name, err := q.AddInviteGroup(ctx, db.AddInviteGroupParams{InviteID: inv.ID, GroupID: id})
			if err != nil {
				return rpc.DBError(err, "group")
			}
			groupNames = append(groupNames, name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(groupNames)
	var given []string
	for _, v := range values {
		if v.JSON == nil {
			continue
		}
		if err := q.AddInviteAttribute(ctx, db.AddInviteAttributeParams{InviteID: inv.ID, AttributeID: v.Attribute.ID, Value: v.JSON}); err != nil {
			return nil, rpc.Internal(err, "add attribute")
		}
		given = append(given, attribute.Describe(v))
	}
	details := map[string]any{"max_uses": inv.MaxUses, "expires_at": expires.UTC().Format(time.RFC3339)}
	if len(groupNames) > 0 {
		details["groups"] = groupNames
	}
	if len(given) > 0 {
		details["attributes"] = given
	}
	if to != "" {
		details["email"] = to
	}
	if err := record(ctx, q, audit.InviteCreate, inv, details); err != nil {
		return nil, err
	}
	x, err := listExtras(ctx, q, []int64{inv.ID})
	if err != nil {
		return nil, err
	}
	// Sent before commit so a failed email leaves no invite behind.
	if to != "" {
		msg, err := email.InviteEmail(to, email.Invite{
			Inviter: sess.User.Name,
			URL:     url,
			Expires: "on " + expires.UTC().Format("2 January 2006"),
			Team:    opts.TeamName,
			Year:    time.Now().Year(),
		})
		if err != nil {
			return nil, rpc.Internal(err, "render email")
		}
		if err := opts.Mailer.Send(ctx, msg); err != nil {
			slog.Error("send invite", "err", err)
			return nil, connect.NewError(connect.CodeAborted, errors.New("could not send the email; try again"))
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	creator := auth.PublicProfile(sess.User.ID, sess.User.Name, sess.User.Username, sess.User.CreatedAt)
	return &authv1.CreateInviteResponse{Invite: toProto(inv, creator, x), Url: url}, nil
}

func inviteName(i db.Invite) string {
	if i.Note != "" {
		return i.Note
	}
	if i.Email != "" {
		return i.Email
	}
	return "Invite " + strconv.FormatInt(i.ID, 10)
}

func record(ctx context.Context, q *db.Queries, action string, i db.Invite, details any) error {
	err := audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetInvite,
		TargetID:   strconv.FormatInt(i.ID, 10),
		TargetName: inviteName(i),
		Details:    details,
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

func (s *Service) RevokeInvite(ctx context.Context, req *authv1.RevokeInviteRequest) (*authv1.RevokeInviteResponse, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	before, err := q.GetInvite(ctx, req.GetId())
	if err != nil {
		return nil, rpc.DBError(err, "invite")
	}
	inv, err := q.RevokeInvite(ctx, req.GetId())
	if err != nil {
		return nil, rpc.Internal(err, "revoke invite")
	}
	if !before.Invite.RevokedAt.Valid {
		if err := record(ctx, q, audit.InviteRevoke, inv, map[string]any{"uses": inv.Uses}); err != nil {
			return nil, err
		}
	}
	x, err := listExtras(ctx, q, []int64{inv.ID})
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	creator := profile(before.Invite.CreatedBy, before.CreatorName, before.CreatorUsername, before.CreatorCreatedAt)
	return &authv1.RevokeInviteResponse{Invite: toProto(inv, creator, x)}, nil
}

func (s *Service) CheckInvite(ctx context.Context, req *authv1.CheckInviteRequest) (*authv1.CheckInviteResponse, error) {
	token := strings.TrimSpace(req.GetToken())
	if token == "" {
		return &authv1.CheckInviteResponse{}, nil
	}
	inv, err := s.q.GetInviteByToken(ctx, auth.HashInviteToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return &authv1.CheckInviteResponse{}, nil
	}
	if err != nil {
		return nil, rpc.Internal(err, "load invite")
	}
	if state(inv, time.Now()) != authv1.InviteState_INVITE_STATE_ACTIVE {
		return &authv1.CheckInviteResponse{}, nil
	}
	return &authv1.CheckInviteResponse{Valid: true, Email: inv.Email}, nil
}

func listApproved(ctx context.Context, q *db.Queries) ([]*authv1.ApprovedEmail, error) {
	rows, err := q.ListApprovedEmails(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list approved emails")
	}
	values, err := q.ListApprovedEmailAttributes(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list attributes")
	}
	attributes := map[string][]*authv1.AttributeValue{}
	for _, v := range values {
		attributes[v.Email] = append(attributes[v.Email], attribute.ValueProto(v.AttributeID, v.Value))
	}
	out := make([]*authv1.ApprovedEmail, len(rows))
	for i, r := range rows {
		a := r.ApprovedEmail
		out[i] = &authv1.ApprovedEmail{
			Email:      a.Email,
			CreatedBy:  profile(a.CreatedBy, r.CreatorName, r.CreatorUsername, r.CreatorCreatedAt),
			CreatedAt:  timestamp(a.CreatedAt),
			UsedBy:     profile(a.UsedBy, r.UserName, r.UserUsername, r.UserCreatedAt),
			UsedAt:     timestamp(a.UsedAt),
			Attributes: attributes[a.Email],
		}
	}
	return out, nil
}

func (s *Service) ListApprovedEmails(ctx context.Context, _ *authv1.ListApprovedEmailsRequest) (*authv1.ListApprovedEmailsResponse, error) {
	out, err := listApproved(ctx, s.q)
	if err != nil {
		return nil, err
	}
	return &authv1.ListApprovedEmailsResponse{ApprovedEmails: out}, nil
}

func (s *Service) AddApprovedEmails(ctx context.Context, req *authv1.AddApprovedEmailsRequest) (*authv1.AddApprovedEmailsResponse, error) {
	if len(req.GetEmails()) == 0 {
		return nil, rpc.Invalid("add at least one email")
	}
	if len(req.GetEmails()) > maxEmailsAtOnce {
		return nil, rpc.Invalid("add at most %d emails at once", maxEmailsAtOnce)
	}
	seen := map[string]bool{}
	var emails []string
	for _, raw := range req.GetEmails() {
		e, err := auth.NormalizeEmail(raw)
		if err != nil {
			return nil, rpc.Invalid("%s: %s", strings.TrimSpace(raw), err)
		}
		if !seen[e] {
			seen[e] = true
			emails = append(emails, e)
		}
	}

	sess, _ := auth.SessionFrom(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	values, err := attribute.Parse(ctx, q, req.GetAttributes())
	if err != nil {
		return nil, err
	}
	for _, e := range emails {
		_, err := q.AddApprovedEmail(ctx, db.AddApprovedEmailParams{
			Email:     e,
			CreatedBy: pgtype.UUID{Bytes: sess.User.ID, Valid: sess.User.ID != uuid.Nil},
		})
		if err != nil {
			return nil, rpc.Internal(err, "approve email")
		}
		// It may have been approved before, with others.
		if err := q.ClearApprovedEmailAttributes(ctx, e); err != nil {
			return nil, rpc.Internal(err, "clear attributes")
		}
		var given []string
		for _, v := range values {
			if v.JSON == nil {
				continue
			}
			if err := q.AddApprovedEmailAttribute(ctx, db.AddApprovedEmailAttributeParams{Email: e, AttributeID: v.Attribute.ID, Value: v.JSON}); err != nil {
				return nil, rpc.Internal(err, "add attribute")
			}
			given = append(given, attribute.Describe(v))
		}
		var details map[string]any
		if len(given) > 0 {
			details = map[string]any{"attributes": given}
		}
		err = audit.Record(ctx, q, audit.Entry{
			Action:     audit.ApprovedEmailAdd,
			TargetType: audit.TargetApprovedEmail,
			TargetID:   e,
			TargetName: e,
			Details:    details,
		})
		if err != nil {
			return nil, rpc.Internal(err, "record audit entry")
		}
	}
	approved, err := listApproved(ctx, q)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	added := slices.DeleteFunc(approved, func(a *authv1.ApprovedEmail) bool { return !seen[a.GetEmail()] })
	return &authv1.AddApprovedEmailsResponse{ApprovedEmails: added}, nil
}

func (s *Service) RemoveApprovedEmail(ctx context.Context, req *authv1.RemoveApprovedEmailRequest) (*authv1.RemoveApprovedEmailResponse, error) {
	e := strings.ToLower(strings.TrimSpace(req.GetEmail()))
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "begin")
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := s.q.WithTx(tx)
	removed, err := q.RemoveApprovedEmail(ctx, e)
	if err != nil {
		return nil, rpc.DBError(err, "approved email")
	}
	err = audit.Record(ctx, q, audit.Entry{
		Action:     audit.ApprovedEmailRemove,
		TargetType: audit.TargetApprovedEmail,
		TargetID:   removed.Email,
		TargetName: removed.Email,
		Details:    map[string]any{"used": removed.UsedAt.Valid},
	})
	if err != nil {
		return nil, rpc.Internal(err, "record audit entry")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, rpc.Internal(err, "commit")
	}
	return &authv1.RemoveApprovedEmailResponse{}, nil
}
