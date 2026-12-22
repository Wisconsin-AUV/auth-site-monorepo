package auth

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
)

// audited returns the details of what id did to their own account, by action.
func audited(t *testing.T, s *Service, id uuid.UUID) map[string]map[string]any {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), `SELECT action, details FROM audit_log WHERE actor = $1 AND target_id = $1::text ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]map[string]any{}
	for rows.Next() {
		var action string
		var raw []byte
		if err := rows.Scan(&action, &raw); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "Horse") {
			t.Errorf("%s has a password in it: %s", action, raw)
		}
		var details map[string]any
		if err := json.Unmarshal(raw, &details); err != nil {
			t.Fatal(err)
		}
		out[action] = details
	}
	return out
}

func TestChangesToYourOwnAccountAreRecorded(t *testing.T) {
	s, mail := testService(t)
	u := testUser(t, s, true)
	ctx := sessionCtx(t, s, u.ID)
	next := "new-" + u.Email
	if _, err := s.UpdateProfile(ctx, &authv1.UpdateProfileRequest{Name: "Josh Giddey", Username: u.Username, Email: next}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyEmail(ctx, &authv1.VerifyEmailRequest{Code: mail.code(t, next)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangePassword(ctx, &authv1.ChangePasswordRequest{NewPassword: goodPassword}); err != nil {
		t.Fatal(err)
	}

	got := audited(t, s, u.ID)
	if want := []string{auditPassword, auditProfile, auditVerifyEmail}; !slices.Equal(slices.Sorted(maps.Keys(got)), want) {
		t.Errorf("recorded %v, want %v", got, want)
	}
	if d := got[auditProfile]; d["name"] == nil || d["verifying"] != next || d["username"] != nil {
		t.Errorf("profile = %v", d)
	}
	if d := got[auditVerifyEmail]; d["email"] != next || d["replaces"] != u.Email {
		t.Errorf("email = %v", d)
	}
}
