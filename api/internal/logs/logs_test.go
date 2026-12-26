package logs

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/email"
)

func TestRedact(t *testing.T) {
	tests := []struct {
		key, value, want string
	}{
		{"password", "hunter2", redacted},
		{"invite_token", "abc", redacted},
		{"AUTH_RESEND_API_KEY", "re_123", redacted},
		{"req.Authorization", "Bearer abc", redacted},
		{"err", "connect postgres://auth:hunter2@db:5432/auth failed", "connect postgres://auth:[redacted]@db:5432/auth failed"},
		{"url", "http://s3/f.dump?X-Amz-Credential=AK%2F1&X-Amz-Signature=deadbeef", "http://s3/f.dump?X-Amz-Credential=[redacted]&X-Amz-Signature=[redacted]"},
		{"err", `header "Authorization: Bearer s3cr3t"`, `header "Authorization: Bearer [redacted]"`},
		{"msg", `config {"api_key": "re_123", "team": "x"}`, `config {"api_key": "[redacted]", "team": "x"}`},
		// Logged emails have to stay readable in development.
		{"subject", "123456 is your Wisconsin AUV sign-in code", "123456 is your Wisconsin AUV sign-in code"},
		{"text", "Enter this code in Wisconsin AUV to sign in:\n\n123456", "Enter this code in Wisconsin AUV to sign in:\n\n123456"},
		{"key", "backups/auth.dump", "backups/auth.dump"},
	}
	for _, tt := range tests {
		if got := redactAttr(tt.key, tt.value); got != tt.want {
			t.Errorf("redactAttr(%q, %q) = %q, want %q", tt.key, tt.value, got, tt.want)
		}
	}
}

func TestHandlerRedacts(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(NewHandler(&out)).With("job", 7).WithGroup("req").With("token", "abc")
	log.Info("sign in with token=abc", "err", errors.New("dial postgres://auth:hunter2@db failed"),
		slog.Group("db", "password", "pw", "rows", 3), "header", http.Header{"Authorization": {"Bearer s3cr3t"}})

	var got struct {
		Level, Msg string
		Job        int
		Req        struct {
			Token, Err, Header string
			DB                 struct {
				Password string
				Rows     int
			}
		}
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, out.String())
	}
	if got.Level != "INFO" || got.Job != 7 || got.Req.DB.Rows != 3 || got.Req.Err != "dial postgres://auth:[redacted]@db failed" {
		t.Errorf("log = %s", out.String())
	}
	for _, secret := range []string{"abc", "hunter2", "pw", "s3cr3t"} {
		if strings.Contains(out.String(), secret) {
			t.Errorf("logged %q: %s", secret, out.String())
		}
	}
}

//nolint:gosec // made up, to look for in what is logged
const (
	authCode     = "kq3TzVb0n9mWc2xYfH8sLp4RdJ7uNaGe1oBiQ5tXhZvC6kMrP0wSyDlF"
	opaqueToken  = "Zx81mQpL0aVb7cKd2eJf9gHs4iTu6wYr3nOoAqBvCxD"
	clientSecret = "s8Jd02LmQpXv7RtY1nWkZa"
	codeVerifier = "Vf3mN8qT1xR6yB0cL5wK9jH2gD7sA4pZ"
	jwt          = "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiIxIiwic2lkIjoiMiJ9.c2lnbmF0dXJl"
)

// logged returns what is written for a record, including one the OpenID
// library logs itself.
func logged(t *testing.T, record func()) string {
	t.Helper()
	var out bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(NewHandler(&out)))
	defer slog.SetDefault(previous)
	record()
	if !json.Valid(out.Bytes()) {
		t.Fatalf("not a JSON record: %s", out.String())
	}
	return out.String()
}

