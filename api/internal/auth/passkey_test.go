package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
	"github.com/google/uuid"

	authv1 "github.com/Wisconsin-AUV/auth-site-monorepo/api/gen/wisconsinauv/auth/v1"
	"github.com/Wisconsin-AUV/auth-site-monorepo/api/internal/db"
)

const testOrigin = "http://localhost:5173"

var bitwarden = uuid.MustParse("d548826e-79b4-db40-a3d8-11116f7e8349")

const (
	flagPresent  = 0x01
	flagVerified = 0x04
	flagSynced   = 0x08 | 0x10
	flagNewKey   = 0x40
)

// fakeKey is a passkey and the browser that uses it.
type fakeKey struct {
	key    *ecdsa.PrivateKey
	id     []byte
	owner  []byte
	origin string
	flags  byte
	count  uint32
}

func newFakeKey(t *testing.T) *fakeKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &fakeKey{key: key, id: []byte(rand.Text()), origin: testOrigin, flags: flagPresent | flagVerified | flagSynced}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (k *fakeKey) authData(extra byte) []byte {
	host := sha256.Sum256([]byte("localhost"))
	return binary.BigEndian.AppendUint32(append(host[:], k.flags|extra), k.count)
}

func (k *fakeKey) client(t *testing.T, kind, options string) []byte {
	t.Helper()
	var o struct {
		Challenge string `json:"challenge"`
	}
	if err := json.Unmarshal([]byte(options), &o); err != nil {
		t.Fatal(err)
	}
	return mustJSON(t, map[string]any{"type": kind, "challenge": o.Challenge, "origin": k.origin})
}

func (k *fakeKey) create(t *testing.T, options string) string {
	t.Helper()
	var o struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(options), &o); err != nil {
		t.Fatal(err)
	}
	owner, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	k.owner = owner
	point, err := k.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	public, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: point[1:33], -3: point[33:]})
	if err != nil {
		t.Fatal(err)
	}
	data := append(k.authData(flagNewKey), bitwarden[:]...)
	data = binary.BigEndian.AppendUint16(data, uint16(len(k.id))) //nolint:gosec // it's short
	data = append(append(data, k.id...), public...)
	attestation, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": data})
	if err != nil {
		t.Fatal(err)
	}
	return string(mustJSON(t, map[string]any{
		"id": base64.RawURLEncoding.EncodeToString(k.id), "rawId": base64.RawURLEncoding.EncodeToString(k.id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(k.client(t, "webauthn.create", options)),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestation),
			"transports":        []string{"internal", "made-up"},
		},
	}))
}

