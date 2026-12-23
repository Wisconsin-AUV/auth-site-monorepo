package attribute

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/field"
)

func testService(t *testing.T) *Service {
	t.Helper()
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return NewService(pool)
}

func testUser(t *testing.T, s *Service) string {
	t.Helper()
	name := "t" + strings.ToLower(rand.Text()[:16])
	u, err := s.q.CreateUser(t.Context(), db.CreateUserParams{Name: "Josh Giddey", Username: name, Email: name + "@wisc.edu"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.q.DeleteUser(context.Background(), u.ID) })
	return u.ID.String()
}

func testAttribute(t *testing.T, s *Service, kind authv1.FieldType, choices ...string) *authv1.Attribute {
	t.Helper()
	key := "t" + strings.ToLower(rand.Text()[:16])
	res, err := s.CreateAttribute(t.Context(), &authv1.CreateAttributeRequest{Key: key, Label: " Label " + key, Type: kind, Choices: choices})
	if err != nil {
		t.Fatal(err)
	}
	a := res.GetAttribute()
	t.Cleanup(func() { _ = s.q.DeleteAttribute(context.Background(), uuid.MustParse(a.GetId())) })
	return a
}

func (s *Service) setOne(t *testing.T, user, attribute, value string) error {
	t.Helper()
	_, err := s.SetUserAttributes(t.Context(), &authv1.SetUserAttributesRequest{
		UserId: user, Values: []*authv1.AttributeValue{{AttributeId: attribute, Value: value}},
	})
	return err
}

func (s *Service) values(t *testing.T, user string) map[string]string {
	t.Helper()
	rows, err := s.q.ListUserAttributes(t.Context(), nullable(uuid.MustParse(user)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.AttributeID.String()] = field.Format(r.Value)
	}
	return out
}

func wantCode(t *testing.T, err error, want connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != want {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func TestAttributesAreChecked(t *testing.T) {
	s := testService(t)
	a := testAttribute(t, s, authv1.FieldType_FIELD_TYPE_NUMBER)
	for name, tt := range map[string]struct {
		req  *authv1.CreateAttributeRequest
		want connect.Code
	}{
		"same key":   {&authv1.CreateAttributeRequest{Key: a.GetKey(), Label: "Other", Type: a.GetType()}, connect.CodeAlreadyExists},
		"same name":  {&authv1.CreateAttributeRequest{Key: a.GetKey() + "x", Label: strings.ToUpper(a.GetLabel()), Type: a.GetType()}, connect.CodeAlreadyExists},
		"bad key":    {&authv1.CreateAttributeRequest{Key: "Graduation year", Label: "x", Type: a.GetType()}, connect.CodeInvalidArgument},
		"no name":    {&authv1.CreateAttributeRequest{Key: "x", Label: " ", Type: a.GetType()}, connect.CodeInvalidArgument},
		"no type":    {&authv1.CreateAttributeRequest{Key: "x", Label: "x"}, connect.CodeInvalidArgument},
		"no choices": {&authv1.CreateAttributeRequest{Key: "x", Label: "x", Type: authv1.FieldType_FIELD_TYPE_CHOICE, Choices: []string{" "}}, connect.CodeInvalidArgument},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := s.CreateAttribute(t.Context(), tt.req)
			wantCode(t, err, tt.want)
		})
	}
}

func TestSetUserAttributes(t *testing.T) {
	s := testService(t)
	user := testUser(t, s)
	year, title := testAttribute(t, s, authv1.FieldType_FIELD_TYPE_NUMBER), testAttribute(t, s, authv1.FieldType_FIELD_TYPE_TEXT)

	if err := s.setOne(t, user, title.GetId(), "Guard"); err != nil {
		t.Fatal(err)
	}
	// The second time changes nothing, so it isn't audited.
	for range 2 {
		if err := s.setOne(t, user, year.GetId(), " 2027 "); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.values(t, user); got[year.GetId()] != "2027" || got[title.GetId()] != "Guard" {
		t.Errorf("values = %v", got)
	}
	wantCode(t, s.setOne(t, user, year.GetId(), "soon"), connect.CodeInvalidArgument)
	wantCode(t, s.setOne(t, user, uuid.NewString(), "2027"), connect.CodeInvalidArgument)
	wantCode(t, s.setOne(t, uuid.NewString(), year.GetId(), "2027"), connect.CodeNotFound)

	if err := s.setOne(t, user, year.GetId(), ""); err != nil {
		t.Fatal(err)
	}
	if got := s.values(t, user); len(got) != 1 {
		t.Errorf("values after clearing one = %v", got)
	}
	var changes []string
	rows, err := s.pool.Query(t.Context(), `SELECT details ->> $2 FROM audit_log WHERE action = 'user.attributes' AND target_id = $1 AND details ? $2 ORDER BY id`, user, year.GetLabel())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		changes = append(changes, c)
	}
	if got := strings.Join(changes, ", "); got != "— → 2027, 2027 → —" {
		t.Errorf("audited %q", got)
	}
}

func TestUsedChoiceCantBeRemoved(t *testing.T) {
	s := testService(t)
	user := testUser(t, s)
	a := testAttribute(t, s, authv1.FieldType_FIELD_TYPE_CHOICE, "Mechanical", "Software", "Electrical", "Business")
	update := func(choices ...string) error {
		_, err := s.UpdateAttribute(t.Context(), &authv1.UpdateAttributeRequest{Id: a.GetId(), Label: a.GetLabel(), Choices: choices})
		return err
	}
	if err := s.setOne(t, user, a.GetId(), "Software"); err != nil {
		t.Fatal(err)
	}
	inv, err := s.q.CreateInvite(t.Context(), db.CreateInviteParams{
		TokenHash: []byte(rand.Text()), MaxUses: 1, ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(context.Background(), `DELETE FROM invites WHERE id = $1`, inv.ID) })
	if err := s.q.AddInviteAttribute(t.Context(), db.AddInviteAttributeParams{
		InviteID: inv.ID, AttributeID: uuid.MustParse(a.GetId()), Value: []byte(`"Electrical"`),
	}); err != nil {
		t.Fatal(err)
	}

	wantCode(t, update("Electrical", "Business"), connect.CodeFailedPrecondition)
	wantCode(t, update("Software", "Business"), connect.CodeFailedPrecondition)
	if err := update("Software", "Electrical", "Operations"); err != nil {
		t.Errorf("removing choices nobody has: %v", err)
	}
	if _, err := s.q.RevokeInvite(t.Context(), inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := update("Software"); err != nil {
		t.Errorf("removing a choice only a revoked invite has: %v", err)
	}
	wantCode(t, s.setOne(t, user, a.GetId(), "Electrical"), connect.CodeInvalidArgument)
}
