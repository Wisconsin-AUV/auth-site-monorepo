package logs

import (
	"encoding/base64"
	"regexp"
	"strings"
)

const redacted = "[redacted]"

// secretKey matches attribute names whose values are secrets whatever they
// look like.
var secretKey = regexp.MustCompile(`(?i)(passw(or)?d|secret|token|api_?key|access_?key|private_?key|authorization|auth_?code|verifier|assertion|jwt|cookie|(^|[.-])(auth|id)_session|credential|database_?url|dsn)`)

// secretNames are the parameters and fields whose values are secrets.
//
//nolint:gosec // a pattern, not a secret
const secretNames = `(?:passw(?:or)?d|secret|token(?:_hint)?|api_?key|verifier|assertion)`

// secretText matches secrets inside any text, with the parts to keep around
// them in the first and second groups.
var secretText = []*regexp.Regexp{
	// A password in a URL, like postgres://auth:hunter2@db.
	regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://[^\s:/@]+:)[^\s@/]+(@)`),
	regexp.MustCompile(`(?i)(bearer\s+)[a-z0-9._~+/=-]+`),
	// A JSON Web Token, signed or encrypted.
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]*){2,4}`),
	// Presigned URLs work for anyone who has them until they expire.
	regexp.MustCompile(`(?i)(X-Amz-(?:Signature|Credential|Security-Token)=)[^&\s"']+`),
	// Query strings and forms (name=x), JSON ("name": "x"), and printed
	// structs and maps (Name:x).
	regexp.MustCompile(`(?i)(` + secretNames + `(?:\\*["'])?(?:\s*=\s*\\*["']?|\s*:\s*\[?\s*\\*["']|:\[?))[^\s&"',}]+`),
	// An authorization code in a query string or a form.
	regexp.MustCompile(`((?:^|[?&#])code=)[^&#\s"']+`),
	regexp.MustCompile(`(\bcode=)[^&#\s"']+(&)`),
	// Our session cookies, and the ones that carry a sign-in through another
	// site.
	regexp.MustCompile(`((?:auth_session|id_session|id_sign_in_[A-Za-z0-9]*|auth_slack_state|auth_slack_invite)=)[^;\s"',\]]+`),
	// Any other cookie in a printed header.
	regexp.MustCompile(`(?i)(cookie:\s*)[^\s;=]+=[^\r\n"]*`),
}

// randomText matches places where a secret and an ordinary word can both be, as
// in "load refresh token: no rows" or an error's "code". The value in the second
// group is only redacted if it has a digit and at least as many characters as a
// secret there would.
var randomText = []struct {
	re  *regexp.Regexp
	min int
}{
	{regexp.MustCompile(`(?i)(` + secretNames + `:\s+)([^\s&"',}]+)`), 6},
	{regexp.MustCompile(`(?i)(\bcode(?:\\*["'])?\s*[:=]\s*\[?\s*(?:\\*["'])?)([^\s&"',}\]]+)`), minCode},
}

// minCode is shorter than any authorization code and longer than any error
// code with a digit in it.
const minCode = 20

var basicAuth = regexp.MustCompile(`(?i)(\bbasic\s+)([a-z0-9+/_-]{4,}={0,2})`)

func looksRandom(s string, minLength int) bool {
	return len(s) >= minLength && strings.ContainsAny(s, "0123456789")
}

// basicCredentials reports whether s encodes a name and password, which tells
// an Authorization header apart from a sentence with "basic" in it.
func basicCredentials(s string) bool {
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && strings.Contains(string(b), ":")
}

// redactIf redacts the second group of each match of re that secret accepts.
func redactIf(s string, re *regexp.Regexp, secret func(string) bool) string {
	return re.ReplaceAllStringFunc(s, func(match string) string {
		g := re.FindStringSubmatch(match)
		if !secret(g[2]) {
			return match
		}
		return g[1] + redacted
	})
}

func redactText(s string) string {
	for _, re := range secretText {
		s = re.ReplaceAllString(s, "${1}"+redacted+"${2}")
	}
	for _, r := range randomText {
		s = redactIf(s, r.re, func(v string) bool { return looksRandom(v, r.min) })
	}
	return redactIf(s, basicAuth, basicCredentials)
}

func redactAttr(key, value string) string {
	if value == "" {
		return value
	}
	name := key[strings.LastIndex(key, ".")+1:]
	if secretKey.MatchString(key) || strings.EqualFold(name, "code") && looksRandom(value, minCode) {
		return redacted
	}
	return redactText(value)
}
