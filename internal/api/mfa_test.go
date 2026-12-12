package api

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"

	"github.com/burnacid/minio-manager/internal/session"
	"github.com/burnacid/minio-manager/internal/store"
	"github.com/burnacid/minio-manager/internal/totp"
)

const testOrigin = "http://localhost"

var b64 = base64.RawURLEncoding

// ---------- software authenticator ----------

type softKey struct {
	id      []byte
	key     *ecdsa.PrivateKey
	prfSeed []byte // nil: authenticator without PRF support
	count   uint32
	handle  []byte // user handle
}

func newSoftKey(prf bool) *softKey {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	sk := &softKey{id: make([]byte, 16), key: k}
	_, _ = rand.Read(sk.id)
	if prf {
		sk.prfSeed = make([]byte, 32)
		_, _ = rand.Read(sk.prfSeed)
	}
	return sk
}

func (k *softKey) prf(salt []byte) []byte {
	m := hmac.New(sha256.New, k.prfSeed)
	m.Write(salt)
	return m.Sum(nil)
}

func clientData(typ, challenge string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": testOrigin, "crossOrigin": false})
	return b
}

func authData(flags byte, count uint32, attested []byte) []byte {
	h := sha256.Sum256([]byte("localhost"))
	var c [4]byte
	binary.BigEndian.PutUint32(c[:], count)
	out := append(h[:], flags)
	out = append(out, c[:]...)
	return append(out, attested...)
}

// options is the relevant subset of the server's WebAuthn options JSON.
type options struct {
	Ceremony string `json:"ceremony"`
	Options  struct {
		PublicKey struct {
			Challenge  string              `json:"challenge"`
			User       struct{ ID string } `json:"user"`
			Extensions struct {
				PRF *struct {
					Eval struct{ First string } `json:"eval"`
				} `json:"prf"`
			} `json:"extensions"`
		} `json:"publicKey"`
	} `json:"options"`
}

func (k *softKey) create(t *testing.T, o options, returnPRF bool) json.RawMessage {
	k.handle, _ = b64.DecodeString(o.Options.PublicKey.User.ID)
	x, y := k.key.PublicKey.X.Bytes(), k.key.PublicKey.Y.Bytes()
	cose, _ := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pad32(x), -3: pad32(y)})
	att := make([]byte, 16) // AAGUID
	att = binary.BigEndian.AppendUint16(att, uint16(len(k.id)))
	att = append(att, k.id...)
	att = append(att, cose...)
	ad := authData(0x01|0x04|0x40, k.count, att) // UP, UV, AT
	ao, _ := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": ad})
	ext := map[string]any{}
	if k.prfSeed != nil {
		prf := map[string]any{"enabled": true}
		if returnPRF && o.Options.PublicKey.Extensions.PRF != nil {
			salt, _ := b64.DecodeString(o.Options.PublicKey.Extensions.PRF.Eval.First)
			prf["results"] = map[string]string{"first": b64.EncodeToString(k.prf(salt))}
		}
		ext["prf"] = prf
	}
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", o.Options.PublicKey.Challenge)),
			"attestationObject": b64.EncodeToString(ao),
			"transports":        []string{"internal"},
		},
		"clientExtensionResults": ext,
	})
	return b
}

func (k *softKey) get(t *testing.T, o options) json.RawMessage {
	k.count++
	ad := authData(0x01|0x04, k.count, nil)
	cd := clientData("webauthn.get", o.Options.PublicKey.Challenge)
	h := sha256.Sum256(cd)
	sig, err := ecdsa.SignASN1(rand.Reader, k.key, sha256Sum(append(append([]byte{}, ad...), h[:]...)))
	if err != nil {
		t.Fatal(err)
	}
	ext := map[string]any{}
	if k.prfSeed != nil && o.Options.PublicKey.Extensions.PRF != nil {
		salt, _ := b64.DecodeString(o.Options.PublicKey.Extensions.PRF.Eval.First)
		ext["prf"] = map[string]any{"results": map[string]string{"first": b64.EncodeToString(k.prf(salt))}}
	}
	b, _ := json.Marshal(map[string]any{
		"id": b64.EncodeToString(k.id), "rawId": b64.EncodeToString(k.id), "type": "public-key",
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(ad),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(k.handle),
		},
		"clientExtensionResults": ext,
	})
	return b
}

