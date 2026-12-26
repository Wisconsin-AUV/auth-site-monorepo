package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1/authv1connect"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

func TestEveryProcedureHasPolicy(t *testing.T) {
	var count int
	protoregistry.GlobalFiles.RangeFilesByPackage("wisconsinauv.auth.v1", func(f protoreflect.FileDescriptor) bool {
		for i := range f.Services().Len() {
			svc := f.Services().Get(i)
			for j := range svc.Methods().Len() {
				count++
				procedure := fmt.Sprintf("/%s/%s", svc.FullName(), svc.Methods().Get(j).Name())
				_, onSignIn := policies[SignInSite][procedure]
				_, onAccount := policies[AccountSite][procedure]
				if !onSignIn && !onAccount {
					t.Errorf("%s has no policy", procedure)
				}
			}
		}
		return true
	})
	if count == 0 {
		t.Fatal("found no procedures")
	}
}

type adminStub struct {
	authv1connect.UnimplementedAdminServiceHandler
}

func (adminStub) ListSettings(context.Context, *authv1.ListSettingsRequest) (*authv1.ListSettingsResponse, error) {
	return &authv1.ListSettingsResponse{}, nil
}

type sessionStub struct {
	authv1connect.UnimplementedSessionServiceHandler
}

func (sessionStub) ListMySessions(context.Context, *authv1.ListMySessionsRequest) (*authv1.ListMySessionsResponse, error) {
	return &authv1.ListMySessionsResponse{}, nil
}

func lookupFrom(sessions map[string]Session) SessionLookup {
	return func(_ context.Context, hash []byte) (Session, error) {
		if string(hash) == string(hashToken("broken-db-case")) {
			return Session{}, errors.New("db down")
		}
		for token, s := range sessions {
			if string(hashToken(token)) == string(hash) {
				return s, nil
			}
		}
		return Session{}, pgx.ErrNoRows
	}
}

func onSite(site Site, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(WithSite(r.Context(), site)))
	})
}

func TestInterceptor(t *testing.T) {
	lookup := lookupFrom(map[string]Session{"user-token": {}, "admin-token": {Admin: true}})
	opts := connect.WithInterceptors(NewInterceptor(lookup, Cookies{}))
	mux := http.NewServeMux()
	mux.Handle(authv1connect.NewAdminServiceHandler(adminStub{}, opts))
	mux.Handle(authv1connect.NewSessionServiceHandler(sessionStub{}, opts))
	srv := httptest.NewServer(onSite(AccountSite, mux))
	defer srv.Close()

	for _, tt := range []struct {
		name  string
		token string
		// Codes from a procedure for any account and one for admins.
		account, admin connect.Code
	}{
		{"no session", "", connect.CodeUnauthenticated, connect.CodeUnauthenticated},
		{"unknown session", "stale", connect.CodeUnauthenticated, connect.CodeUnauthenticated},
		{"user", "user-token", 0, connect.CodePermissionDenied},
		{"admin", "admin-token", 0, 0},
		{"lookup fails", "broken-db-case", connect.CodeInternal, connect.CodeInternal},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sessions := authv1connect.NewSessionServiceClient(srv.Client(), srv.URL, withCookie(tt.token))
			_, err := sessions.ListMySessions(t.Context(), &authv1.ListMySessionsRequest{})
			if tt.account == 0 && err != nil || tt.account != 0 && connect.CodeOf(err) != tt.account {
				t.Errorf("ListMySessions: err = %v, want code %v", err, tt.account)
			}
			settings := authv1connect.NewAdminServiceClient(srv.Client(), srv.URL, withCookie(tt.token))
			_, err = settings.ListSettings(t.Context(), &authv1.ListSettingsRequest{})
			if tt.admin == 0 && err != nil || tt.admin != 0 && connect.CodeOf(err) != tt.admin {
				t.Errorf("ListSettings: err = %v, want code %v", err, tt.admin)
			}
		})
	}
}

