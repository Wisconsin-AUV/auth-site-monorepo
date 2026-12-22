package openid

import (
	"bytes"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
)

func testKeyring(t *testing.T, pool *pgxpool.Pool, secret []byte) *keyring {
	t.Helper()
	r, err := openKeyring(t.Context(), pool, secret)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSigningKeysAreSealed(t *testing.T) {
	pool := poolIn(t, newSchema(t))
	made := testKeyring(t, pool, testKey).all()
	replaced := testKeyring(t, pool, bytes.Repeat([]byte{9}, 32)).all()
	if len(replaced) != 1 || replaced[0].id == made[0].id {
		t.Error("read a key with the wrong encryption key")
	}
	again := testKeyring(t, pool, testKey).all()
	if len(again) != 1 || !again[0].private.Equal(made[0].private) {
		t.Error("didn't load the saved key")
	}
}

func TestKeysRotate(t *testing.T) {
	pool := poolIn(t, newSchema(t))
	r := testKeyring(t, pool, testKey)
	first := r.current().id
	// later moves every key into the past, which is as good as waiting.
	later := func(d time.Duration) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), `UPDATE signing_keys SET active_at = active_at - make_interval(secs => $1)`, d.Seconds()); err != nil {
			t.Fatal(err)
		}
		if err := r.maintain(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []uuid.UUID {
		var out []uuid.UUID
		for _, k := range r.all() {
			out = append(out, k.id)
		}
		return out
	}

	later(keyLife - keyNotice - time.Hour)
	if len(ids()) != 1 {
		t.Fatalf("a new key came early: %v", ids())
	}
	later(time.Hour)
	if len(ids()) != 2 || r.current().id != first {
		t.Fatalf("the next key isn't published before it signs: %v", ids())
	}
	next := ids()[0]
	list, err := (&KeyService{keys: r}).ListSigningKeys(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if k := list.GetKeys(); k[0].GetState() != authv1.SigningKeyState_SIGNING_KEY_STATE_NEXT || k[1].GetState() != authv1.SigningKeyState_SIGNING_KEY_STATE_CURRENT ||
		!list.GetNextAt().AsTime().Equal(k[0].GetActiveAt().AsTime()) {
		t.Errorf("keys = %v", list)
	}

	later(keyNotice + time.Minute)
	if r.current().id != next || !slices.Contains(ids(), first) {
		t.Errorf("the next key didn't take over, or the old one went too soon: %v", ids())
	}
	later(keyKept - time.Hour)
	if !slices.Contains(ids(), first) {
		t.Error("the old key went before its time")
	}
	later(time.Hour)
	if !slices.Equal(ids(), []uuid.UUID{next}) {
		t.Errorf("keys = %v, want only %s", ids(), next)
	}
}

func TestReplacedKeysProveNothing(t *testing.T) {
	s := newServerIn(t, newSchema(t))
	a := s.newApp(true)
	b := s.newBrowser()
	b.signIn(s.user)
	tok, err := a.exchange(a.code(b))
	if err != nil {
		t.Fatal(err)
	}
	_, old := a.idToken(tok)
	// One that is about to take over may have leaked as well.
	s.exec(`UPDATE signing_keys SET active_at = active_at - make_interval(days => 90)`)
	if err := s.p.keys.maintain(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := s.p.keys.all()
	if _, err := (&KeyService{keys: s.p.keys}).ReplaceSigningKeys(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	after := s.p.keys.all()
	if len(before) != 2 || len(after) != 1 || after[0].id == before[0].id || after[0].id == before[1].id {
		t.Fatalf("%d keys, then %d", len(before), len(after))
	}

	// Whoever has the old key could have made this, so it can't sign anyone out.
	if to := b.open(s.url + "/end_session?" + url.Values{"id_token_hint": {old}}.Encode()); to.Path != signOutPage {
		t.Errorf("sent to %s", to)
	}
	// Apps carry on with the new key.
	a.idToken(a.mustRefresh(tok.RefreshToken))
}
