// Package attribute keeps track of what admins want to know about people, such
// as a graduation year. Each team makes up its own attributes.
package attribute

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

const (
	maxAttributes  = 50
	maxLabel       = 60
	maxDescription = 200
	maxChoices     = 100
	maxChoice      = 100
)

type Service struct {
	authv1connect.UnimplementedAttributeServiceHandler
	pool *pgxpool.Pool
	q    *db.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, q: db.New(pool)}
}

var types = map[authv1.FieldType]field.Type{
	authv1.FieldType_FIELD_TYPE_TEXT:    field.Text,
	authv1.FieldType_FIELD_TYPE_NUMBER:  field.Number,
	authv1.FieldType_FIELD_TYPE_BOOLEAN: field.Boolean,
	authv1.FieldType_FIELD_TYPE_CHOICE:  field.Choice,
	authv1.FieldType_FIELD_TYPE_DATE:    field.Date,
}

func toProto(a db.Attribute, users int32) *authv1.Attribute {
	out := &authv1.Attribute{
		Id:          a.ID.String(),
		Key:         a.Key,
		Label:       a.Label,
		Description: a.Description,
		Choices:     a.Choices,
		Shared:      a.Shared,
		UserCount:   users,
	}
	for proto, t := range types {
		if string(t) == a.Type {
			out.Type = proto
		}
	}
	return out
}

func cleanText(label, description string) (string, string, error) {
	label, description = strings.TrimSpace(label), strings.TrimSpace(description)
	if label == "" || utf8.RuneCountInString(label) > maxLabel {
		return "", "", rpc.Invalid("name must be 1 to %d characters", maxLabel)
	}
	if utf8.RuneCountInString(description) > maxDescription {
		return "", "", rpc.Invalid("description must be at most %d characters", maxDescription)
	}
	return label, description, nil
}

func cleanChoices(t field.Type, choices []string) ([]string, error) {
	out := []string{}
	if t != field.Choice {
		return out, nil
	}
	for _, c := range choices {
		c = strings.TrimSpace(c)
		switch {
		case c == "":
			continue
		case utf8.RuneCountInString(c) > maxChoice:
			return nil, rpc.Invalid("a choice must be at most %d characters", maxChoice)
		case slices.Contains(out, c):
			return nil, rpc.Invalid("the choice %q is listed twice", c)
		}
		out = append(out, c)
	}
	if len(out) == 0 || len(out) > maxChoices {
		return nil, rpc.Invalid("list from 1 to %d choices", maxChoices)
	}
	return out, nil
}

func saveError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.ConstraintName {
		case "attributes_label_key":
			return connect.NewError(connect.CodeAlreadyExists, errors.New("another attribute has that name"))
		case "attributes_key_key":
			return connect.NewError(connect.CodeAlreadyExists, errors.New("another attribute has that key"))
		}
	}
	return rpc.Internal(err, "save attribute")
}

func record(ctx context.Context, q *db.Queries, action string, a db.Attribute, details any) error {
	err := audit.Record(ctx, q, audit.Entry{
		Action:     action,
		TargetType: audit.TargetAttribute,
		TargetID:   a.ID.String(),
		TargetName: a.Label,
		Details:    details,
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

func (s *Service) ListAttributes(ctx context.Context, _ *authv1.ListAttributesRequest) (*authv1.ListAttributesResponse, error) {
	rows, err := s.q.ListAttributes(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list attributes")
	}
	out := make([]*authv1.Attribute, len(rows))
	for i, r := range rows {
		out[i] = toProto(r.Attribute, r.UserCount)
	}
	return &authv1.ListAttributesResponse{Attributes: out}, nil
}

func (s *Service) CreateAttribute(ctx context.Context, req *authv1.CreateAttributeRequest) (*authv1.CreateAttributeResponse, error) {
	label, description, err := cleanText(req.GetLabel(), req.GetDescription())
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(req.GetKey())
	if !field.Key.MatchString(key) {
		return nil, rpc.Invalid("%q can't be a key: %s", key, field.KeyRule)
	}
	t, ok := types[req.GetType()]
	if !ok {
		return nil, rpc.Invalid("pick a type")
	}
	choices, err := cleanChoices(t, req.GetChoices())
	if err != nil {
		return nil, err
	}
	var out *authv1.Attribute
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		have, err := q.ListAttributes(ctx)
		if err != nil {
			return rpc.Internal(err, "list attributes")
		}
		if len(have) >= maxAttributes {
			return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("there can be at most %d attributes", maxAttributes))
		}
		a, err := q.CreateAttribute(ctx, db.CreateAttributeParams{
			Key: key, Label: label, Description: description, Type: string(t), Choices: choices, Shared: req.GetShared(),
		})
		if err != nil {
			return saveError(err)
		}
		out = toProto(a, 0)
		return record(ctx, q, audit.AttributeCreate, a, map[string]any{"key": key, "type": t, "shared with apps": a.Shared})
	})
	if err != nil {
		return nil, err
	}
	return &authv1.CreateAttributeResponse{Attribute: out}, nil
}

