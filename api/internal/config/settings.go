package config

import (
	"fmt"
	"strconv"
)

type Kind int

const (
	KindString Kind = iota
	// KindSecret values are never sent back to the browser.
	KindSecret
	KindBool
	KindInt
	KindChoice
)

type Choice struct {
	Value string
	Label string
}

// Setting describes one AUTH_ environment variable for the admin panel.
type Setting struct {
	Key         string
	Group       string
	Label       string
	Description string
	Kind        Kind
	Choices     []Choice
	Default     string
	// EnvOnly settings are read before the database is reachable or decide
	// how the server is reached, so the admin panel can't change them.
	EnvOnly bool
}

// Settings are listed in the order the admin panel shows them.
var Settings = []Setting{
	{
		Key:         "AUTH_TEAM_NAME",
		Group:       "General",
		Label:       "Team name",
		Description: "Shown on the sign-in page and in emails.",
		Default:     "Wisconsin Autonomous Underwater Vehicles",
	},
	{
		Key:         "AUTH_ALLOW_SIGNUP",
		Group:       "Sign-up",
		Label:       "Open sign-up",
		Description: "Anyone can create an account.",
		Kind:        KindBool,
		Default:     "true",
	},
	{
		Key:   "AUTH_EMAIL_VERIFICATION",
		Group: "Sign-up",
		Label: "Email check",
		Kind:  KindChoice,
		Choices: []Choice{
			{string(VerifyOff), "Any email"},
			{string(VerifyDomain), "Sign-up domain"},
			{string(VerifyCode), "Sign-up domain and emailed code"},
		},
		Default: string(VerifyDomain),
	},
	{
		Key:         "AUTH_SIGNUP_EMAIL_DOMAIN",
		Group:       "Sign-up",
		Label:       "Sign-up domain",
		Description: "Empty allows any domain.",
		Default:     "wisc.edu",
	},
	{
		Key:         "AUTH_RESEND_API_KEY",
		Group:       "Email",
		Label:       "Resend API key",
		Description: "Sends verification, password reset, and sign-in codes.",
		Kind:        KindSecret,
	},
	{
		Key:         "AUTH_EMAIL_FROM",
		Group:       "Email",
		Label:       "From address",
		Description: "At a domain verified in Resend, like Wisconsin AUV <noreply@example.com>.",
	},
	{
		Key:         "AUTH_SLACK_CLIENT_ID",
		Group:       "Slack",
		Label:       "Client ID",
		Description: "Empty turns off Sign in with Slack.",
	},
	{
		Key:   "AUTH_SLACK_CLIENT_SECRET",
		Group: "Slack",
		Label: "Client secret",
		Kind:  KindSecret,
	},
	{
		Key:         "AUTH_SLACK_TEAM_ID",
		Group:       "Slack",
		Label:       "Workspace ID",
		Description: "The only workspace allowed to sign in.",
	},
	{
		Key:         "AUTH_CLIENT_IP_HEADER",
		Group:       "Network",
		Label:       "Client IP header",
		Description: "Trusted for the client's address, like CF-Connecting-IP. Only set it behind that proxy.",
	},
	{
		Key:         "AUTH_BACKUP_SCHEDULE",
		Group:       "Backups",
		Label:       "Daily backup",
		Description: "Back up the database with pg_dump at this hour, in the API's time zone.",
		Kind:        KindChoice,
		Choices:     hourChoices(),
		Default:     HourOff,
	},
	{
		Key:         "AUTH_BACKUP_KEEP",
		Group:       "Backups",
		Label:       "Backups kept",
		Description: "Older scheduled backups are deleted. Backups made by hand are kept.",
		Kind:        KindInt,
		Default:     "7",
	},
	{Key: "AUTH_PUBLIC_URL", Group: "Server", Label: "Sign-in address", Default: "http://localhost:8080", EnvOnly: true},
	{Key: "AUTH_ID_URL", Group: "Server", Label: "Account address", Default: "http://id.localhost:8080", EnvOnly: true},
	{Key: "AUTH_TEST_ACCOUNTS", Group: "Server", Label: "Test accounts", Description: "Sign in as a test account with any role. Only works on localhost.", Kind: KindBool, Default: "false", EnvOnly: true},
	{Key: "AUTH_API_ADDR", Group: "Server", Label: "Listen address", Default: ":8080", EnvOnly: true},
	{Key: "AUTH_DATABASE_URL", Group: "Server", Label: "Database URL", Kind: KindSecret, EnvOnly: true},
	{Key: "AUTH_ENCRYPTION_KEY", Group: "Server", Label: "Encryption key", Kind: KindSecret, EnvOnly: true},
	{Key: "AUTH_WEB_DIR", Group: "Server", Label: "Web app directory", EnvOnly: true},
	{Key: "AUTH_S3_ENDPOINT", Group: "Storage", Label: "Endpoint", Description: "S3-compatible storage for backups. Empty turns backups off.", EnvOnly: true},
	{Key: "AUTH_S3_PUBLIC_ENDPOINT", Group: "Storage", Label: "Public endpoint", EnvOnly: true},
	{Key: "AUTH_S3_BUCKET", Group: "Storage", Label: "Bucket", Default: "auth", EnvOnly: true},
	{Key: "AUTH_S3_ACCESS_KEY", Group: "Storage", Label: "Access key", Kind: KindSecret, EnvOnly: true},
	{Key: "AUTH_S3_SECRET_KEY", Group: "Storage", Label: "Secret key", Kind: KindSecret, EnvOnly: true},
}

// HourOff is the value of an hour setting that never runs its job.
const HourOff = "off"

func hourChoices() []Choice {
	out := []Choice{{HourOff, "Off"}}
	for h := range 24 {
		out = append(out, Choice{strconv.Itoa(h), fmt.Sprintf("%02d:00", h)})
	}
	return out
}

var (
	byKey    = map[string]Setting{}
	defaults = map[string]string{}
)

func init() {
	for _, s := range Settings {
		byKey[s.Key] = s
		defaults[s.Key] = s.Default
	}
}

func Find(key string) (Setting, bool) {
	s, ok := byKey[key]
	return s, ok
}
