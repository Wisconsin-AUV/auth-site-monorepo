package app

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/access"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/audit"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/auth"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/preference"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/rpc"
)

var errInternal = connect.NewError(connect.CodeFailedPrecondition, errors.New("this site's own app can't be changed"))

type Service struct {
	authv1connect.UnimplementedAppServiceHandler
	pool   *pgxpool.Pool
	q      *db.Queries
	issuer string
}

func NewService(pool *pgxpool.Pool, issuer string) *Service {
	return &Service{pool: pool, q: db.New(pool), issuer: issuer}
}

func nullable(a db.App) pgtype.UUID { return pgtype.UUID{Bytes: a.ID, Valid: true} }

func settingsFrom(s *authv1.AppSettings) (Settings, error) {
	out, err := Settings{
		Name:        s.GetName(),
		URL:         s.GetUrl(),
		Icon:        s.GetIcon(),
		SignInURIs:  s.GetSignInUris(),
		SignOutURIs: s.GetSignOutUris(),
		RequirePKCE: !s.GetAllowWithoutPkce(),

		BackchannelLogoutURI: s.GetBackchannelLogoutUri(),
	}.clean()
	if err != nil {
		return out, rpc.Invalid("%s", err)
	}
	return out, nil
}

func secretProto(row db.ListAppSecretsRow) *authv1.AppSecret {
	return &authv1.AppSecret{Id: row.ID.String(), CreatedAt: timestamppb.New(row.CreatedAt.Time)}
}

func (s *Service) ListMyApps(ctx context.Context, _ *authv1.ListMyAppsRequest) (*authv1.ListMyAppsResponse, error) {
	rows, err := s.q.ListUserAccess(ctx, auth.CallerID(ctx))
	if err != nil {
		return nil, rpc.Internal(err, "list apps")
	}
	roles, err := access.Roles(ctx, s.q)
	if err != nil {
		return nil, err
	}
	out := &authv1.ListMyAppsResponse{}
	for _, r := range rows {
		if !r.App.Internal && r.AppAccess.Allowed {
			out.Apps = append(out.Apps, &authv1.MyApp{
				App:   auth.AppSummary(r.App),
				Roles: access.Proto(r.AppAccess, roles[r.App.ID], nil).GetRoles(),
			})
		}
	}
	return out, nil
}

func (s *Service) ListApps(ctx context.Context, _ *authv1.ListAppsRequest) (*authv1.ListAppsResponse, error) {
	rows, err := s.q.ListApps(ctx)
	if err != nil {
		return nil, rpc.Internal(err, "list apps")
	}
	out := make([]*authv1.AppListing, len(rows))
	for i, r := range rows {
		out[i] = &authv1.AppListing{
			App:       auth.AppSummary(r.App),
			Open:      r.App.Open,
			UserCount: r.UserCount,
			RoleCount: r.RoleCount,
			CreatedAt: timestamppb.New(r.App.CreatedAt.Time),
		}
	}
	return &authv1.ListAppsResponse{Apps: out}, nil
}

func (s *Service) GetApp(ctx context.Context, req *authv1.GetAppRequest) (*authv1.GetAppResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "app")
	if err != nil {
		return nil, err
	}
	row, err := s.q.GetApp(ctx, id)
	if err != nil {
		return nil, rpc.DBError(err, "app")
	}
	a := row.App
	secrets, err := s.q.ListAppSecrets(ctx, id)
	if err != nil {
		return nil, rpc.Internal(err, "list secrets")
	}
	roles, err := s.q.ListAppRoles(ctx, nullable(a))
	if err != nil {
		return nil, rpc.Internal(err, "list roles")
	}
	groups, err := s.q.ListGroupAccess(ctx, db.ListGroupAccessParams{AppID: nullable(a)})
	if err != nil {
		return nil, rpc.Internal(err, "list groups")
	}
	preferences, err := preference.List(ctx, s.q, id)
	if err != nil {
		return nil, rpc.Internal(err, "list preferences")
	}

	out := &authv1.GetAppResponse{
		App: auth.AppSummary(a),
		Settings: &authv1.AppSettings{
			Name:             a.Name,
			Url:              a.Url,
			Icon:             a.Icon,
			SignInUris:       row.SignInUris,
			SignOutUris:      row.SignOutUris,
			AllowWithoutPkce: !a.RequirePkce,

			BackchannelLogoutUri: a.BackchannelLogoutUri,
		},
		Issuer:         s.issuer,
		Open:           a.Open,
		DefaultRoleKey: a.DefaultRole.String,
	}
	if a.RolesSentAt.Valid {
		out.RolesSentAt = timestamppb.New(a.RolesSentAt.Time)
	}
	for _, row := range secrets {
		out.Secrets = append(out.Secrets, secretProto(row))
	}
	byKey := map[string]*authv1.Role{}
	for _, r := range roles {
		byKey[r.Key] = access.RoleProto(r)
		out.Roles = append(out.Roles, byKey[r.Key])
	}
	for _, g := range groups {
		out.Groups = append(out.Groups, &authv1.AppGroup{
			Group:       &authv1.Group{Id: g.AppGroupAccess.GroupID.String(), Name: g.GroupName},
			MemberCount: g.MemberCount,
			Role:        byKey[g.AppGroupAccess.Role.String],
		})
	}
	for _, p := range preferences {
		out.Preferences = append(out.Preferences, p.Proto())
	}
	return out, nil
}

