package logs

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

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

// Without a Resend key, the log is how a developer gets their codes and links.
func TestLoggedEmailsStayReadable(t *testing.T) {
	emails, err := email.Previews(email.Sample{To: "wemby@wisc.edu", Name: "Wemby", Username: "wemby", Team: "Wisconsin AUV", PublicURL: "http://localhost:5173", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range emails {
		for key, value := range map[string]string{"subject": e.Message.Subject, "text": e.Message.Text} {
			if got := redactAttr(key, value); got != value {
				t.Errorf("%s %s was redacted: %s", e.Name, key, got)
			}
		}
	}
}
