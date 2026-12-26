package config

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if err := os.Setenv("AUTH_ENCRYPTION_KEY", testKey); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

const testKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func TestEncryptionKeyIsRequired(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	for _, key := range []string{"", "short", "c2hvcnQ=", testKey + testKey} {
		t.Setenv("AUTH_ENCRYPTION_KEY", key)
		if _, err := Load(); err == nil {
			t.Errorf("accepted %q", key)
		}
	}
}

func TestPublicURLMustBeHTTPSOffLocalhost(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	for url, ok := range map[string]bool{
		"https://auth.example.com": true,
		"http://localhost:5173":    true,
		"http://auth.example.com":  false,
	} {
		t.Setenv("AUTH_PUBLIC_URL", url)
		scheme, _, _ := strings.Cut(url, ":")
		t.Setenv("AUTH_ID_URL", scheme+"://id.localhost")
		if _, err := Load(); (err == nil) != ok {
			t.Errorf("%s: err = %v", url, err)
		}
	}
}

func TestIDURLNeedsItsOwnHost(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	for _, tt := range []struct {
		public, id string
		ok         bool
	}{
		{"https://auth.example.com", "https://id.example.com/", true},
		{"http://localhost:5173", "http://id.localhost:5173", true},
		{"https://auth.example.com", "http://id.example.com", false},
		{"https://auth.example.com", "http://id.localhost", false},
		{"https://auth.example.com", "https://AUTH.example.com:8443", false},
		{"http://localhost:5173", "http://localhost:5174", false},
		{"https://auth.example.com", "id.example.com", false},
	} {
		t.Setenv("AUTH_PUBLIC_URL", tt.public)
		t.Setenv("AUTH_ID_URL", tt.id)
		if _, err := Load(); (err == nil) != tt.ok {
			t.Errorf("%s and %s: err = %v", tt.public, tt.id, err)
		}
	}
}

// They let anyone in as an admin, so no other address may have them.
func TestTestAccountsNeedLocalhost(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	t.Setenv("AUTH_TEST_ACCOUNTS", "true")
	for _, tt := range []struct {
		public, id string
		ok         bool
	}{
		{"http://localhost:5173", "http://id.localhost:5173", true},
		{"https://auth.wisconsinauv.com", "https://id.wisconsinauv.com", false},
		{"https://auth.localhost", "https://id.wisconsinauv.com", false},
		{"https://auth.wisconsinauv.com", "https://id.localhost", false},
		{"https://localhost.wisconsinauv.com", "https://id.localhost", false},
	} {
		t.Setenv("AUTH_PUBLIC_URL", tt.public)
		t.Setenv("AUTH_ID_URL", tt.id)
		if cfg, err := Load(); (err == nil) != tt.ok || cfg.TestAccounts != tt.ok {
			t.Errorf("%s and %s: test accounts = %v, err = %v", tt.public, tt.id, cfg.TestAccounts, err)
		}
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected error when AUTH_DATABASE_URL is empty")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", cfg.Addr)
	}
}

func TestLoadPublicEndpointFallsBack(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	t.Setenv("AUTH_S3_ENDPOINT", "http://s3:9000")
	t.Setenv("AUTH_S3_PUBLIC_ENDPOINT", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.S3PublicEndpoint != "http://s3:9000" {
		t.Errorf("S3PublicEndpoint = %q, want http://s3:9000", cfg.S3PublicEndpoint)
	}
}

func TestLoadSlackNeedsTeam(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	t.Setenv("AUTH_SLACK_CLIENT_ID", "id")
	t.Setenv("AUTH_SLACK_CLIENT_SECRET", "secret")
	t.Setenv("AUTH_SLACK_TEAM_ID", "")
	if _, err := Load(); err == nil {
		t.Error("expected error when AUTH_SLACK_TEAM_ID is missing")
	}
}

func TestLoadHTTPSNeedsHTTPSBucket(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	t.Setenv("AUTH_PUBLIC_URL", "https://auth.example.com")
	t.Setenv("AUTH_ID_URL", "https://id.example.com")
	if _, err := Load(); err != nil {
		t.Errorf("without a bucket: %v", err)
	}
	t.Setenv("AUTH_S3_ENDPOINT", "http://s3:9000")
	if _, err := Load(); err == nil {
		t.Error("expected error when the app is HTTPS and backup downloads are HTTP")
	}
	t.Setenv("AUTH_S3_PUBLIC_ENDPOINT", "https://s3.auth.example.com")
	if _, err := Load(); err != nil {
		t.Error(err)
	}
}

func TestLoadVerifyNeedsResendOffLocalhost(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	t.Setenv("AUTH_EMAIL_VERIFICATION", "verify")
	t.Setenv("AUTH_RESEND_API_KEY", "")
	t.Setenv("AUTH_PUBLIC_URL", "http://localhost:5173")
	if cfg, err := Load(); err != nil || !cfg.LogEmails {
		t.Errorf("localhost should log emails: %v", err)
	}
	t.Setenv("AUTH_PUBLIC_URL", "https://auth.example.com")
	t.Setenv("AUTH_ID_URL", "https://id.example.com")
	if _, err := Load(); err == nil {
		t.Error("expected error when verifying emails with no way to send them")
	}
	t.Setenv("AUTH_RESEND_API_KEY", "re_key")
	t.Setenv("AUTH_EMAIL_FROM", "Wisconsin AUV <noreply@auth.example.com>")
	if cfg, err := Load(); err != nil || cfg.LogEmails {
		t.Errorf("Resend should send emails: %v", err)
	}
}

func TestLoadBackupSchedule(t *testing.T) {
	t.Setenv("AUTH_DATABASE_URL", "postgres://localhost/auth")
	for value, want := range map[string]int{"": -1, "off": -1, "0": 0, "23": 23} {
		t.Setenv("AUTH_BACKUP_SCHEDULE", value)
		cfg, err := Load()
		if err != nil || cfg.BackupHour != want {
			t.Errorf("AUTH_BACKUP_SCHEDULE=%q: hour %d, %v, want %d", value, cfg.BackupHour, err, want)
		}
	}
	for key, value := range map[string]string{"AUTH_BACKUP_SCHEDULE": "24", "AUTH_BACKUP_KEEP": "0"} {
		t.Run(key+"="+value, func(t *testing.T) {
			t.Setenv(key, value)
			_, err := Load()
			var fe *FieldError
			if !errors.As(err, &fe) || fe.Key != key {
				t.Errorf("err = %v, want one about %s", err, key)
			}
		})
	}
}
