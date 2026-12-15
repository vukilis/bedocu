package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"

	"github.com/vukilis/bedocu/internal/audit"
	"github.com/vukilis/bedocu/internal/config"
	"github.com/vukilis/bedocu/internal/passkeys"
	"github.com/vukilis/bedocu/internal/users"
)

var b64 = base64.RawURLEncoding

// softKey is a minimal software authenticator: one ES256 discoverable
// credential, "none" attestation.
type softKey struct {
	key     *ecdsa.PrivateKey
	id      []byte
	handle  []byte // user handle stored at registration
	counter uint32
	origin  string // origin the "browser" reports
	backup  bool   // BE and BS flags
}

func newSoftKey(t *testing.T) *softKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	return &softKey{key: k, id: id, origin: testOrigin, backup: true}
}

func (s *softKey) flags(attested bool) byte {
	f := byte(0x01 | 0x04) // UP, UV
	if s.backup {
		f |= 0x08 | 0x10 // BE, BS
	}
	if attested {
		f |= 0x40 // AT
	}
	return f
}

func (s *softKey) clientData(t *testing.T, typ, challenge string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": s.origin, "crossOrigin": false})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// creationOptions is the part of the register/start options the
// authenticator needs.
type creationOptions struct {
	Options struct {
		Challenge string `json:"challenge"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		ExcludeCredentials []struct {
			ID string `json:"id"`
		} `json:"excludeCredentials"`
		AuthenticatorSelection struct {
			ResidentKey      string `json:"residentKey"`
			UserVerification string `json:"userVerification"`
		} `json:"authenticatorSelection"`
	} `json:"options"`
}

type requestOptions struct {
	Options struct {
		Challenge        string `json:"challenge"`
		RPID             string `json:"rpId"`
		UserVerification string `json:"userVerification"`
	} `json:"options"`
}

// create answers navigator.credentials.create().
func (s *softKey) create(t *testing.T, o creationOptions) json.RawMessage {
	t.Helper()
	handle, err := b64.DecodeString(o.Options.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.handle = handle
	x, y := s.key.X.FillBytes(make([]byte, 32)), s.key.Y.FillBytes(make([]byte, 32))
	cose, err := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	if err != nil {
		t.Fatal(err)
	}
	rp := sha256.Sum256([]byte(o.Options.RP.ID))
	auth := append(rp[:], s.flags(true))
	auth = binary.BigEndian.AppendUint32(auth, s.counter)
	auth = append(auth, make([]byte, 16)...) // AAGUID
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(s.id)))
	auth = append(auth, s.id...)
	auth = append(auth, cose...)
	att, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(s.id), "rawId": b64.EncodeToString(s.id), "type": "public-key",
		"authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(s.clientData(t, "webauthn.create", o.Options.Challenge)),
			"attestationObject": b64.EncodeToString(att),
			"transports":        []string{"internal", "hybrid"},
		},
	})
	return cred
}

// get answers navigator.credentials.get().
func (s *softKey) get(t *testing.T, o requestOptions) json.RawMessage {
	t.Helper()
	s.counter++
	rp := sha256.Sum256([]byte(o.Options.RPID))
	auth := append(rp[:], s.flags(false))
	auth = binary.BigEndian.AppendUint32(auth, s.counter)
	cd := s.clientData(t, "webauthn.get", o.Options.Challenge)
	cdHash := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), cdHash[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, s.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(s.id), "rawId": b64.EncodeToString(s.id), "type": "public-key",
		"authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(auth),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(s.handle),
		},
	})
	return cred
}

// passkeyEnv is an auth env with the passkey method on.
type passkeyEnv struct {
	*mailEnv
	us    *users.Service
	audit *audit.Service
}

func newPasskeyEnv(t *testing.T, methods ...string) *passkeyEnv {
	t.Helper()
	var us *users.Service
	var auditLog *audit.Service
	e := newMailEnvWith(t, func(c *config.Config, d *Deps) {
		c.Auth.Methods = methods
		auditLog = audit.New(d.DB, audit.Options{Logger: slog.New(slog.DiscardHandler), FlushInterval: time.Hour})
		t.Cleanup(func() { _ = auditLog.Close(context.Background()) })
		d.Audit = auditLog
		pk, err := passkeys.New(passkeys.Config{DB: d.DB, BaseURL: testOrigin, RPName: "bedocu test"})
		if err != nil {
			t.Fatal(err)
		}
		d.Passkeys = pk
		us = d.Users
	})
	return &passkeyEnv{mailEnv: e, us: us, audit: auditLog}
}

// waCookie is the ceremony cookie a response set.
func waCookie(t *testing.T, rec *httptest.ResponseRecorder) reqOpt {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == passkeyCookie {
			if !c.HttpOnly || c.MaxAge <= 0 {
				t.Fatalf("ceremony cookie = %+v", c)
			}
			return func(r *http.Request) { r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value}) }
		}
	}
	t.Fatalf("no %s cookie in %v", passkeyCookie, rec.Result().Cookies())
	return nil
}

func both(opts ...reqOpt) reqOpt {
	return func(r *http.Request) {
		for _, o := range opts {
			o(r)
		}
	}
}

// register runs register/start and /finish with the key; returns the
// finish answer.
func (p *passkeyEnv) register(t *testing.T, session string, k *softKey, name string) *httptest.ResponseRecorder {
	t.Helper()
	s := withCookie(session)
	start := p.do(http.MethodPost, "/api/v1/me/passkeys/register/start", "", s)
	if start.Code != http.StatusOK {
		t.Fatalf("register start = %d %s", start.Code, start.Body)
	}
	var o creationOptions
	if err := json.Unmarshal(start.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"name": name, "credential": k.create(t, o)})
	return p.do(http.MethodPost, "/api/v1/me/passkeys/register/finish", string(body), both(s, waCookie(t, start)))
}

// login runs auth/passkey/start and /finish; returns the finish answer.
func (p *passkeyEnv) login(t *testing.T, k *softKey) *httptest.ResponseRecorder {
	t.Helper()
	start := p.do(http.MethodPost, "/api/v1/auth/passkey/start", "")
	if start.Code != http.StatusOK {
		t.Fatalf("login start = %d %s", start.Code, start.Body)
	}
	var o requestOptions
	if err := json.Unmarshal(start.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"credential": k.get(t, o)})
	return p.do(http.MethodPost, "/api/v1/auth/passkey/finish", string(body), waCookie(t, start))
}

func (p *passkeyEnv) list(t *testing.T, session string) []PasskeyResponse {
	t.Helper()
	var res PasskeysResponse
	rec := p.do(http.MethodGet, "/api/v1/me/passkeys", "", withCookie(session))
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	return res.Items
}

func TestPasskeyRegisterAndSignIn(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPassword, config.MethodPasskey)
	admin := newSession(p.do(http.MethodPost, "/api/v1/auth/login", goodLogin))
	k := newSoftKey(t)

	// The options ask for a discoverable credential and carry the user
	// handle (the id, 8 bytes big-endian).
	start := p.do(http.MethodPost, "/api/v1/me/passkeys/register/start", "", withCookie(admin))
	var o creationOptions
	if err := json.Unmarshal(start.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	sel := o.Options.AuthenticatorSelection
	if o.Options.RP.ID != testHost || sel.ResidentKey != "required" || sel.UserVerification != "preferred" {
		t.Errorf("options = %+v", o.Options)
	}
	adminRow, _ := p.db.Read.GetUserByUsername(context.Background(), "admin")
	if h, _ := b64.DecodeString(o.Options.User.ID); len(h) != 8 || binary.BigEndian.Uint64(h) != uint64(adminRow.ID) {
		t.Errorf("user handle = %x", h)
	}

	rec := p.register(t, admin, k, "  Laptop  ")
	if rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	var created PasskeyResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Name != "Laptop" || !created.BackedUp || created.LastUsedAt != nil {
		t.Errorf("created = %+v", created)
	}

	// The same authenticator again: excluded in the options, refused on finish.
	start = p.do(http.MethodPost, "/api/v1/me/passkeys/register/start", "", withCookie(admin))
	_ = json.Unmarshal(start.Body.Bytes(), &o)
	if len(o.Options.ExcludeCredentials) != 1 || o.Options.ExcludeCredentials[0].ID != b64.EncodeToString(k.id) {
		t.Errorf("exclude = %+v", o.Options.ExcludeCredentials)
	}
	if rec := p.register(t, admin, k, ""); rec.Code != http.StatusConflict || errorCode(t, rec) != CodePasskeyTaken {
		t.Errorf("register twice = %d %s", rec.Code, rec.Body)
	}

	// A second one without a name gets the default.
	k2 := newSoftKey(t)
	k2.backup = false
	if rec := p.register(t, admin, k2, ""); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"name":"Passkey"`) {
		t.Fatalf("register default name = %d %s", rec.Code, rec.Body)
	}
	if items := p.list(t, admin); len(items) != 2 || items[0].Name != "Laptop" || items[1].BackedUp {
		t.Errorf("list = %+v", items)
	}

	// Sign in with it.
	login := p.login(t, k)
	if login.Code != http.StatusOK {
		t.Fatalf("passkey login = %d %s", login.Code, login.Body)
	}
	var u UserResponse
	_ = json.Unmarshal(login.Body.Bytes(), &u)
	if u.Username != "admin" || newSession(login) == "" {
		t.Errorf("login = %+v", u)
	}
	if items := p.list(t, admin); items[0].LastUsedAt == nil {
		t.Errorf("last_used_at not set: %+v", items[0])
	}
	// A replayed counter (clone) is refused.
	k.counter = 0
	if rec := p.login(t, k); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeInvalidPasskey {
		t.Errorf("counter replay = %d %s", rec.Code, rec.Body)
	}
	k.counter = 10

	// Rename.
	path := fmt.Sprintf("/api/v1/me/passkeys/%d", created.ID)
	for _, tc := range []struct {
		body string
		code int
	}{
		{`{"name":"Work laptop"}`, http.StatusOK},
		{`{"name":"   "}`, http.StatusBadRequest},
		{`{"name":"` + strings.Repeat("é", 65) + `"}`, http.StatusBadRequest},
	} {
		if rec := p.do(http.MethodPatch, path, tc.body, withCookie(admin)); rec.Code != tc.code {
			t.Errorf("rename %s = %d %s", tc.body, rec.Code, rec.Body)
		}
	}
	if items := p.list(t, admin); items[0].Name != "Work laptop" {
		t.Errorf("renamed = %+v", items[0])
	}

	// Another user can't see, rename or delete it.
	if _, err := p.us.Create(context.Background(), users.CreateInput{Username: "bob", Password: testPassword}); err != nil {
		t.Fatal(err)
	}
	bob := newSession(p.do(http.MethodPost, "/api/v1/auth/login", `{"username":"bob","password":"`+testPassword+`"}`))
	if items := p.list(t, bob); len(items) != 0 {
		t.Errorf("bob sees %+v", items)
	}
	if rec := p.do(http.MethodPatch, path, `{"name":"x"}`, withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("bob rename = %d", rec.Code)
	}
	if rec := p.do(http.MethodDelete, path, "", withCookie(bob)); rec.Code != http.StatusNotFound {
		t.Errorf("bob delete = %d", rec.Code)
	}

	// Delete (the admin has a password).
	if rec := p.do(http.MethodDelete, path, "", withCookie(admin)); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if rec := p.login(t, k); rec.Code != http.StatusUnauthorized {
		t.Errorf("deleted passkey signs in = %d %s", rec.Code, rec.Body)
	}

	// Audit trail (never the credential).
	if err := p.audit.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := p.db.Reader().QueryContext(context.Background(),
		"SELECT category, action, meta_json FROM audit_logs WHERE action LIKE 'passkey_%' OR action = 'login' ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var cat, action string
		var meta *string
		if err := rows.Scan(&cat, &action, &meta); err != nil {
			t.Fatal(err)
		}
		m := ""
		if meta != nil {
			m = *meta
		}
		if strings.Contains(m, b64.EncodeToString(k.id)) {
			t.Errorf("credential id logged: %s", m)
		}
		switch {
		case action == "login" && strings.Contains(m, `"method":"passkey"`):
			got = append(got, "auth/login passkey")
		case action == "login":
		default:
			got = append(got, cat+"/"+action)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"settings/passkey_add", "settings/passkey_add", "auth/login passkey", "settings/passkey_rename", "settings/passkey_delete"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("audit = %v, want %v", got, want)
	}
}

func TestPasskeyChecks(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPassword, config.MethodPasskey)
	admin := newSession(p.do(http.MethodPost, "/api/v1/auth/login", goodLogin))

	t.Run("wrong origin", func(t *testing.T) {
		k := newSoftKey(t)
		k.origin = "https://evil.example"
		if rec := p.register(t, admin, k, ""); rec.Code != http.StatusBadRequest || errorCode(t, rec) != CodeInvalidPasskey {
			t.Errorf("register from another origin = %d %s", rec.Code, rec.Body)
		}
		k.origin = testOrigin
		if rec := p.register(t, admin, k, ""); rec.Code != http.StatusCreated {
			t.Fatalf("register = %d %s", rec.Code, rec.Body)
		}
		k.origin = "https://evil.example"
		if rec := p.login(t, k); rec.Code != http.StatusUnauthorized || errorCode(t, rec) != CodeInvalidPasskey {
			t.Errorf("login from another origin = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("no or reused ceremony", func(t *testing.T) {
		k := newSoftKey(t)
		start := p.do(http.MethodPost, "/api/v1/auth/passkey/start", "")
		var o requestOptions
		_ = json.Unmarshal(start.Body.Bytes(), &o)
		body, _ := json.Marshal(map[string]any{"credential": k.get(t, o)})
		if rec := p.do(http.MethodPost, "/api/v1/auth/passkey/finish", string(body)); rec.Code != http.StatusUnauthorized {
			t.Errorf("finish without cookie = %d %s", rec.Code, rec.Body)
		}
		// A sign-in ceremony can't finish a registration.
		rec := p.do(http.MethodPost, "/api/v1/me/passkeys/register/finish", `{"credential":{}}`, both(withCookie(admin), waCookie(t, start)))
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != CodeInvalidPasskey {
			t.Errorf("login ceremony on register = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("unknown credential", func(t *testing.T) {
		k := newSoftKey(t)
		k.handle = []byte{0, 0, 0, 0, 0, 0, 0, 1} // the admin, but a key never registered
		if rec := p.login(t, k); rec.Code != http.StatusUnauthorized {
			t.Errorf("unknown credential = %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("credential keys stay camelCase", func(t *testing.T) {
		// A snake_cased credential would not parse; this one does, so the
		// body is not normalized (covered by the successful ceremonies),
		// and a broken one is a 400.
		start := p.do(http.MethodPost, "/api/v1/me/passkeys/register/start", "", withCookie(admin))
		rec := p.do(http.MethodPost, "/api/v1/me/passkeys/register/finish", `{"name":"x","credential":{"id":"AA","raw_id":"AA"}}`,
			both(withCookie(admin), waCookie(t, start)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("broken credential = %d %s", rec.Code, rec.Body)
		}
	})
}

func TestPasskeyDisabledUser(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPassword, config.MethodPasskey)
	ctx := context.Background()
	if _, err := p.us.Create(ctx, users.CreateInput{Username: "carol", Password: testPassword}); err != nil {
		t.Fatal(err)
	}
	carol := newSession(p.do(http.MethodPost, "/api/v1/auth/login", `{"username":"carol","password":"`+testPassword+`"}`))
	k := newSoftKey(t)
	if rec := p.register(t, carol, k, ""); rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	row, _ := p.db.Read.GetUserByUsername(ctx, "carol")
	if _, err := p.db.Writer().ExecContext(ctx, "UPDATE users SET disabled_at = ? WHERE id = ?", int64(1), row.ID); err != nil {
		t.Fatal(err)
	}
	if rec := p.login(t, k); rec.Code != http.StatusForbidden || errorCode(t, rec) != CodeAccountDisabled || newSession(rec) != "" {
		t.Errorf("disabled login = %d %s", rec.Code, rec.Body)
	}
}

func TestPasskeyLastSignInMethod(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPasskey)
	ctx := context.Background()
	// A passwordless account (email sign-up); the email methods are off,
	// so its passkey is its only way in.
	u, err := p.us.CreateFromEmail(ctx, users.EmailSignupInput{Email: "dora@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.svc.SignIn(ctx, u.ID, config.MethodEmailCode, p.svc.ClientIP(httptest.NewRequest(http.MethodGet, "/", nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	dora := res.Token
	k := newSoftKey(t)
	if rec := p.register(t, dora, k, "Phone"); rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	items := p.list(t, dora)
	path := fmt.Sprintf("/api/v1/me/passkeys/%d", items[0].ID)
	if rec := p.do(http.MethodDelete, path, "", withCookie(dora)); rec.Code != http.StatusConflict || errorCode(t, rec) != CodeLastSignInMethod {
		t.Fatalf("delete only passkey = %d %s", rec.Code, rec.Body)
	}
	// A second passkey makes the first deletable.
	if rec := p.register(t, dora, newSoftKey(t), "Key"); rec.Code != http.StatusCreated {
		t.Fatalf("register second = %d %s", rec.Code, rec.Body)
	}
	if rec := p.do(http.MethodDelete, path, "", withCookie(dora)); rec.Code != http.StatusNoContent {
		t.Errorf("delete one of two = %d %s", rec.Code, rec.Body)
	}
	// It signs in with the remaining one... and the lockout notice counts
	// admins with a passkey.
	var m AuthMethodsResponse
	_ = json.Unmarshal(p.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	if len(m.Methods) != 1 || m.Methods[0].ID != config.MethodPasskey || !m.AdminLockedOut {
		t.Errorf("methods = %+v", m)
	}
	admin, _ := p.db.Read.GetUserByUsername(ctx, "admin")
	ares, err := p.svc.SignIn(ctx, admin.ID, config.MethodPassword, p.svc.ClientIP(httptest.NewRequest(http.MethodGet, "/", nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	if rec := p.register(t, ares.Token, newSoftKey(t), ""); rec.Code != http.StatusCreated {
		t.Fatalf("admin register = %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(p.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	if m.AdminLockedOut {
		t.Error("admin with a passkey reported locked out")
	}
}

func TestPasskeyIdentityUnlinkCountsPasskeys(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPasskey, config.MethodGoogle)
	ctx := context.Background()
	u, err := p.us.CreateFromEmail(ctx, users.EmailSignupInput{Email: "eve@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.svc.LinkIdentity(ctx, u.ID, "google", "g-eve", "eve@gmail.com"); err != nil {
		t.Fatal(err)
	}
	res, err := p.svc.SignIn(ctx, u.ID, config.MethodGoogle, p.svc.ClientIP(httptest.NewRequest(http.MethodGet, "/", nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	s := withCookie(res.Token)
	if rec := p.register(t, res.Token, newSoftKey(t), ""); rec.Code != http.StatusCreated {
		t.Fatalf("register = %d %s", rec.Code, rec.Body)
	}
	// Google is not available here (no provider), so the identity never
	// counted; the passkey is a way in, so unlinking is allowed.
	var ids IdentitiesResponse
	_ = json.Unmarshal(p.do(http.MethodGet, "/api/v1/me/identities", "", s).Body.Bytes(), &ids)
	if len(ids.Items) != 1 {
		t.Fatalf("identities = %+v", ids)
	}
	if rec := p.do(http.MethodDelete, fmt.Sprintf("/api/v1/me/identities/%d", ids.Items[0].ID), "", s); rec.Code != http.StatusNoContent {
		t.Errorf("unlink with a passkey left = %d %s", rec.Code, rec.Body)
	}
}

func TestPasskeyMethodOff(t *testing.T) {
	p := newPasskeyEnv(t, config.MethodPassword)
	admin := newSession(p.do(http.MethodPost, "/api/v1/auth/login", goodLogin))
	for _, tc := range []struct{ path, session string }{
		{"/api/v1/auth/passkey/start", ""},
		{"/api/v1/auth/passkey/finish", ""},
		{"/api/v1/me/passkeys/register/start", admin},
		{"/api/v1/me/passkeys/register/finish", admin},
	} {
		var opts []reqOpt
		if tc.session != "" {
			opts = append(opts, withCookie(tc.session))
		}
		if rec := p.do(http.MethodPost, tc.path, `{}`, opts...); rec.Code != http.StatusForbidden || errorCode(t, rec) != CodeMethodDisabled {
			t.Errorf("%s = %d %s", tc.path, rec.Code, rec.Body)
		}
	}
	var m AuthMethodsResponse
	_ = json.Unmarshal(p.do(http.MethodGet, "/api/v1/auth/methods", "").Body.Bytes(), &m)
	for _, x := range m.Methods {
		if x.ID == config.MethodPasskey {
			t.Error("passkey offered while off")
		}
	}
	// Listing still works.
	if items := p.list(t, admin); len(items) != 0 {
		t.Errorf("list = %+v", items)
	}
}