func (s *Service) UpdateAttribute(ctx context.Context, req *authv1.UpdateAttributeRequest) (*authv1.UpdateAttributeResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "attribute")
	if err != nil {
		return nil, err
	}
	label, description, err := cleanText(req.GetLabel(), req.GetDescription())
	if err != nil {
		return nil, err
	}
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		before, err := q.LockAttribute(ctx, id)
		if err != nil {
			return rpc.DBError(err, "attribute")
		}
		choices, err := cleanChoices(field.Type(before.Type), req.GetChoices())
		if err != nil {
			return err
		}
		if err := checkRemoved(ctx, q, before, choices); err != nil {
			return err
		}
		a, err := q.UpdateAttribute(ctx, db.UpdateAttributeParams{
			ID: id, Label: label, Description: description, Choices: choices, Shared: req.GetShared(),
		})
		if err != nil {
			return saveError(err)
		}
		details := map[string]any{}
		if before.Label != a.Label {
			details["name"] = before.Label + " → " + a.Label
		}
		if before.Description != a.Description {
			details["description"] = a.Description
		}
		if !slices.Equal(before.Choices, a.Choices) {
			details["choices"] = a.Choices
		}
		if before.Shared != a.Shared {
			details["shared with apps"] = a.Shared
		}
		if len(details) == 0 {
			return nil
		}
		return record(ctx, q, audit.AttributeUpdate, a, details)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.UpdateAttributeResponse{}, nil
}

// checkRemoved refuses to leave someone with a choice that isn't one anymore.
func checkRemoved(ctx context.Context, q *db.Queries, a db.Attribute, choices []string) error {
	used, err := q.ListUsedChoices(ctx, a.ID)
	if err != nil {
		return rpc.Internal(err, "list used choices")
	}
	for _, c := range used {
		if slices.Contains(a.Choices, c) && !slices.Contains(choices, c) {
			return connect.NewError(connect.CodeFailedPrecondition,
				fmt.Errorf("%q can't be removed while a person, an open invite, or an approved email has it", c))
		}
	}
	return nil
}

func (s *Service) DeleteAttribute(ctx context.Context, req *authv1.DeleteAttributeRequest) (*authv1.DeleteAttributeResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "attribute")
	if err != nil {
		return nil, err
	}
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := q.LockAttribute(ctx, id)
		if err != nil {
			return rpc.DBError(err, "attribute")
		}
		if err := q.DeleteAttribute(ctx, id); err != nil {
			return rpc.Internal(err, "delete attribute")
		}
		return record(ctx, q, audit.AttributeDelete, a, nil)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.DeleteAttributeResponse{}, nil
}

func (s *Service) SetUserAttributes(ctx context.Context, req *authv1.SetUserAttributesRequest) (*authv1.SetUserAttributesResponse, error) {
	id, err := rpc.ParseID(req.GetUserId(), "user")
	if err != nil {
		return nil, err
	}
	err = rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		u, err := q.LockUser(ctx, id)
		if err != nil {
			return rpc.DBError(err, "user")
		}
		values, err := Parse(ctx, q, req.GetValues())
		if err != nil {
			return err
		}
		return set(ctx, q, u, values)
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SetUserAttributesResponse{}, nil
}

// set saves values for u, who must be locked.
func set(ctx context.Context, q *db.Queries, u db.User, values []Value) error {
	have, err := q.ListUserAttributes(ctx, nullable(u.ID))
	if err != nil {
		return rpc.Internal(err, "list attributes")
	}
	before := map[uuid.UUID]string{}
	for _, v := range have {
		before[v.AttributeID] = field.Format(v.Value)
	}
	details := map[string]any{}
	for _, v := range values {
		from, to := before[v.Attribute.ID], v.String()
		if from == to {
			continue
		}
		if to == "" {
			err = q.ClearUserAttribute(ctx, db.ClearUserAttributeParams{UserID: u.ID, AttributeID: v.Attribute.ID})
		} else {
			err = q.SetUserAttribute(ctx, db.SetUserAttributeParams{UserID: u.ID, AttributeID: v.Attribute.ID, Value: v.JSON})
		}
		if err != nil {
			return rpc.Internal(err, "save attribute")
		}
		details[v.Attribute.Label] = shown(from) + " → " + shown(to)
	}
	if len(details) == 0 {
		return nil
	}
	err = audit.Record(ctx, q, audit.Entry{
		Action:     audit.UserAttributes,
		TargetType: audit.TargetUser,
		TargetID:   u.ID.String(),
		TargetName: u.Name,
		Details:    details,
	})
	if err != nil {
		return rpc.Internal(err, "record audit entry")
	}
	return nil
}

func shown(value string) string {
	if value == "" {
		return "—"
	}
	return value
}
