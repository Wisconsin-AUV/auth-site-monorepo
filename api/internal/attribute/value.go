package attribute

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

// Value is what someone has, or will have, for an attribute.
type Value struct {
	Attribute db.Attribute
	// JSON is nil for no value.
	JSON json.RawMessage
}

func (v Value) String() string {
	if v.JSON == nil {
		return ""
	}
	return field.Format(v.JSON)
}

func nullable(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

// ValueProto is a stored value as the admin panel gets it.
func ValueProto(attributeID uuid.UUID, value []byte) *authv1.AttributeValue {
	return &authv1.AttributeValue{AttributeId: attributeID.String(), Value: field.Format(value)}
}

// typed is a value someone wrote for the attribute with an ID or a key.
type typed struct{ id, key, value string }

// Parse checks values from the admin panel. The attributes stay locked until the
// transaction ends, so that they still fit once they're saved.
func Parse(ctx context.Context, q *db.Queries, values []*authv1.AttributeValue) ([]Value, error) {
	in := make([]typed, len(values))
	for i, v := range values {
		in[i] = typed{id: v.GetAttributeId(), value: v.GetValue()}
	}
	return parse(ctx, q, in)
}

// ParseKeys checks values written as key=value, for the command line.
func ParseKeys(ctx context.Context, q *db.Queries, values []string) ([]Value, error) {
	in := make([]typed, len(values))
	for i, v := range values {
		in[i].key, in[i].value, _ = strings.Cut(v, "=")
	}
	return parse(ctx, q, in)
}

func parse(ctx context.Context, q *db.Queries, in []typed) ([]Value, error) {
	if len(in) == 0 {
		return nil, nil
	}
	attributes, err := q.LockAttributes(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "load attributes")
	}
	out := make([]Value, 0, len(attributes))
	for _, t := range in {
		i := slices.IndexFunc(attributes, func(a db.Attribute) bool { return a.ID.String() == t.id || a.Key == t.key })
		if i < 0 {
			if t.key != "" {
				return nil, rpc.Invalid("there's no attribute with the key %q", t.key)
			}
			return nil, rpc.Invalid("that attribute doesn't exist anymore; reload the page")
		}
		a := attributes[i]
		if slices.ContainsFunc(out, func(v Value) bool { return v.Attribute.ID == a.ID }) {
			return nil, rpc.Invalid("%s is set twice", a.Label)
		}
		v := Value{Attribute: a}
		if strings.TrimSpace(t.value) != "" {
			spec := field.Spec{Type: field.Type(a.Type), Choices: a.Choices}
			if v.JSON, err = spec.Parse(t.value); err != nil {
				return nil, rpc.Invalid("%s %s", a.Label, err)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Set gives a new account its first values, and returns them for the audit log.
func Set(ctx context.Context, q *db.Queries, userID uuid.UUID, values []Value) ([]string, error) {
	var set []string
	for _, v := range values {
		if v.JSON == nil {
			continue
		}
		if err := q.SetUserAttribute(ctx, db.SetUserAttributeParams{UserID: userID, AttributeID: v.Attribute.ID, Value: v.JSON}); err != nil {
			return nil, rpc.Internal(err, "save attribute")
		}
		set = append(set, Describe(v))
	}
	return set, nil
}

// Describe writes v for the audit log.
func Describe(v Value) string { return v.Attribute.Label + ": " + v.String() }