func (k *fakeKey) sign(t *testing.T, options string) string {
	t.Helper()
	data, client := k.authData(0), k.client(t, "webauthn.get", options)
	clientHash := sha256.Sum256(client)
	digest := sha256.Sum256(append(append([]byte{}, data...), clientHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, k.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return string(mustJSON(t, map[string]any{
		"id": base64.RawURLEncoding.EncodeToString(k.id), "rawId": base64.RawURLEncoding.EncodeToString(k.id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(client),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(data),
			"signature":         base64.RawURLEncoding.EncodeToString(sig),
			"userHandle":        base64.RawURLEncoding.EncodeToString(k.owner),
		},
	}))
}

func testPasskeys(t *testing.T) (*PasskeyService, inbox) {
	t.Helper()
	s, mail := testService(t)
	p, err := NewPasskeyService(s, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	return p, mail
}

func setUp(ctx context.Context, t *testing.T, s *PasskeyService, k *fakeKey) (*authv1.Passkey, error) {
	t.Helper()
	start, err := s.StartPasskeySetup(ctx, &authv1.StartPasskeySetupRequest{})
	if err != nil {
		return nil, err
	}
	done, err := s.FinishPasskeySetup(ctx, &authv1.FinishPasskeySetupRequest{RequestId: start.GetRequestId(), Credential: k.create(t, start.GetOptions())})
	return done.GetPasskey(), err
}

// addPasskey gives u a passkey, and drops the email about it.
func addPasskey(t *testing.T, s *PasskeyService, mail inbox, u db.User) (*fakeKey, *authv1.Passkey) {
	t.Helper()
	k := newFakeKey(t)
	p, err := setUp(sessionCtx(t, s.Service, u.ID), t, s, k)
	if err != nil {
		t.Fatal(err)
	}
	mail.next(t)
	return k, p
}

func startSignIn(t *testing.T, s *PasskeyService) *authv1.StartPasskeySignInResponse {
	t.Helper()
	start, err := s.StartPasskeySignIn(t.Context(), &authv1.StartPasskeySignInRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func finishSignIn(t *testing.T, s *PasskeyService, id, credential string) (*authv1.Passkey, error) {
	t.Helper()
	res, err := s.FinishPasskeySignIn(t.Context(), &authv1.FinishPasskeySignInRequest{RequestId: id, Credential: credential})
	return res.GetPasskey(), err
}

func signInWith(t *testing.T, s *PasskeyService, k *fakeKey) (*authv1.Passkey, error) {
	t.Helper()
	start := startSignIn(t, s)
	return finishSignIn(t, s, start.GetRequestId(), k.sign(t, start.GetOptions()))
}

// passkeySessions is how many sessions u has from a passkey.
func passkeySessions(t *testing.T, s *PasskeyService, u db.User) (n int) {
	t.Helper()
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM sessions WHERE user_id = $1 AND method = 'passkey'`, u.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPasskeySignsIn(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	k := newFakeKey(t)
	added, err := setUp(sessionCtx(t, s.Service, u.ID), t, s, k)
	if err != nil {
		t.Fatal(err)
	}
	if added.GetProvider() != "Bitwarden" || added.GetKind() != manager || !added.GetSynced() {
		t.Errorf("added %v", added)
	}
	if m := mail.next(t); m.To != u.Email || !strings.Contains(m.Text, "Bitwarden") {
		t.Errorf("told %s: %s", m.To, m.Text)
	}
	if got := audited(t, s.Service, u.ID)[AuditPasskeyAdd]; got["passkey"] != "Bitwarden" {
		t.Errorf("audit entry = %v", got)
	}
	saved, err := s.q.GetPasskeyByCredential(t.Context(), k.id)
	if err != nil || len(saved.Transports) != 1 || saved.Transports[0] != "internal" {
		t.Errorf("transports = %v, %v", saved.Transports, err)
	}

	used, err := signInWith(t, s, k)
	if err != nil {
		t.Fatal(err)
	}
	if used.GetId() != added.GetId() || used.GetLastUsedAt() == nil {
		t.Errorf("used %v", used)
	}
	if n := passkeySessions(t, s, u); n != 1 {
		t.Errorf("%d sessions", n)
	}
	if d, err := s.q.GetUserDetails(t.Context(), u.ID); err != nil || !d.HasPasskey {
		t.Errorf("details = %+v, %v", d, err)
	}
}

func TestPasskeySignInRefuses(t *testing.T) {
	s, mail := testPasskeys(t)
	u, other := testUser(t, s.Service, true), testUser(t, s.Service, true)
	good, _ := addPasskey(t, s, mail, u)
	for name, change := range map[string]func(*fakeKey){
		"another site":         func(k *fakeKey) { k.origin = "https://krill.wisconsinauv.com" },
		"the account site":     func(k *fakeKey) { k.origin = "http://id.localhost:5173" },
		"no PIN or biometrics": func(k *fakeKey) { k.flags &^= flagVerified },
		"nobody there":         func(k *fakeKey) { k.flags &^= flagPresent },
		"another key":          func(k *fakeKey) { k.key = newFakeKey(t).key },
		"another account":      func(k *fakeKey) { k.owner = other.ID[:] },
		"no account":           func(k *fakeKey) { k.owner = nil },
	} {
		bad := *good
		change(&bad)
		if _, err := signInWith(t, s, &bad); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := signInWith(t, s, newFakeKey(t)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown passkey: err = %v", err)
	}
	if n := passkeySessions(t, s, u) + passkeySessions(t, s, other); n != 0 {
		t.Errorf("started %d sessions", n)
	}
}

func TestPasskeyRequestWorksOnce(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	k, _ := addPasskey(t, s, mail, u)

	start := startSignIn(t, s)
	signed := k.sign(t, start.GetOptions())
	if _, err := finishSignIn(t, s, start.GetRequestId(), signed); err != nil {
		t.Fatal(err)
	}
	_, err := finishSignIn(t, s, start.GetRequestId(), signed)
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = finishSignIn(t, s, startSignIn(t, s).GetRequestId(), signed)
	wantCode(t, err, connect.CodeInvalidArgument)

	late := startSignIn(t, s)
	if _, err := s.pool.Exec(t.Context(), `UPDATE passkey_requests SET expires_at = now() WHERE id = $1`, late.GetRequestId()); err != nil {
		t.Fatal(err)
	}
	_, err = finishSignIn(t, s, late.GetRequestId(), k.sign(t, late.GetOptions()))
	wantCode(t, err, connect.CodeFailedPrecondition)
	if n := passkeySessions(t, s, u); n != 1 {
		t.Errorf("%d sessions", n)
	}
}

func TestPasskeySetupIsForWhoStartedIt(t *testing.T) {
	s, mail := testPasskeys(t)
	u, thief := testUser(t, s.Service, true), testUser(t, s.Service, true)
	mine, theirs := sessionCtx(t, s.Service, u.ID), sessionCtx(t, s.Service, thief.ID)

	start, err := s.StartPasskeySetup(theirs, &authv1.StartPasskeySetupRequest{})
	if err != nil {
		t.Fatal(err)
	}
	req := &authv1.FinishPasskeySetupRequest{RequestId: start.GetRequestId(), Credential: newFakeKey(t).create(t, start.GetOptions())}
	_, err = s.FinishPasskeySetup(mine, req)
	wantCode(t, err, connect.CodeFailedPrecondition)

	signIn := startSignIn(t, s)
	_, err = s.FinishPasskeySetup(mine, &authv1.FinishPasskeySetupRequest{RequestId: signIn.GetRequestId(), Credential: req.GetCredential()})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Moving someone's passkey to another account would sign them in to it.
	k, _ := addPasskey(t, s, mail, u)
	_, err = setUp(theirs, t, s, k)
	wantCode(t, err, connect.CodeAlreadyExists)
	mail.empty(t)
}

func TestOldSessionCantChangePasskeys(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	_, p := addPasskey(t, s, mail, u)
	old := oldCtx(t, s.Service, u)

	_, err := s.RemoveMyPasskey(old, &authv1.RemoveMyPasskeyRequest{Id: p.GetId()})
	if !asksToConfirm(err) {
		t.Errorf("remove: err = %v", err)
	}
	_, err = s.StartPasskeySetup(WithSite(old, SignInSite), &authv1.StartPasskeySetupRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = s.FinishPasskeySetup(WithSite(old, SignInSite), &authv1.FinishPasskeySetupRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)

	if _, err := s.RemoveMyPasskey(confirmed(old), &authv1.RemoveMyPasskeyRequest{Id: p.GetId()}); err != nil {
		t.Error(err)
	}
}

func TestEndedSessionCantAddPasskey(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	ctx := sessionCtx(t, s.Service, u.ID)
	if err := s.q.DeleteUserSessions(t.Context(), u.ID); err != nil {
		t.Fatal(err)
	}
	_, err := setUp(ctx, t, s, newFakeKey(t))
	wantCode(t, err, connect.CodeUnauthenticated)
	mail.empty(t)
}

func TestRemovedPasskeyStopsWorking(t *testing.T) {
	s, mail := testPasskeys(t)
	u, other := testUser(t, s.Service, true), testUser(t, s.Service, true)
	k, p := addPasskey(t, s, mail, u)

	req := &authv1.RemoveMyPasskeyRequest{Id: p.GetId()}
	_, err := s.RemoveMyPasskey(sessionCtx(t, s.Service, other.ID), req)
	wantCode(t, err, connect.CodeNotFound)
	if _, err := signInWith(t, s, k); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveMyPasskey(sessionCtx(t, s.Service, u.ID), req); err != nil {
		t.Fatal(err)
	}
	_, err = signInWith(t, s, k)
	wantCode(t, err, connect.CodeNotFound)
	if audited(t, s.Service, u.ID)[AuditPasskeyRemove]["passkey"] != "Bitwarden" {
		t.Error("removing it wasn't recorded")
	}
}

func TestLastWayInCantBeRemoved(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	_, p := addPasskey(t, s, mail, u)
	ctx, req := sessionCtx(t, s.Service, u.ID), &authv1.RemoveMyPasskeyRequest{Id: p.GetId()}

	s.opts = func() Options { return Options{} }
	_, err := s.RemoveMyPasskey(ctx, req)
	wantCode(t, err, connect.CodeFailedPrecondition)
	setPassword(t, s.Service, u, goodPassword)
	if _, err := s.RemoveMyPasskey(ctx, req); err != nil {
		t.Error(err)
	}
}

func TestDeactivatedAccountCantUsePasskey(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	k, _ := addPasskey(t, s, mail, u)
	if _, err := s.q.SetUserDisabled(t.Context(), db.SetUserDisabledParams{ID: u.ID, Disabled: true}); err != nil {
		t.Fatal(err)
	}
	_, err := signInWith(t, s, k)
	wantCode(t, err, connect.CodePermissionDenied)
}

func TestCopiedPasskeyIsRefused(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	k, _ := addPasskey(t, s, mail, u)
	k.count = 5
	if _, err := signInWith(t, s, k); err != nil {
		t.Fatal(err)
	}
	k.count = 4
	_, err := signInWith(t, s, k)
	wantCode(t, err, connect.CodeInvalidArgument)
}

// Someone could sign up with another person's email and leave a passkey behind.
func TestProvingEmailDropsPasskeys(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, false)
	k, _ := addPasskey(t, s, mail, u)
	if _, err := s.RequestSignInCode(t.Context(), &authv1.RequestSignInCodeRequest{Login: u.Email}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignInWithCode(t.Context(), &authv1.SignInWithCodeRequest{Login: u.Email, Code: mail.code(t, u.Email)}); err != nil {
		t.Fatal(err)
	}
	_, err := signInWith(t, s, k)
	wantCode(t, err, connect.CodeNotFound)
}

func TestPasskeysHaveLimits(t *testing.T) {
	s, mail := testPasskeys(t)
	u := testUser(t, s.Service, true)
	k, _ := addPasskey(t, s, mail, u)
	for range maxPasskeys - 1 {
		if _, err := s.q.CreatePasskey(t.Context(), db.CreatePasskeyParams{UserID: u.ID, CredentialID: []byte(rand.Text()), Transports: []string{}, PublicKey: []byte{}}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.StartPasskeySetup(sessionCtx(t, s.Service, u.ID), &authv1.StartPasskeySetupRequest{})
	wantCode(t, err, connect.CodeFailedPrecondition)

	s.startLimit, s.failLimit = newFailureLimiter(3, time.Hour), newFailureLimiter(1, time.Hour)
	for range 2 {
		if _, err := signInWith(t, s, k); err != nil {
			t.Fatalf("signing in used up the limit on failures: %v", err)
		}
	}
	_, err = signInWith(t, s, newFakeKey(t))
	wantCode(t, err, connect.CodeNotFound)
	_, err = finishSignIn(t, s, uuid.NewString(), "{}")
	wantCode(t, err, connect.CodeResourceExhausted)
	_, err = s.StartPasskeySignIn(t.Context(), &authv1.StartPasskeySignInRequest{})
	wantCode(t, err, connect.CodeResourceExhausted)
}