func sha256Sum(b []byte) []byte { h := sha256.Sum256(b); return h[:] }

func pad32(b []byte) []byte {
	if len(b) >= 32 {
		return b
	}
	return append(make([]byte, 32-len(b)), b...)
}

// ---------- HTTP helpers ----------

type client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, base, &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any, out any) int {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("X-Requested-With", "minio-manager")
	req.Header.Set("Origin", testOrigin)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(b, out)
	}
	if resp.StatusCode >= 400 && testing.Verbose() {
		c.t.Logf("%s %s -> %d %s", method, path, resp.StatusCode, b)
	}
	return resp.StatusCode
}

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sessions := session.NewStore(time.Hour)
	t.Cleanup(sessions.Close)
	srv := httptest.NewServer(New(Config{SessionTTL: time.Hour, SetupToken: "tok"}, sessions, db, nil))
	t.Cleanup(srv.Close)
	return srv, db
}

func expect(t *testing.T, name string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d", name, got, want)
	}
}

// ---------- the test ----------

func TestMFAAndPasskeys(t *testing.T) {
	srv, db := newTestServer(t)
	a := newClient(t, srv.URL)
	expect(t, "setup", a.do("POST", "/api/app/setup", map[string]string{"token": "tok", "username": "alice", "password": "alice-password"}, nil), 200)

	// A saved server whose secret is encrypted with alice's data key. The fake
	// MinIO denies everything at once: we only check that the secret decrypts
	// (a decrypt failure gives 409 before MinIO is contacted).
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `<Error><Code>AccessDenied</Code><Message>denied</Message></Error>`)
	}))
	t.Cleanup(fake.Close)
	var sv struct{ ID string }
	expect(t, "add server", a.do("POST", "/api/app/servers", map[string]any{"name": "x", "endpoint": fake.URL, "accessKey": "ak", "secretKey": "sk", "skipCheck": true}, &sv), 200)
	decrypts := func(c *client) bool {
		var e struct{ Error string }
		st := c.do("GET", "/api/s/"+sv.ID+"/users", nil, &e)
		return st != http.StatusConflict && st != http.StatusUnauthorized
	}

	// --- TOTP ---
	var setup struct{ Secret, URI string }
	expect(t, "totp setup", a.do("POST", "/api/app/me/totp/setup", nil, &setup), 200)
	secret, _ := totp.DecodeSecret(setup.Secret)
	expect(t, "totp wrong code", a.do("POST", "/api/app/me/totp/enable", map[string]string{"code": "000000"}, nil), 400)
	var en struct{ RecoveryCodes []string }
	expect(t, "totp enable", a.do("POST", "/api/app/me/totp/enable", map[string]string{"code": totp.Code(secret, totp.Counter(time.Now()))}, &en), 200)
	if len(en.RecoveryCodes) != 10 {
		t.Fatalf("want 10 recovery codes, got %v", en.RecoveryCodes)
	}

	// Password login now needs a second step.
	b := newClient(t, srv.URL)
	var lr struct {
		MFARequired bool `json:"mfaRequired"`
		Methods     struct{ TOTP, Passkey, Recovery bool }
	}
	expect(t, "password login", b.do("POST", "/api/app/login", map[string]string{"username": "alice", "password": "alice-password"}, &lr), 200)
	if !lr.MFARequired || !lr.Methods.TOTP || lr.Methods.Passkey || !lr.Methods.Recovery {
		t.Fatalf("unexpected login response %+v", lr)
	}
	expect(t, "no session before 2nd factor", b.do("GET", "/api/app/me", nil, nil), 401)
	expect(t, "replayed enable code", b.do("POST", "/api/app/login/mfa", map[string]string{"method": "totp", "code": totp.Code(secret, totp.Counter(time.Now()))}, nil), 400)
	expect(t, "recovery code", b.do("POST", "/api/app/login/mfa", map[string]string{"method": "recovery", "code": en.RecoveryCodes[0]}, nil), 200)
	if !decrypts(b) {
		t.Fatal("secret not readable after MFA login")
	}
	c := newClient(t, srv.URL)
	c.do("POST", "/api/app/login", map[string]string{"username": "alice", "password": "alice-password"}, nil)
	expect(t, "used recovery code", c.do("POST", "/api/app/login/mfa", map[string]string{"method": "recovery", "code": en.RecoveryCodes[0]}, nil), 400)
	expect(t, "next totp step", c.do("POST", "/api/app/login/mfa", map[string]string{"method": "totp", "code": totp.Code(secret, totp.Counter(time.Now())+1)}, nil), 200)

	// Too many wrong codes discards the pending login.
	d := newClient(t, srv.URL)
	d.do("POST", "/api/app/login", map[string]string{"username": "alice", "password": "alice-password"}, nil)
	for i := 0; i < 4; i++ {
		expect(t, "wrong code", d.do("POST", "/api/app/login/mfa", map[string]string{"method": "totp", "code": "000000"}, nil), 400)
	}
	expect(t, "5th wrong code ends login", d.do("POST", "/api/app/login/mfa", map[string]string{"method": "totp", "code": "000000"}, nil), 401)
	expect(t, "pending gone", d.do("POST", "/api/app/login/mfa", map[string]string{"method": "recovery", "code": en.RecoveryCodes[1]}, nil), 401)

	// --- passkey with PRF: passwordless ---
	key := newSoftKey(true)
	var o options
	expect(t, "register begin", a.do("POST", "/api/app/me/passkeys/begin", nil, fresh(&o)), 200)
	var reg struct {
		Passkey struct {
			ID           string
			Passwordless bool
		}
		NeedsUnlock   bool
		RecoveryCodes []string
	}
	expect(t, "register finish", a.do("POST", "/api/app/me/passkeys/finish", map[string]any{"ceremony": o.Ceremony, "name": "Laptop", "credential": key.create(t, o, true)}, &reg), 200)
	if !reg.Passkey.Passwordless || reg.NeedsUnlock || len(reg.RecoveryCodes) != 0 {
		t.Fatalf("unexpected registration %+v", reg)
	}
	expect(t, "ceremony is single use", a.do("POST", "/api/app/me/passkeys/finish", map[string]any{"ceremony": o.Ceremony, "credential": key.create(t, o, true)}, nil), 400)

	p := newClient(t, srv.URL)
	expect(t, "passwordless begin", p.do("POST", "/api/app/login/passkey/begin", nil, fresh(&o)), 200)
	var me struct{ Username string }
	expect(t, "passwordless finish", p.do("POST", "/api/app/login/passkey/finish", map[string]any{"ceremony": o.Ceremony, "credential": key.get(t, o)}, &me), 200)
	if me.Username != "alice" || !decrypts(p) {
		t.Fatal("passwordless login did not unlock the data key")
	}

	// Passkey as second factor after the password.
	q := newClient(t, srv.URL)
	q.do("POST", "/api/app/login", map[string]string{"username": "alice", "password": "alice-password"}, &lr)
	if !lr.Methods.Passkey {
		t.Fatal("passkey not offered as second factor")
	}
	expect(t, "mfa passkey begin", q.do("POST", "/api/app/login/mfa/passkey/begin", nil, fresh(&o)), 200)
	expect(t, "mfa passkey finish", q.do("POST", "/api/app/login/mfa/passkey/finish", map[string]any{"ceremony": o.Ceremony, "credential": key.get(t, o)}, nil), 200)
	if !decrypts(q) {
		t.Fatal("secret not readable after passkey 2FA")
	}

	// --- passkey without PRF: second factor only ---
	key2 := newSoftKey(false)
	expect(t, "register2 begin", a.do("POST", "/api/app/me/passkeys/begin", nil, fresh(&o)), 200)
	expect(t, "register2 finish", a.do("POST", "/api/app/me/passkeys/finish", map[string]any{"ceremony": o.Ceremony, "name": "YubiKey", "credential": key2.create(t, o, false)}, &reg), 200)
	if reg.Passkey.Passwordless || reg.NeedsUnlock {
		t.Fatalf("non-PRF key should be 2FA only: %+v", reg)
	}
	r := newClient(t, srv.URL)
	r.do("POST", "/api/app/login/passkey/begin", nil, fresh(&o))
	expect(t, "passwordless with 2FA-only key refused", r.do("POST", "/api/app/login/passkey/finish", map[string]any{"ceremony": o.Ceremony, "credential": key2.get(t, o)}, nil), 400)

	// --- PRF supported but not returned at creation: unlock step ---
	key3 := newSoftKey(true)
	a.do("POST", "/api/app/me/passkeys/begin", nil, fresh(&o))
	expect(t, "register3 finish", a.do("POST", "/api/app/me/passkeys/finish", map[string]any{"ceremony": o.Ceremony, "name": "Phone", "credential": key3.create(t, o, false)}, &reg), 200)
	if reg.Passkey.Passwordless || !reg.NeedsUnlock {
		t.Fatalf("expected needsUnlock: %+v", reg)
	}
	expect(t, "unlock begin", a.do("POST", "/api/app/me/passkeys/"+reg.Passkey.ID+"/unlock/begin", nil, fresh(&o)), 200)
	var unl struct{ Passwordless bool }
	expect(t, "unlock finish", a.do("POST", "/api/app/me/passkeys/"+reg.Passkey.ID+"/unlock/finish", map[string]any{"ceremony": o.Ceremony, "credential": key3.get(t, o)}, &unl), 200)
	if !unl.Passwordless {
		t.Fatal("unlock did not enable passwordless")
	}
	s3 := newClient(t, srv.URL)
	s3.do("POST", "/api/app/login/passkey/begin", nil, fresh(&o))
	expect(t, "passwordless after unlock", s3.do("POST", "/api/app/login/passkey/finish", map[string]any{"ceremony": o.Ceremony, "credential": key3.get(t, o)}, nil), 200)

	// Unknown passkey.
	stranger := newSoftKey(true)
	stranger.handle = []byte("nobody")
	x := newClient(t, srv.URL)
	x.do("POST", "/api/app/login/passkey/begin", nil, fresh(&o))
	expect(t, "unknown passkey", x.do("POST", "/api/app/login/passkey/finish", map[string]any{"ceremony": o.Ceremony, "credential": stranger.get(t, o)}, nil), 401)

	// Security overview, rename, removal needs password.
	var sec struct {
		TOTP              bool
		RecoveryRemaining int
		Passkeys          []struct {
			ID, Name     string
			Passwordless bool
		}
	}
	expect(t, "security", a.do("GET", "/api/app/me/security", nil, &sec), 200)
	if !sec.TOTP || sec.RecoveryRemaining != 9 || len(sec.Passkeys) != 3 {
		t.Fatalf("unexpected security %+v", sec)
	}
	expect(t, "rename", a.do("PUT", "/api/app/me/passkeys/"+sec.Passkeys[1].ID, map[string]string{"name": "Renamed"}, nil), 200)
	expect(t, "delete needs password", a.do("DELETE", "/api/app/me/passkeys/"+sec.Passkeys[1].ID, map[string]string{"password": "wrong"}, nil), 400)
	expect(t, "delete passkey", a.do("DELETE", "/api/app/me/passkeys/"+sec.Passkeys[1].ID, map[string]string{"password": "alice-password"}, nil), 200)

	// --- enforcement ---
	expect(t, "require mfa", a.do("PUT", "/api/app/settings", map[string]bool{"requireMfa": true}, nil), 200)
	expect(t, "create bob", a.do("POST", "/api/app/users", map[string]any{"username": "bob", "password": "bob-password"}, nil), 200)
	bob := newClient(t, srv.URL)
	var bobMe struct {
		MFASetupRequired bool `json:"mfaSetupRequired"`
	}
	expect(t, "bob login", bob.do("POST", "/api/app/login", map[string]string{"username": "bob", "password": "bob-password"}, &bobMe), 200)
	if !bobMe.MFASetupRequired {
		t.Fatal("bob should have to set up MFA")
	}
	expect(t, "bob blocked", bob.do("GET", "/api/app/servers", nil, nil), 403)
	expect(t, "bob me allowed", bob.do("GET", "/api/app/me", nil, nil), 200)
	expect(t, "bob totp setup allowed", bob.do("POST", "/api/app/me/totp/setup", nil, &setup), 200)
	bs, _ := totp.DecodeSecret(setup.Secret)
	expect(t, "bob totp enable", bob.do("POST", "/api/app/me/totp/enable", map[string]string{"code": totp.Code(bs, totp.Counter(time.Now()))}, nil), 200)
	expect(t, "bob unblocked", bob.do("GET", "/api/app/servers", nil, nil), 200)
	expect(t, "bob cannot remove last factor", bob.do("DELETE", "/api/app/me/totp", map[string]string{"password": "bob-password"}, nil), 409)

	// Admin MFA reset and password reset clear factors.
	bobUser, _ := db.UserByName("bob")
	expect(t, "admin resets bob mfa", a.do("DELETE", "/api/app/users/"+bobUser.ID+"/mfa", nil, nil), 200)
	bobUser, _ = db.UserByName("bob")
	if bobUser.HasMFA() || len(bobUser.RecoveryHashes) != 0 {
		t.Fatal("mfa not reset")
	}
	alice, _ := db.UserByName("alice")
	expect(t, "cannot reset own mfa as admin", a.do("DELETE", "/api/app/users/"+alice.ID+"/mfa", nil, nil), 400)
	expect(t, "non-admin cannot change settings", bob.do("PUT", "/api/app/settings", map[string]bool{"requireMfa": false}, nil), 403)
	expect(t, "create carol", a.do("POST", "/api/app/users", map[string]any{"username": "carol", "password": "carol-password"}, nil), 200)
	carol, _ := db.UserByName("carol")
	_ = db.UpdateUser(carol.ID, func(u *store.User) error { u.TOTPSecretEnc = []byte("x"); return nil })
	expect(t, "reset carol password", a.do("PUT", "/api/app/users/"+carol.ID+"/password", map[string]string{"password": "carol-new-password"}, nil), 200)
	carol, _ = db.UserByName("carol")
	if carol.HasMFA() {
		t.Fatal("password reset should clear MFA")
	}

	// Nothing sensitive in plain text on disk.
	raw, _ := json.Marshal(db.Users())
	for _, rc := range en.RecoveryCodes {
		if bytes.Contains(raw, []byte(rc)) {
			t.Fatal("recovery code stored in plain text")
		}
	}
	if bytes.Contains(raw, []byte(setup.Secret)) {
		t.Fatal("totp secret stored in plain text")
	}
}

func TestWebAuthnOriginChecks(t *testing.T) {
	s := &Server{cfg: Config{PublicURL: "https://mm.example.com"}}
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	if _, err := s.webAuthn(req); err == nil {
		t.Fatal("mismatching origin accepted")
	}
	req.Header.Set("Origin", "https://mm.example.com")
	if _, err := s.webAuthn(req); err != nil {
		t.Fatal(err)
	}
	s2 := &Server{}
	if _, err := s2.webAuthn(httptest.NewRequest("POST", "/", nil)); err == nil {
		t.Fatal("no origin and no PUBLIC_URL accepted")
	}
}

// fresh resets o so fields of a previous response do not leak into the next.
func fresh(o *options) *options { *o = options{}; return o }