func TestNoSecretsInRecords(t *testing.T) {
	basic := base64.StdEncoding.EncodeToString([]byte("krill:" + clientSecret))
	form := "grant_type=authorization_code&code=" + authCode + "&code_verifier=" + codeVerifier + "&client_secret=" + clientSecret
	tokens := &oidc.AccessTokenResponse{AccessToken: opaqueToken, RefreshToken: opaqueToken, IDToken: jwt}
	answer, err := json.Marshal(tokens) //nolint:gosec // made up
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/oauth/token", nil)
	info := func(args ...any) func() { return func() { slog.Info("request", args...) } }

	for name, record := range map[string]func(){
		"query":            info("url", "https://krill.example.com/callback?code="+authCode+"&state=abc"),
		"form":             info("body", form),
		"form in an error": info("err", fmt.Errorf("read form %q: %w", form, errors.New("too long"))),
		"code first":       info("err", "bad form code="+authCode+"&grant_type=authorization_code"),
		"code alone":       info("err", "unknown code="+authCode),
		"JSON":             info("err", fmt.Errorf("oauth2: cannot fetch token: 400 Bad Request\nResponse: %s", answer)),
		"quoted JSON":      info("err", fmt.Errorf("decode %q", answer)),
		"JSON code":        info("body", `{"code":"`+authCode+`","client_secret":"`+clientSecret+`"}`),
		"logout token":     info("body", "logout_token="+opaqueToken),
		"ID token hint":    info("url", "/end_session?id_token_hint="+jwt),
		"bare JWT":         info("err", errors.New("could not verify "+jwt)),
		"JWT in message":   func() { slog.Info("could not verify " + jwt) },
		"struct":           info("response", tokens),
		"form values":      info("form", url.Values{"code": {authCode}, "code_verifier": {codeVerifier}}),
		"basic":            info("header", "Authorization: Basic "+basic),
		"headers": info("header", http.Header{
			"Authorization": {"Basic " + basic},
			"Cookie":        {"__Host-auth_session=" + opaqueToken + "; theme=dark"},
		}),
		"set cookie":     info("err", "bad header Set-Cookie: __Host-id_session="+opaqueToken+"; Path=/"),
		"sign-in cookie": info("err", "bad cookie id_sign_in_K7Q2="+clientSecret+"."+codeVerifier+".Lw"),
		"cookie":         info("sent", &http.Cookie{Name: "__Host-auth_session", Value: opaqueToken}), //nolint:gosec // only logged
		"names": info("code", authCode, "auth_code", authCode, "code_verifier", codeVerifier, "client_secret", clientSecret,
			"access_token", opaqueToken, "refresh_token", opaqueToken, "id_token", jwt, "logout_token", opaqueToken,
			"__Host-id_session", opaqueToken, slog.Group("request", "code", authCode, "basic_authorization", basic)),
		"token error": func() {
			err := oidc.ErrInvalidGrant().WithParent(fmt.Errorf("check token %s for client_secret=%s", jwt, clientSecret))
			op.RequestError(httptest.NewRecorder(), r, err, nil)
		},
		"authorize error": func() {
			op.AuthRequestError(httptest.NewRecorder(), r, nil, errors.New("cannot parse "+form), nil)
		},
	} {
		got := logged(t, record)
		for _, secret := range []string{authCode, opaqueToken, clientSecret, codeVerifier, jwt, basic} {
			if strings.Contains(got, secret) {
				t.Errorf("%s: logged %q: %s", name, secret, got)
			}
		}
	}
}

func TestOrdinaryRecordsStayReadable(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/oauth/token", nil)
	info := func(args ...any) func() { return func() { slog.Info("request", args...) } }

	for _, tt := range []struct {
		record func()
		want   []string
	}{
		{info("status_code", 400, "code", "permission_denied"), []string{`"status_code":400`, `"code":"permission_denied"`}},
		{info("code", "23503"), []string{`"code":"23503"`}},
		{info("body", `{"code":"invalid_argument","message":"bad name"}`), []string{"invalid_argument", "bad name"}},
		{info("err", "rpc error: code=FailedPrecondition desc=no status_code=412"), []string{"code=FailedPrecondition", "status_code=412"}},
		{info("err", "load refresh token: no rows in result set"), []string{"load refresh token: no rows in result set"}},
		{info("err", "check secret: load app: connection refused"), []string{"check secret: load app: connection refused"}},
		{info("err", "exchange code: basic authentication is off"), []string{"exchange code: basic authentication is off"}},
		{info("err", "read cookie: http: named cookie not present"), []string{"named cookie not present"}},
		{
			info("auth_request", &oidc.AuthRequest{ClientID: "krill", RedirectURI: "https://krill.example.com/callback", ResponseType: "code", Scopes: []string{"openid"}}),
			[]string{`"client_id":"krill"`, "https://krill.example.com/callback", `"response_type":"code"`, "openid"},
		},
		{
			func() {
				op.RequestError(httptest.NewRecorder(), r, oidc.ErrInvalidGrant().WithDescription("this refresh token was already used"), nil)
			},
			[]string{`"type":"invalid_grant"`, "this refresh token was already used"},
		},
	} {
		got := logged(t, tt.record)
		if strings.Contains(got, redacted) {
			t.Errorf("redacted: %s", got)
		}
		for _, want := range tt.want {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in %s", want, got)
			}
		}
	}
}

// Without a Resend key, the log is how a developer gets their codes and links.
func TestLoggedEmailsStayReadable(t *testing.T) {
	emails, err := email.Previews(email.Sample{To: "wemby@wisc.edu", Name: "Wemby", Username: "wemby", Team: "Wisconsin AUV", PublicURL: "http://localhost:5173", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	invite, err := email.InviteEmail("flagg@wisc.edu", email.Invite{Inviter: "Wemby", URL: "http://localhost:5173/register?invite=" + opaqueToken})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range append([]email.Message{invite}, messages(emails)...) {
		for key, value := range map[string]string{"subject": m.Subject, "text": m.Text} {
			if got := redactAttr(key, value); got != value {
				t.Errorf("%s was redacted: %s", key, got)
			}
		}
	}
}

func messages(previews []email.Preview) []email.Message {
	out := make([]email.Message, len(previews))
	for i, p := range previews {
		out[i] = p.Message
	}
	return out
}