// Every procedure a visitor or an ordinary account can call, so opening up
// another one has to be done on purpose.
func TestOnlyThesePoliciesAreBelowAdmin(t *testing.T) {
	want := map[string]bool{
		authv1connect.HealthServiceCheckProcedure:            true,
		authv1connect.AppServiceListMyAppsProcedure:          true,
		authv1connect.InviteServiceCheckInviteProcedure:      true,
		authv1connect.SessionServiceListMySessionsProcedure:  true,
		authv1connect.SessionServiceRevokeMySessionProcedure: true,

		authv1connect.PasskeyServiceStartPasskeySignInProcedure:  true,
		authv1connect.PasskeyServiceFinishPasskeySignInProcedure: true,
		authv1connect.PasskeyServiceStartPasskeySetupProcedure:   true,
		authv1connect.PasskeyServiceFinishPasskeySetupProcedure:  true,
		authv1connect.PasskeyServiceListMyPasskeysProcedure:      true,
		authv1connect.PasskeyServiceRemoveMyPasskeyProcedure:     true,

		authv1connect.PreferenceServiceListMyPreferencesProcedure: true,
		authv1connect.PreferenceServiceSetMyPreferenceProcedure:   true,

		authv1connect.TestAccountServiceListTestRolesProcedure:       true,
		authv1connect.TestAccountServiceSignInAsTestAccountProcedure: true,
	}
	for _, policy := range policies {
		for procedure, need := range policy {
			if strings.HasPrefix(procedure, "/"+authv1connect.AuthServiceName+"/") {
				continue
			}
			if below := need > admin; below != want[procedure] {
				t.Errorf("%s: open to non-admins = %v, want %v", procedure, below, want[procedure])
			}
		}
	}
}

// Whoever gets hold of a session on the sign-in site must not be able to do
// anything as an admin with it, and nobody can start one on the account site.
func TestSitesOnlyServeTheirOwnProcedures(t *testing.T) {
	// Browsers only make a passkey on the site it's for.
	setup := []string{authv1connect.PasskeyServiceStartPasskeySetupProcedure, authv1connect.PasskeyServiceFinishPasskeySetupProcedure}
	for procedure, need := range policies[SignInSite] {
		if need <= signedIn && !slices.Contains(setup, procedure) {
			t.Errorf("%s is on the sign-in site", procedure)
		}
	}
	for _, procedure := range []string{
		authv1connect.AuthServiceLoginProcedure, authv1connect.AuthServiceRegisterProcedure,
		authv1connect.AuthServiceSignInWithCodeProcedure, authv1connect.AuthServiceResetPasswordProcedure,
		authv1connect.PasskeyServiceFinishPasskeySignInProcedure,
	} {
		if _, ok := policies[AccountSite][procedure]; ok {
			t.Errorf("%s is on the account site", procedure)
		}
	}
}

type authStub struct {
	authv1connect.UnimplementedAuthServiceHandler
}

func (authStub) VerifyEmail(context.Context, *authv1.VerifyEmailRequest) (*authv1.VerifyEmailResponse, error) {
	return &authv1.VerifyEmailResponse{}, nil
}

func TestInterceptorRequiresVerifiedEmail(t *testing.T) {
	verified := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	lookup := lookupFrom(map[string]Session{
		"verified":   {Admin: true, User: db.User{EmailVerifiedAt: verified}},
		"unverified": {Admin: true},
	})

	for _, required := range []bool{true, false} {
		mux := http.NewServeMux()
		opts := connect.WithInterceptors(NewInterceptor(lookup, Cookies{}).RequireVerifiedEmail(func() bool { return required }))
		mux.Handle(authv1connect.NewAdminServiceHandler(adminStub{}, opts))
		mux.Handle(authv1connect.NewAuthServiceHandler(authStub{}, opts))
		srv := httptest.NewServer(onSite(AccountSite, mux))

		for _, tt := range []struct {
			token string
			want  connect.Code
		}{
			{"verified", 0},
			{"unverified", connect.CodePermissionDenied},
		} {
			if !required {
				tt.want = 0
			}
			settings := authv1connect.NewAdminServiceClient(srv.Client(), srv.URL, withCookie(tt.token))
			_, err := settings.ListSettings(t.Context(), &authv1.ListSettingsRequest{})
			if tt.want == 0 && err != nil || tt.want != 0 && connect.CodeOf(err) != tt.want {
				t.Errorf("required=%v %s lists settings: err = %v, want code %v", required, tt.token, err, tt.want)
			}
			auth := authv1connect.NewAuthServiceClient(srv.Client(), srv.URL, withCookie(tt.token))
			if _, err := auth.VerifyEmail(t.Context(), &authv1.VerifyEmailRequest{}); err != nil {
				t.Errorf("required=%v %s verifies: %v", required, tt.token, err)
			}
		}
		srv.Close()
	}
}

func withCookie(token string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if token != "" {
				req.Header().Set("Cookie", "id_session="+token)
			}
			return next(ctx, req)
		}
	}))
}
