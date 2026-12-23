package preference

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

// Service is how people see and change their preferences on our own site.
type Service struct {
	authv1connect.UnimplementedPreferenceServiceHandler
	q *db.Queries
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{q: db.New(pool)} }

// shared is a preference with everything the apps that use it offer.
type shared struct {
	Preference
	apps []db.App
}

// mine returns the theme, then the preferences that at least two of the apps
// someone can use have in common. One that a single app sent isn't shared with
// anything yet, so it's only in that app's own settings.
func (s *Service) mine(ctx context.Context, userID uuid.UUID) ([]*shared, error) {
	rows, err := s.q.ListUserAppPreferences(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list preferences: %w", err)
	}
	out := []*shared{{Preference: Theme}}
	for _, row := range rows {
		p, err := fromRow(row.AppPreference)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(out, func(have *shared) bool { return have.Key == p.Key })
		if i < 0 {
			out = append(out, &shared{Preference: p, apps: []db.App{row.App}})
			continue
		}
		have := out[i]
		have.apps = append(have.apps, row.App)
		for _, c := range p.Choices {
			if !slices.ContainsFunc(have.Choices, func(x Choice) bool { return x.Value == c.Value }) {
				have.Choices = append(have.Choices, c)
			}
		}
	}
	return slices.DeleteFunc(out, func(p *shared) bool { return p.Key != Theme.Key && len(p.apps) < 2 }), nil
}

func (s *Service) ListMyPreferences(ctx context.Context, _ *authv1.ListMyPreferencesRequest) (*authv1.ListMyPreferencesResponse, error) {
	userID := auth.CallerID(ctx)
	list, err := s.mine(ctx, userID)
	if err != nil {
		return nil, rpc.Internal(err, "list preferences")
	}
	values, err := picked(ctx, s.q, userID)
	if err != nil {
		return nil, rpc.Internal(err, "list preferences")
	}
	out := &authv1.ListMyPreferencesResponse{}
	for _, p := range list {
		mine := &authv1.MyPreference{Preference: p.Proto()}
		if value, err := p.spec().Clean(values[p.Key]); err == nil {
			mine.Value = field.Format(value)
		}
		for _, a := range p.apps {
			mine.Apps = append(mine.Apps, auth.AppSummary(a))
		}
		out.Preferences = append(out.Preferences, mine)
	}
	return out, nil
}

func (s *Service) SetMyPreference(ctx context.Context, req *authv1.SetMyPreferenceRequest) (*authv1.SetMyPreferenceResponse, error) {
	userID := auth.CallerID(ctx)
	list, err := s.mine(ctx, userID)
	if err != nil {
		return nil, rpc.Internal(err, "list preferences")
	}
	i := slices.IndexFunc(list, func(p *shared) bool { return p.Key == req.GetKey() })
	if i < 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("preference not found"))
	}
	p := list[i].Preference
	var raw json.RawMessage
	if req.GetValue() != "" {
		if raw, err = p.spec().Parse(req.GetValue()); err != nil {
			return nil, rpc.Invalid("%s %s", p.Label, err)
		}
	}
	if err := save(ctx, s.q, userID, p, raw); err != nil {
		return nil, rpc.Internal(err, "save preference")
	}
	return &authv1.SetMyPreferenceResponse{}, nil
}