func (s *Service) CreateApp(ctx context.Context, req *authv1.CreateAppRequest) (*authv1.CreateAppResponse, error) {
	settings, err := settingsFrom(req.GetSettings())
	if err != nil {
		return nil, err
	}
	a, secret, err := Create(ctx, s.pool, settings, false)
	if err != nil {
		return nil, rpc.Internal(err, "create app")
	}
	return &authv1.CreateAppResponse{App: auth.AppSummary(a), Issuer: s.issuer, ClientSecret: secret}, nil
}

func (s *Service) UpdateApp(ctx context.Context, req *authv1.UpdateAppRequest) (*authv1.UpdateAppResponse, error) {
	settings, err := settingsFrom(req.GetSettings())
	if err != nil {
		return nil, err
	}
	err = s.change(ctx, req.GetId(), func(q *db.Queries, a db.App) error {
		before, err := q.GetApp(ctx, a.ID)
		if err != nil {
			return rpc.Internal(err, "load app")
		}
		details := map[string]any{}
		if a.Name != settings.Name {
			details["name"] = a.Name + " → " + settings.Name
		}
		if a.Url != settings.URL {
			details["url"] = settings.URL
		}
		if a.Icon != settings.Icon {
			details["icon"] = true
		}
		if a.RequirePkce != settings.RequirePKCE {
			details["pkce"] = settings.RequirePKCE
		}
		// Sorted here, since the database may order text another way.
		if !slices.Equal(slices.Sorted(slices.Values(before.SignInUris)), settings.SignInURIs) {
			details["redirect_uris"] = settings.SignInURIs
		}
		if !slices.Equal(slices.Sorted(slices.Values(before.SignOutUris)), settings.SignOutURIs) {
			details["sign_out_uris"] = settings.SignOutURIs
		}
		if a.BackchannelLogoutUri != settings.BackchannelLogoutURI {
			details["backchannel_logout_uri"] = settings.BackchannelLogoutURI
		}
		if len(details) == 0 {
			return nil
		}
		a, err = q.UpdateApp(ctx, db.UpdateAppParams{
			ID: a.ID, Name: settings.Name, Url: settings.URL, Icon: settings.Icon, RequirePkce: settings.RequirePKCE,
			BackchannelLogoutUri: settings.BackchannelLogoutURI,
		})
		if err != nil {
			return rpc.Internal(err, "update app")
		}
		if err := saveURIs(ctx, q, a, settings); err != nil {
			return rpc.Internal(err, "update app")
		}
		return recorded(record(ctx, q, audit.AppUpdate, a, details))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.UpdateAppResponse{}, nil
}

func (s *Service) DeleteApp(ctx context.Context, req *authv1.DeleteAppRequest) (*authv1.DeleteAppResponse, error) {
	err := s.change(ctx, req.GetId(), func(q *db.Queries, a db.App) error {
		if err := q.DeleteApp(ctx, a.ID); err != nil {
			return rpc.Internal(err, "delete app")
		}
		return recorded(record(ctx, q, audit.AppDelete, a, nil))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.DeleteAppResponse{}, nil
}

func describeOpen(open bool, role string) string {
	switch {
	case !open:
		return "only some people"
	case role == "":
		return "everyone"
	}
	return "everyone as " + role
}

func (s *Service) SetAppOpen(ctx context.Context, req *authv1.SetAppOpenRequest) (*authv1.SetAppOpenResponse, error) {
	open, role := req.GetOpen(), req.GetDefaultRoleKey()
	if !open {
		role = ""
	}
	err := s.change(ctx, req.GetId(), func(q *db.Queries, a db.App) error {
		if a.Open == open && a.DefaultRole.String == role {
			return nil
		}
		if role != "" {
			roles, err := q.ListAppRoles(ctx, nullable(a))
			if err != nil {
				return rpc.Internal(err, "list roles")
			}
			if err := access.CheckRole(roles, role, a.DefaultRole.String); err != nil {
				return err
			}
		}
		if err := q.SetAppOpen(ctx, db.SetAppOpenParams{
			ID: a.ID, Open: open, DefaultRole: pgtype.Text{String: role, Valid: role != ""},
		}); err != nil {
			return rpc.Internal(err, "update app")
		}
		if err := access.EndLost(ctx, q); err != nil {
			return err
		}
		return recorded(record(ctx, q, audit.AppOpen, a,
			audit.Change(describeOpen(a.Open, a.DefaultRole.String), describeOpen(open, role))))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SetAppOpenResponse{}, nil
}

func (s *Service) SetAppRoles(ctx context.Context, req *authv1.SetAppRolesRequest) (*authv1.SetAppRolesResponse, error) {
	specs := make([]RoleSpec, len(req.GetRoles()))
	for i, r := range req.GetRoles() {
		specs[i] = RoleSpec{Key: r.GetKey(), Label: r.GetLabel(), Permissions: r.GetPermissions()}
	}
	roles, err := cleanRoles(specs)
	if err != nil {
		return nil, rpc.Invalid("%s", err)
	}
	err = s.change(ctx, req.GetId(), func(q *db.Queries, a db.App) error {
		if a.RolesSentAt.Valid {
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("this app sends its own roles, so change them there"))
		}
		return recorded(setRoles(ctx, q, a, roles, ""))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.SetAppRolesResponse{}, nil
}

func (s *Service) CreateAppSecret(ctx context.Context, req *authv1.CreateAppSecretRequest) (*authv1.CreateAppSecretResponse, error) {
	out := &authv1.CreateAppSecretResponse{}
	err := s.change(ctx, req.GetAppId(), func(q *db.Queries, a db.App) error {
		have, err := q.ListAppSecrets(ctx, a.ID)
		if err != nil {
			return rpc.Internal(err, "list secrets")
		}
		if len(have) >= maxSecrets {
			return connect.NewError(connect.CodeFailedPrecondition,
				fmt.Errorf("an app can have %d secrets at once; delete one first", maxSecrets))
		}
		secret, row, err := addSecret(ctx, q, a.ID)
		if err != nil {
			return rpc.Internal(err, "add secret")
		}
		out.ClientSecret, out.Secret = secret, secretProto(db.ListAppSecretsRow(row))
		return recorded(record(ctx, q, audit.AppSecretAdd, a, nil))
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) DeleteAppSecret(ctx context.Context, req *authv1.DeleteAppSecretRequest) (*authv1.DeleteAppSecretResponse, error) {
	id, err := rpc.ParseID(req.GetId(), "secret")
	if err != nil {
		return nil, err
	}
	err = s.change(ctx, req.GetAppId(), func(q *db.Queries, a db.App) error {
		have, err := q.ListAppSecrets(ctx, a.ID)
		if err != nil {
			return rpc.Internal(err, "list secrets")
		}
		i := slices.IndexFunc(have, func(row db.ListAppSecretsRow) bool { return row.ID == id })
		switch {
		case i < 0:
			return connect.NewError(connect.CodeNotFound, errors.New("secret not found"))
		case len(have) == 1:
			return connect.NewError(connect.CodeFailedPrecondition,
				errors.New("this is the app's only secret; make a new one first"))
		}
		if _, err := q.DeleteAppSecret(ctx, db.DeleteAppSecretParams{AppID: a.ID, ID: id}); err != nil {
			return rpc.Internal(err, "delete secret")
		}
		return recorded(record(ctx, q, audit.AppSecretRemove, a,
			map[string]any{"made": have[i].CreatedAt.Time.UTC().Format("2006-01-02")}))
	})
	if err != nil {
		return nil, err
	}
	return &authv1.DeleteAppSecretResponse{}, nil
}

func recorded(err error) error {
	if err != nil {
		return rpc.Internal(err, "save")
	}
	return nil
}

// change runs fn in a transaction with the app locked. This site's own app is
// set up by the server, and changing it could lock every admin out.
func (s *Service) change(ctx context.Context, rawID string, fn func(q *db.Queries, a db.App) error) error {
	id, err := rpc.ParseID(rawID, "app")
	if err != nil {
		return err
	}
	return rpc.InTx(ctx, s.pool, func(q *db.Queries) error {
		a, err := q.LockApp(ctx, id)
		if err != nil {
			return rpc.DBError(err, "app")
		}
		if a.Internal {
			return errInternal
		}
		return fn(q, a)
	})
}
