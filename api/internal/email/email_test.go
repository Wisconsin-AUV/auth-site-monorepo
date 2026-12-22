package email

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTemplatesFillEveryField(t *testing.T) {
	c := Code{
		Code: "H3-W", Minutes: 10, IP: "128.104.24.71", Device: "Firefox on macOS",
		Time: "14 October 2026, 05:04 UTC", Team: "<b>Team</b>", Year: 2026,
		Email: "wemby@wisc.edu", Username: "wemby",
	}
	for name, build := range map[string]func(string, Code) (Message, error){
		"verify": VerifyEmail,
		"reset":  ResetPassword,
		"signin": SignInCode,
	} {
		m, err := build("wemby@wisc.edu", c)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, body := range []string{m.HTML, m.Text} {
			if strings.Contains(body, "{{") {
				t.Errorf("%s: unfilled template action", name)
			}
			for _, want := range []string{c.Code, c.IP, c.Device, c.Time} {
				if !strings.Contains(body, want) {
					t.Errorf("%s: missing %q", name, want)
				}
			}
		}
		if strings.Contains(m.HTML, "<b>Team</b>") || !strings.Contains(m.HTML, "&lt;b&gt;Team&lt;/b&gt;") {
			t.Errorf("%s: team name not escaped in HTML", name)
		}
		if _, code, _ := strings.Cut(m.HTML, ">H<span"); !strings.Contains(code, ">3</span>-W</p>") {
			t.Errorf("%s: only the digit should be colored", name)
		}
		if !strings.HasPrefix(m.Subject, c.Code) {
			t.Errorf("%s: subject %q doesn't lead with the code", name, m.Subject)
		}
	}
}

func TestNoticesFillEveryField(t *testing.T) {
	n := Notice{
		Username: "wemby", By: "from 128.104.24.71 (Firefox on macOS)", Time: "14 October 2026, 05:04 UTC",
		NewEmail: "giddey@wisc.edu", ResetURL: "https://auth.example.com/reset-password", Team: "Wisconsin AUV", Year: 2026,
		Passkey: "Bitwarden", AccountURL: "https://id.example.com/account",
	}
	for _, tt := range []struct {
		build func(string, Notice) (Message, error)
		own   string
	}{
		{PasswordChanged, n.ResetURL},
		{EmailChanged, n.NewEmail},
		{PasskeyAdded, n.Passkey},
		{PasskeyAdded, n.AccountURL},
	} {
		m, err := tt.build("wemby@wisc.edu", n)
		if err != nil {
			t.Fatal(err)
		}
		for _, body := range []string{m.HTML, m.Text} {
			for _, want := range []string{n.Username, n.By, n.Time, tt.own} {
				if !strings.Contains(body, want) {
					t.Errorf("%q: missing %q", m.Subject, want)
				}
			}
		}
	}
}

// html/template replaces a URL it doesn't trust in an href, which would leave
// the invite button going nowhere.
func TestInviteLinksToTheInvite(t *testing.T) {
	url := "https://auth.example.com/register?invite=3q2-7wE_AAAA"
	m, err := InviteEmail("wemby@wisc.edu", Invite{
		Inviter: "Wemby", URL: url, Expires: "on 21 October 2026", Team: "Wisconsin AUV", Year: 2026,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML, `href="`+url+`"`) {
		t.Error("HTML doesn't link to the invite")
	}
	if !strings.Contains(m.Text, url) || strings.Contains(m.HTML+m.Text, "{{") {
		t.Error("text is missing the invite link or has an unfilled action")
	}
}

func TestResendSend(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer re_key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	r := NewResend("re_key", "Wisconsin AUV <noreply@example.com>")
	r.baseURL = srv.URL
	if err := r.Send(context.Background(), Message{To: "wemby@wisc.edu", Subject: "s", HTML: "h", Text: "t"}); err != nil {
		t.Fatal(err)
	}
	if got["from"] != "Wisconsin AUV <noreply@example.com>" || got["to"].([]any)[0] != "wemby@wisc.edu" {
		t.Errorf("sent %v", got)
	}

	r.apiKey = "wrong"
	if err := r.Send(context.Background(), Message{To: "wemby@wisc.edu"}); err == nil {
		t.Error("expected an error when Resend rejects the request")
	}
}

// A template without a preview would be missing from the admin panel.
func TestEveryTemplateHasAPreview(t *testing.T) {
	got, err := Previews(Sample{To: "wemby@wisc.edu", Username: "wemby", Team: "Wisconsin AUV", Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	previewed := map[string]bool{}
	for _, p := range got {
		previewed[p.Name] = true
		if strings.Contains(p.Message.HTML+p.Message.Text, "{{") {
			t.Errorf("%s: unfilled template action", p.Name)
		}
	}
	for _, tmpl := range htmlTemplates.Templates() {
		if name := strings.TrimSuffix(tmpl.Name(), ".html"); !previewed[name] {
			t.Errorf("%s has no preview", name)
		}
	}
}
