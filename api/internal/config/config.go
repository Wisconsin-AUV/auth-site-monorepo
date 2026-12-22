package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

// EmailVerification is how much sign-up trusts the email an account gives.
type EmailVerification string

const (
	// VerifyOff accepts any email.
	VerifyOff EmailVerification = "off"
	// VerifyDomain requires an email at SignupEmailDomain.
	VerifyDomain EmailVerification = "domain"
	// VerifyCode also requires entering a code sent to the email.
	VerifyCode EmailVerification = "verify"
)

type Config struct {
	Addr        string
	DatabaseURL string
	// EncryptionKey protects signing keys in the database and the access tokens
	// apps hold.
	EncryptionKey []byte
	// S3Endpoint is where backups are kept. Empty turns them off.
	S3Endpoint string
	// S3PublicEndpoint is the address browsers use for presigned URLs.
	S3PublicEndpoint string
	S3Bucket         string
	S3AccessKey      string
	S3SecretKey      string
	// WebDir holds the built web app. Empty means the API serves only RPCs,
	// which is the case in development where Vite serves the app.
	WebDir string
	// PublicURL is where people sign in, and the OpenID issuer that connected
	// apps save, so changing it breaks their sign-in. Cookies are marked Secure
	// when it is HTTPS.
	PublicURL string
	// IDURL is where everyone's account and the admin panel are.
	IDURL string
	// TestAccounts lets anyone who can reach the sign-in page sign in as a
	// made-up person with any role, including an admin.
	TestAccounts bool
	// AllowSignup lets anyone register.
	AllowSignup bool
	// SignupEmailDomain limits password sign-up to emails at this domain.
	// Empty allows any email.
	SignupEmailDomain string
	EmailVerification EmailVerification
	// Emails go through Resend when ResendAPIKey is set. Without it, a local
	// instance logs them instead, and anything else sends none.
	ResendAPIKey string
	EmailFrom    string
	LogEmails    bool
	TeamName     string
	// Slack sign-in is enabled when SlackClientID is set.
	SlackClientID     string
	SlackClientSecret string
	SlackTeamID       string
	// ClientIPHeader is trusted for the client's address when set. Only set it
	// when every request comes through the proxy that writes it.
	ClientIPHeader string
	// BackupHour is the hour of the day scheduled backups run, or -1 when
	// they're off. BackupKeep is how many scheduled backups are kept.
	BackupHour int
	BackupKeep int
}

// Lookup returns a setting's raw value, or false when nothing sets it and
// its default applies.
type Lookup func(key string) (string, bool)

// Env looks settings up in the environment. An empty variable counts as
// unset, because Compose and .env files pass every variable they list
// whether or not it has a value.
func Env(key string) (string, bool) {
	v := os.Getenv(key)
	return v, v != ""
}

// FieldError is a setting with a value that can't be used.
type FieldError struct {
	Key     string
	Message string
}

func (e *FieldError) Error() string {
	return e.Key + ": " + e.Message
}

func invalid(key, format string, args ...any) *FieldError {
	return &FieldError{Key: key, Message: fmt.Sprintf(format, args...)}
}

// PublicURL is on its own for commands, which don't need the rest to be set.
func PublicURL(lookup Lookup) string {
	p := parser{lookup: lookup}
	return strings.TrimRight(p.str("AUTH_PUBLIC_URL"), "/")
}

func Load() (Config, error) {
	return Parse(Env)
}

// Parse builds the config from lookup, falling back to each setting's
// default, and checks that the settings work together. lost are secrets that
// were set but can't be read anymore. What needs one is off until it's set
// again, so that the server still starts.
func Parse(lookup Lookup, lost ...string) (Config, error) {
	p := parser{lookup: lookup}
	cfg := Config{
		Addr:              p.str("AUTH_API_ADDR"),
		DatabaseURL:       p.str("AUTH_DATABASE_URL"),
		EncryptionKey:     p.key("AUTH_ENCRYPTION_KEY"),
		S3Endpoint:        p.str("AUTH_S3_ENDPOINT"),
		S3PublicEndpoint:  p.str("AUTH_S3_PUBLIC_ENDPOINT"),
		S3Bucket:          p.str("AUTH_S3_BUCKET"),
		S3AccessKey:       p.str("AUTH_S3_ACCESS_KEY"),
		S3SecretKey:       p.str("AUTH_S3_SECRET_KEY"),
		WebDir:            p.str("AUTH_WEB_DIR"),
		PublicURL:         PublicURL(lookup),
		IDURL:             strings.TrimRight(p.str("AUTH_ID_URL"), "/"),
		TestAccounts:      p.bool("AUTH_TEST_ACCOUNTS"),
		TeamName:          p.str("AUTH_TEAM_NAME"),
		AllowSignup:       p.bool("AUTH_ALLOW_SIGNUP"),
		SignupEmailDomain: strings.ToLower(p.str("AUTH_SIGNUP_EMAIL_DOMAIN")),
		EmailVerification: EmailVerification(p.choice("AUTH_EMAIL_VERIFICATION")),
		ResendAPIKey:      p.str("AUTH_RESEND_API_KEY"),
		EmailFrom:         p.str("AUTH_EMAIL_FROM"),
		SlackClientID:     p.str("AUTH_SLACK_CLIENT_ID"),
		SlackClientSecret: p.str("AUTH_SLACK_CLIENT_SECRET"),
		SlackTeamID:       p.str("AUTH_SLACK_TEAM_ID"),
		ClientIPHeader:    p.str("AUTH_CLIENT_IP_HEADER"),
		BackupHour:        p.hour("AUTH_BACKUP_SCHEDULE"),
		BackupKeep:        p.int("AUTH_BACKUP_KEEP"),
	}
	if p.err != nil {
		return Config{}, p.err
	}
	if cfg.TeamName == "" {
		cfg.TeamName = defaults["AUTH_TEAM_NAME"]
	}
	if cfg.S3PublicEndpoint == "" {
		cfg.S3PublicEndpoint = cfg.S3Endpoint
	}
	cfg.LogEmails = cfg.ResendAPIKey == "" && IsLocal(cfg.PublicURL)
	if cfg.SlackClientSecret == "" && slices.Contains(lost, "AUTH_SLACK_CLIENT_SECRET") {
		cfg.SlackClientID = ""
	}
	if err := cfg.validate(slices.Contains(lost, "AUTH_RESEND_API_KEY")); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// validate lets codes be required without a way to send them if lostEmail is
// set. Nobody new can verify an email then, but turning codes off would let
// people in without.
func (c Config) validate(lostEmail bool) error {
	if c.DatabaseURL == "" {
		return invalid("AUTH_DATABASE_URL", "is required")
	}
	if !strings.HasPrefix(c.PublicURL, "https://") && !IsLocal(c.PublicURL) {
		return invalid("AUTH_PUBLIC_URL", "must be HTTPS except on localhost")
	}
	if err := c.validateIDURL(); err != nil {
		return err
	}
	if c.TestAccounts && (!IsLocal(c.PublicURL) || !IsLocal(c.IDURL)) {
		return invalid("AUTH_TEST_ACCOUNTS", "only works on localhost, because it lets anyone sign in as an admin")
	}
	if c.S3Endpoint != "" && strings.HasPrefix(c.PublicURL, "https://") && !strings.HasPrefix(c.S3PublicEndpoint, "https://") {
		return invalid("AUTH_S3_PUBLIC_ENDPOINT", "must be HTTPS when AUTH_PUBLIC_URL is")
	}
	if c.SlackClientID != "" {
		if c.SlackClientSecret == "" {
			return invalid("AUTH_SLACK_CLIENT_SECRET", "is required with a Slack client ID")
		}
		if c.SlackTeamID == "" {
			return invalid("AUTH_SLACK_TEAM_ID", "is required with a Slack client ID")
		}
	}
	if c.ResendAPIKey != "" && c.EmailFrom == "" {
		return invalid("AUTH_EMAIL_FROM", "is required with a Resend API key")
	}
	if c.EmailVerification == VerifyCode && !c.CanEmail() && !lostEmail {
		return invalid("AUTH_RESEND_API_KEY", "is required to send verification codes")
	}
	if c.BackupKeep < 1 {
		return invalid("AUTH_BACKUP_KEEP", "must be at least 1")
	}
	return nil
}

func (c Config) validateIDURL() error {
	if !strings.HasPrefix(c.IDURL, "https://") && !IsLocal(c.IDURL) {
		return invalid("AUTH_ID_URL", "must be HTTPS except on localhost")
	}
	id, err := url.Parse(c.IDURL)
	if err != nil {
		return invalid("AUTH_ID_URL", "is not an address")
	}
	public, err := url.Parse(c.PublicURL)
	if err != nil {
		return invalid("AUTH_PUBLIC_URL", "is not an address")
	}
	if id.Scheme != public.Scheme {
		return invalid("AUTH_ID_URL", "must be HTTPS if AUTH_PUBLIC_URL is, and HTTP if not")
	}
	// Another port isn't enough, since browsers share cookies between ports.
	if strings.EqualFold(id.Hostname(), public.Hostname()) {
		return invalid("AUTH_ID_URL", "must have a different host than AUTH_PUBLIC_URL")
	}
	return nil
}

// CanEmail reports whether the API can send email, for real or to its log.
func (c Config) CanEmail() bool {
	return c.ResendAPIKey != "" || c.LogEmails
}

// IsLocal reports whether a URL points at the machine it is opened on.
func IsLocal(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	switch host := u.Hostname(); host {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return strings.HasSuffix(host, ".localhost")
	}
}

// parser keeps the first error so Parse reads as a list of fields.
type parser struct {
	lookup Lookup
	err    error
}

func (p *parser) raw(key string) string {
	if _, ok := byKey[key]; !ok {
		panic("config: " + key + " is not a setting")
	}
	if v, ok := p.lookup(key); ok {
		return strings.TrimSpace(v)
	}
	return defaults[key]
}

func (p *parser) fail(err *FieldError) {
	if p.err == nil {
		p.err = err
	}
}

func (p *parser) str(key string) string {
	return p.raw(key)
}

func (p *parser) key(key string) []byte {
	b, err := base64.StdEncoding.DecodeString(p.raw(key))
	if err != nil || len(b) != 32 {
		p.fail(invalid(key, "must be 32 random bytes in base64; make one with `openssl rand -base64 32`"))
	}
	return b
}

// EncryptionKey is AUTH_ENCRYPTION_KEY alone, which is needed to read the
// settings that the rest are parsed from.
func EncryptionKey(lookup Lookup) ([]byte, error) {
	p := parser{lookup: lookup}
	return p.key("AUTH_ENCRYPTION_KEY"), p.err
}

func (p *parser) bool(key string) bool {
	v, err := strconv.ParseBool(p.raw(key))
	if err != nil {
		p.fail(invalid(key, "must be true or false"))
	}
	return v
}

func (p *parser) int(key string) int {
	v, err := strconv.Atoi(p.raw(key))
	if err != nil {
		p.fail(invalid(key, "must be a whole number"))
	}
	return v
}

// hour reads a choice from hourChoices, with -1 for off.
func (p *parser) hour(key string) int {
	v := p.choice(key)
	if v == HourOff {
		return -1
	}
	h, _ := strconv.Atoi(v)
	return h
}

func (p *parser) choice(key string) string {
	v := strings.ToLower(p.raw(key))
	choices := byKey[key].Choices
	values := make([]string, len(choices))
	for i, c := range choices {
		if v == c.Value {
			return v
		}
		values[i] = c.Value
	}
	p.fail(invalid(key, "must be %s", orList(values)))
	return v
}

func orList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " or " + items[1]
	}
	return strings.Join(items[:len(items)-1], ", ") + ", or " + items[len(items)-1]
}
