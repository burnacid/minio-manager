package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/burnacid/minio-manager/internal/store"
	"github.com/burnacid/minio-manager/internal/totp"
	"github.com/burnacid/minio-manager/internal/vault"
)

const (
	pendingCookie   = "mm_mfa"
	pendingTTL      = 5 * time.Minute
	ceremonyTTL     = 5 * time.Minute
	maxMFAAttempts  = 5
	recoveryCodeLen = 10
	recoveryCount   = 10
)

// prfSalt is the fixed PRF input; the output is still unique per passkey.
var prfSalt = func() []byte { h := sha256.Sum256([]byte("minio-manager/passkey-prf/v1")); return h[:] }()

// ---------- short-lived server-side state ----------

// pendingLogin is a password-verified login waiting for its second factor.
type pendingLogin struct {
	userID   string
	dek      []byte
	expires  time.Time
	attempts int
}

// ceremony is an in-progress WebAuthn registration or assertion.
type ceremony struct {
	kind      string // register | unlock | passwordless | mfa
	userID    string
	sessionID string // app session (register, unlock)
	pendingID string // pending login (mfa)
	credID    []byte // unlock: the passkey being set up
	data      webauthn.SessionData
	expires   time.Time
}

type totpSetup struct {
	secret  []byte
	expires time.Time
}

type ephemeral struct {
	mu         sync.Mutex
	pending    map[string]*pendingLogin
	ceremonies map[string]*ceremony
	totp       map[string]totpSetup // by app session ID
}

func newEphemeral() *ephemeral {
	return &ephemeral{pending: map[string]*pendingLogin{}, ceremonies: map[string]*ceremony{}, totp: map[string]totpSetup{}}
}

// sweep removes expired entries; caller holds mu.
func (e *ephemeral) sweep() {
	now := time.Now()
	for k, p := range e.pending {
		if now.After(p.expires) {
			vault.Zero(p.dek)
			delete(e.pending, k)
		}
	}
	for k, c := range e.ceremonies {
		if now.After(c.expires) {
			delete(e.ceremonies, k)
		}
	}
	for k, t := range e.totp {
		if now.After(t.expires) {
			delete(e.totp, k)
		}
	}
}

func newToken() string { return hex.EncodeToString(vault.Random(24)) }

func (e *ephemeral) addPending(p *pendingLogin) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sweep()
	id := newToken()
	e.pending[id] = p
	return id
}

func (e *ephemeral) getPending(id string) *pendingLogin {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.pending[id]
	if p == nil || time.Now().After(p.expires) {
		return nil
	}
	return p
}

// failPending counts a failed attempt; returns false when the login is discarded.
func (e *ephemeral) failPending(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.pending[id]
	if p == nil {
		return false
	}
	p.attempts++
	if p.attempts >= maxMFAAttempts {
		vault.Zero(p.dek)
		delete(e.pending, id)
		return false
	}
	return true
}

func (e *ephemeral) dropPending(id string) {
	e.mu.Lock()
	if p := e.pending[id]; p != nil {
		vault.Zero(p.dek)
	}
	delete(e.pending, id)
	e.mu.Unlock()
}

func (e *ephemeral) addCeremony(c *ceremony) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.sweep()
	c.expires = time.Now().Add(ceremonyTTL)
	id := newToken()
	e.ceremonies[id] = c
	return id
}

// takeCeremony returns and removes a ceremony of the given kind (single use).
func (e *ephemeral) takeCeremony(id, kind string) *ceremony {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.ceremonies[id]
	delete(e.ceremonies, id)
	if c == nil || c.kind != kind || time.Now().After(c.expires) {
		return nil
	}
	return c
}

func (e *ephemeral) setTOTP(sessionID string, secret []byte) {
	e.mu.Lock()
	e.sweep()
	e.totp[sessionID] = totpSetup{secret, time.Now().Add(10 * time.Minute)}
	e.mu.Unlock()
}

func (e *ephemeral) getTOTP(sessionID string) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.totp[sessionID]
	if !ok || time.Now().After(t.expires) {
		return nil
	}
	return t.secret
}

func (e *ephemeral) dropTOTP(sessionID string) {
	e.mu.Lock()
	delete(e.totp, sessionID)
	e.mu.Unlock()
}

// ---------- WebAuthn plumbing ----------

type waUser struct{ u *store.User }

func (w waUser) WebAuthnID() []byte          { return w.u.WebAuthnID }
func (w waUser) WebAuthnName() string        { return w.u.Username }
func (w waUser) WebAuthnDisplayName() string { return w.u.Username }
func (w waUser) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, 0, len(w.u.Passkeys))
	for _, p := range w.u.Passkeys {
		out = append(out, p.Credential)
	}
	return out
}

// webAuthn builds the relying-party configuration for this request. The RP ID
// and origin come from PUBLIC_URL, or else from the browser's Origin header.
func (s *Server) webAuthn(r *http.Request) (*webauthn.WebAuthn, error) {
	reqOrigin := strings.TrimRight(r.Header.Get("Origin"), "/")
	origin := s.cfg.PublicURL
	if origin == "" {
		origin = reqOrigin
	} else if reqOrigin != "" && !strings.EqualFold(reqOrigin, origin) {
		return nil, errors.New("this page is opened at " + reqOrigin + " but PUBLIC_URL is " + origin + "; passkeys only work at PUBLIC_URL")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("cannot determine the address of this site for passkeys; set PUBLIC_URL")
	}
	return webauthn.New(&webauthn.Config{
		RPID:          u.Hostname(),
		RPDisplayName: "MinIO Manager",
		RPOrigins:     []string{u.Scheme + "://" + u.Host},
	})
}

func passkeyID(c *webauthn.Credential) string { return base64.RawURLEncoding.EncodeToString(c.ID) }

func prfOutput(ext protocol.AuthenticationExtensionsClientOutputs) []byte {
	if ext.PRF == nil || ext.PRF.Results == nil || len(ext.PRF.Results.First) < 32 {
		return nil
	}
	return ext.PRF.Results.First
}

func prfEnabled(ext protocol.AuthenticationExtensionsClientOutputs) bool {
	return ext.PRF != nil && ((ext.PRF.Enabled != nil && *ext.PRF.Enabled) || ext.PRF.Results != nil)
}

func dekAAD(userID string) []byte { return []byte(userID + "|passkey-dek") }

func wrapWithPRF(userID string, prf, dek []byte) ([]byte, error) {
	return vault.Seal(vault.PRFKey(prf), dek, dekAAD(userID))
}

func unwrapWithPRF(userID string, prf, wrapped []byte) ([]byte, error) {
	return vault.Open(vault.PRFKey(prf), wrapped, dekAAD(userID))
}

// touchPasskey stores the updated authenticator state (sign counter, flags)
// after a successful assertion, and optionally a new wrapped data key.
func (s *Server) touchPasskey(userID string, cred *webauthn.Credential, wrapped []byte) error {
	return s.db.UpdateUser(userID, func(u *store.User) error {
		for i := range u.Passkeys {
			if bytes.Equal(u.Passkeys[i].Credential.ID, cred.ID) {
				u.Passkeys[i].Credential = *cred
				u.Passkeys[i].LastUsedAt = time.Now().UTC()
				if wrapped != nil {
					u.Passkeys[i].WrappedDEK = wrapped
				}
				return nil
			}
		}
		return store.ErrNotFound
	})
}

func findPasskey(u *store.User, id []byte) *store.Passkey {
	for i := range u.Passkeys {
		if bytes.Equal(u.Passkeys[i].Credential.ID, id) {
			return &u.Passkeys[i]
		}
	}
	return nil
}

// ---------- recovery codes ----------

const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func normaliseRecovery(code string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

func hashRecovery(code string) string {
	h := sha256.Sum256([]byte(normaliseRecovery(code)))
	return hex.EncodeToString(h[:])
}

// newRecoveryCodes returns codes to show once and their hashes to store.
func newRecoveryCodes() (codes, hashes []string) {
	for range recoveryCount {
		b := vault.Random(recoveryCodeLen)
		var sb strings.Builder
		for i, x := range b {
			if i == recoveryCodeLen/2 {
				sb.WriteByte('-')
			}
			sb.WriteByte(recoveryAlphabet[int(x)%len(recoveryAlphabet)])
		}
		codes = append(codes, sb.String())
		hashes = append(hashes, hashRecovery(sb.String()))
	}
	return
}

// ---------- login: second step ----------

type mfaMethods struct {
	TOTP     bool `json:"totp"`
	Passkey  bool `json:"passkey"`
	Recovery bool `json:"recovery"`
}

// beginSecondFactor parks a password-verified login until the second factor.
func (s *Server) beginSecondFactor(w http.ResponseWriter, u *store.User, dek []byte) {
	id := s.eph.addPending(&pendingLogin{userID: u.ID, dek: append([]byte(nil), dek...), expires: time.Now().Add(pendingTTL)})
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: id, Path: "/api/app/login", HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: int(pendingTTL.Seconds())})
	writeJSON(w, http.StatusOK, map[string]any{
		"mfaRequired": true,
		"methods":     mfaMethods{TOTP: len(u.TOTPSecretEnc) > 0, Passkey: len(u.Passkeys) > 0, Recovery: len(u.RecoveryHashes) > 0},
	})
}

func clearPendingCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: pendingCookie, Value: "", Path: "/api/app/login", MaxAge: -1, HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode})
}

func (s *Server) pendingFrom(r *http.Request) (string, *pendingLogin, *store.User) {
	c, err := r.Cookie(pendingCookie)
	if err != nil {
		return "", nil, nil
	}
	p := s.eph.getPending(c.Value)
	if p == nil {
		return "", nil, nil
	}
	u, err := s.db.User(p.userID)
	if err != nil {
		return "", nil, nil
	}
	return c.Value, p, u
}

const pendingExpired = "Your sign-in has expired. Enter your username and password again."

// completeLogin finishes a pending login: creates the session.
func (s *Server) completeLogin(w http.ResponseWriter, pendingID string, p *pendingLogin, u *store.User) {
	if err := s.startSession(w, u, p.dek); err != nil {
		fail(w, err)
		return
	}
	s.eph.dropPending(pendingID)
	clearPendingCookie(w, s.cfg.CookieSecure)
	s.limiter.resetUser(u.Username)
	writeJSON(w, http.StatusOK, s.appMe(u))
}

func (s *Server) failSecondFactor(w http.ResponseWriter, pendingID string, msg string) {
	if !s.eph.failPending(pendingID) {
		writeError(w, http.StatusUnauthorized, "Too many wrong codes. "+pendingExpired)
		return
	}
	writeError(w, http.StatusBadRequest, msg)
}

// handleLoginCode verifies an authenticator-app or recovery code.
func (s *Server) handleLoginCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Method string `json:"method"` // totp | recovery
		Code   string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pid, p, u := s.pendingFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, pendingExpired)
		return
	}
	switch req.Method {
	case "totp":
		if len(u.TOTPSecretEnc) == 0 {
			writeError(w, http.StatusBadRequest, "no authenticator app is set up")
			return
		}
		secret, err := vault.Open(p.dek, u.TOTPSecretEnc, []byte(u.ID+"|totp"))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read the authenticator secret")
			return
		}
		n, okCode := totp.Verify(secret, req.Code, time.Now(), u.TOTPLastCounter)
		vault.Zero(secret)
		if !okCode {
			s.failSecondFactor(w, pid, "Wrong or expired code.")
			return
		}
		replay := false
		if err := s.db.UpdateUser(u.ID, func(x *store.User) error {
			if n <= x.TOTPLastCounter { // used concurrently
				replay = true
				return nil
			}
			x.TOTPLastCounter = n
			return nil
		}); err != nil || replay {
			s.failSecondFactor(w, pid, "Wrong or expired code.")
			return
		}
	case "recovery":
		h := hashRecovery(req.Code)
		used := false
		_ = s.db.UpdateUser(u.ID, func(x *store.User) error {
			if i := slices.Index(x.RecoveryHashes, h); i >= 0 {
				x.RecoveryHashes = slices.Delete(x.RecoveryHashes, i, i+1)
				used = true
			}
			return nil
		})
		if !used {
			s.failSecondFactor(w, pid, "Unknown or already used recovery code.")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "unknown method")
		return
	}
	s.completeLogin(w, pid, p, u)
}

func (s *Server) handleLoginMFAPasskeyBegin(w http.ResponseWriter, r *http.Request) {
	pid, p, u := s.pendingFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, pendingExpired)
		return
	}
	if len(u.Passkeys) == 0 {
		writeError(w, http.StatusBadRequest, "no passkey is set up")
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	opts, sd, err := wa.BeginLogin(waUser{u}, webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		fail(w, err)
		return
	}
	id := s.eph.addCeremony(&ceremony{kind: "mfa", userID: u.ID, pendingID: pid, data: *sd})
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": opts})
}

func (s *Server) handleLoginMFAPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pid, p, u := s.pendingFrom(r)
	if p == nil {
		writeError(w, http.StatusUnauthorized, pendingExpired)
		return
	}
	c := s.eph.takeCeremony(req.Ceremony, "mfa")
	if c == nil || c.pendingID != pid || c.userID != u.ID {
		writeError(w, http.StatusBadRequest, "passkey request expired; try again")
		return
	}
	cred, err := s.validateAssertion(r, u, c, req.Credential)
	if err != nil {
		s.failSecondFactor(w, pid, err.Error())
		return
	}
	_ = s.touchPasskey(u.ID, cred, nil)
	s.completeLogin(w, pid, p, u)
}

func (s *Server) validateAssertion(r *http.Request, u *store.User, c *ceremony, raw []byte) (*webauthn.Credential, error) {
	parsed, err := protocol.ParseCredentialRequestResponseBytes(raw)
	if err != nil {
		return nil, errors.New("invalid passkey response")
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		return nil, err
	}
	cred, err := wa.ValidateLogin(waUser{u}, c.data, parsed)
	if err != nil {
		log.Printf("passkey verification failed for %s: %v", u.Username, err)
		return nil, errors.New("passkey verification failed")
	}
	if cred.Authenticator.CloneWarning {
		return nil, errors.New("passkey rejected: its signature counter went backwards (possible cloned key)")
	}
	return cred, nil
}

// ---------- login: passwordless with a passkey ----------

func (s *Server) handlePasskeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	opts, sd, err := wa.BeginDiscoverableLogin(
		webauthn.WithUserVerification(protocol.VerificationRequired),
		webauthn.WithAssertionExtensions(webauthn.WithExtensionPRF(protocol.PRFValues{First: prfSalt})),
	)
	if err != nil {
		fail(w, err)
		return
	}
	id := s.eph.addCeremony(&ceremony{kind: "passwordless", data: *sd})
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": opts})
}

func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	c := s.eph.takeCeremony(req.Ceremony, "passwordless")
	if c == nil {
		writeError(w, http.StatusBadRequest, "passkey request expired; try again")
		return
	}
	key := "passkey|" + clientIP(r)
	if d := s.limiter.wait(key); d > 0 {
		writeError(w, http.StatusTooManyRequests, "too many failed attempts; try again later")
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var found *store.User
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		u, err := s.db.UserByWebAuthnID(userHandle)
		if err != nil {
			return nil, err
		}
		found = u
		return waUser{u}, nil
	}
	_, cred, err := wa.ValidatePasskeyLogin(handler, c.data, parsed)
	if err != nil || found == nil {
		s.limiter.fail(key)
		writeError(w, http.StatusUnauthorized, "This passkey is not registered for any account.")
		return
	}
	if cred.Authenticator.CloneWarning {
		writeError(w, http.StatusUnauthorized, "Passkey rejected: its signature counter went backwards (possible cloned key).")
		return
	}
	pk := findPasskey(found, cred.ID)
	if pk == nil {
		writeError(w, http.StatusUnauthorized, "This passkey is not registered for any account.")
		return
	}
	if len(pk.WrappedDEK) == 0 {
		writeError(w, http.StatusBadRequest, "This passkey only works as a second factor. Sign in with your password.")
		return
	}
	prf := prfOutput(parsed.ClientExtensionResults)
	if prf == nil {
		writeError(w, http.StatusBadRequest, "Your browser or passkey provider did not return the key needed to unlock your saved credentials. Sign in with your password.")
		return
	}
	dek, err := unwrapWithPRF(found.ID, prf, pk.WrappedDEK)
	if err != nil {
		writeError(w, http.StatusBadRequest, "This passkey cannot unlock your saved credentials. Sign in with your password.")
		return
	}
	defer vault.Zero(dek)
	_ = s.touchPasskey(found.ID, cred, nil)
	s.limiter.reset(key)
	if err := s.startSession(w, found, dek); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.appMe(found))
}

// ---------- account security (logged in) ----------

type passkeyDTO struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Passwordless bool       `json:"passwordless"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt,omitempty"`
}

func toPasskeyDTO(p *store.Passkey) passkeyDTO {
	d := passkeyDTO{ID: passkeyID(&p.Credential), Name: p.Name, Passwordless: len(p.WrappedDEK) > 0, CreatedAt: p.CreatedAt}
	if !p.LastUsedAt.IsZero() {
		t := p.LastUsedAt
		d.LastUsedAt = &t
	}
	return d
}

func (s *Server) handleSecurity(w http.ResponseWriter, r *http.Request) {
	u := current(r).user
	pks := []passkeyDTO{}
	for i := range u.Passkeys {
		pks = append(pks, toPasskeyDTO(&u.Passkeys[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"totp":              len(u.TOTPSecretEnc) > 0,
		"recoveryRemaining": len(u.RecoveryHashes),
		"passkeys":          pks,
		"requireMfa":        s.db.Settings().RequireMFA,
	})
}

// checkPassword confirms the current password for sensitive changes.
func (s *Server) checkPassword(w http.ResponseWriter, u *store.User, password string) bool {
	key := "pw|" + u.ID
	if d := s.limiter.wait(key); d > 0 {
		writeError(w, http.StatusTooManyRequests, "too many failed attempts; try again later")
		return false
	}
	dek, okPw := vault.Unlock(u.Creds, password)
	vault.Zero(dek)
	if !okPw {
		s.limiter.fail(key)
		writeError(w, http.StatusBadRequest, "current password is wrong")
		return false
	}
	s.limiter.reset(key)
	return true
}

// ensureRecovery creates recovery codes when the first second factor is added.
func ensureRecovery(u *store.User) []string {
	if len(u.RecoveryHashes) > 0 {
		return nil
	}
	codes, hashes := newRecoveryCodes()
	u.RecoveryHashes = hashes
	return codes
}

func (s *Server) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	if len(cu.user.TOTPSecretEnc) > 0 {
		writeError(w, http.StatusConflict, "an authenticator app is already set up; remove it first")
		return
	}
	secret := vault.Random(20)
	s.eph.setTOTP(cu.sess.ID, secret)
	writeJSON(w, http.StatusOK, map[string]string{"secret": totp.EncodeSecret(secret), "uri": totp.URI("MinIO Manager", cu.user.Username, secret)})
}

func (s *Server) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	secret := s.eph.getTOTP(cu.sess.ID)
	if secret == nil {
		writeError(w, http.StatusBadRequest, "setup expired; start again")
		return
	}
	n, okCode := totp.Verify(secret, req.Code, time.Now(), 0)
	if !okCode {
		writeError(w, http.StatusBadRequest, "Wrong code. Check that your phone's clock is correct and try the current code.")
		return
	}
	dek := cu.sess.DEK()
	enc, err := vault.Seal(dek, secret, []byte(cu.user.ID+"|totp"))
	vault.Zero(dek)
	if err != nil {
		fail(w, err)
		return
	}
	var codes []string
	if err := s.db.UpdateUser(cu.user.ID, func(u *store.User) error {
		u.TOTPSecretEnc, u.TOTPLastCounter = enc, n
		codes = ensureRecovery(u)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.eph.dropTOTP(cu.sess.ID)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

// removeFactor applies fn (which removes a factor) unless MFA is required and
// nothing would be left. Recovery codes go when the last factor goes.
func (s *Server) removeFactor(w http.ResponseWriter, userID string, fn func(u *store.User) bool) {
	required := s.db.Settings().RequireMFA
	refused, missing := false, false
	err := s.db.UpdateUser(userID, func(u *store.User) error {
		c := cpForCheck(u)
		if !fn(c) {
			missing = true
			return nil
		}
		if required && !c.HasMFA() {
			refused = true
			return nil
		}
		*u = *c
		if !u.HasMFA() {
			u.RecoveryHashes = nil
		}
		return nil
	})
	switch {
	case err != nil:
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
	case missing:
		writeError(w, http.StatusNotFound, "not found")
	case refused:
		writeError(w, http.StatusConflict, "Two-factor authentication is required on this server; add another method before removing this one.")
	default:
		ok(w)
	}
}

func cpForCheck(u *store.User) *store.User {
	c := *u
	c.Passkeys = append([]store.Passkey(nil), u.Passkeys...)
	c.RecoveryHashes = append([]string(nil), u.RecoveryHashes...)
	return &c
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) || !s.checkPassword(w, cu.user, req.Password) {
		return
	}
	s.removeFactor(w, cu.user.ID, func(u *store.User) bool {
		if len(u.TOTPSecretEnc) == 0 {
			return false
		}
		u.TOTPSecretEnc, u.TOTPLastCounter = nil, 0
		return true
	})
}

func (s *Server) handleRecoveryRegenerate(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) || !s.checkPassword(w, cu.user, req.Password) {
		return
	}
	if !cu.user.HasMFA() {
		writeError(w, http.StatusBadRequest, "set up an authenticator app or passkey first")
		return
	}
	codes, hashes := newRecoveryCodes()
	if err := s.db.UpdateUser(cu.user.ID, func(u *store.User) error { u.RecoveryHashes = hashes; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

// ---------- passkey registration ----------

func (s *Server) handlePasskeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	u := cu.user
	if len(u.WebAuthnID) == 0 {
		id := vault.Random(32)
		if err := s.db.UpdateUser(u.ID, func(x *store.User) error {
			if len(x.WebAuthnID) == 0 {
				x.WebAuthnID = id
			}
			return nil
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
			return
		}
		u, _ = s.db.User(u.ID)
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var exclude []protocol.CredentialDescriptor
	for i := range u.Passkeys {
		exclude = append(exclude, u.Passkeys[i].Credential.Descriptor())
	}
	opts, sd, err := wa.BeginRegistration(waUser{u},
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			ResidentKey:      protocol.ResidentKeyRequirementRequired,
			UserVerification: protocol.VerificationPreferred,
		}),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(exclude),
		webauthn.WithExtensions(webauthn.WithExtensionPRF(protocol.PRFValues{First: prfSalt})),
	)
	if err != nil {
		fail(w, err)
		return
	}
	id := s.eph.addCeremony(&ceremony{kind: "register", userID: u.ID, sessionID: cu.sess.ID, data: *sd})
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": id, "options": opts})
}

func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Name       string          `json:"name"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	c := s.eph.takeCeremony(req.Ceremony, "register")
	if c == nil || c.userID != cu.user.ID || c.sessionID != cu.sess.ID {
		writeError(w, http.StatusBadRequest, "passkey request expired; try again")
		return
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(req.Credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.db.User(cu.user.ID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not logged in")
		return
	}
	cred, err := wa.CreateCredential(waUser{u}, c.data, parsed)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkey registration failed: "+err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Passkey"
	}
	if len(name) > 64 {
		name = name[:64]
	}
	pk := store.Passkey{Name: name, Credential: *cred, CreatedAt: time.Now().UTC()}
	if prf := prfOutput(parsed.ClientExtensionResults); prf != nil {
		dek := cu.sess.DEK()
		pk.WrappedDEK, err = wrapWithPRF(u.ID, prf, dek)
		vault.Zero(dek)
		if err != nil {
			fail(w, err)
			return
		}
	}
	var codes []string
	if err := s.db.UpdateUser(u.ID, func(x *store.User) error {
		x.Passkeys = append(x.Passkeys, pk)
		codes = ensureRecovery(x)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"passkey":       toPasskeyDTO(&pk),
		"needsUnlock":   len(pk.WrappedDEK) == 0 && prfEnabled(parsed.ClientExtensionResults),
		"recoveryCodes": codes,
	})
}

// Passkeys that support PRF but did not return a value at creation (common)
// need one sign-in with the passkey to enable passwordless login.

func (s *Server) handlePasskeyUnlockBegin(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	id, err := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	pk := findPasskey(cu.user, id)
	if err != nil || pk == nil {
		writeError(w, http.StatusNotFound, "passkey not found")
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	opts, sd, err := wa.BeginLogin(waUser{cu.user},
		webauthn.WithAllowedCredentials([]protocol.CredentialDescriptor{pk.Credential.Descriptor()}),
		webauthn.WithUserVerification(protocol.VerificationRequired),
		webauthn.WithAssertionExtensions(webauthn.WithExtensionPRF(protocol.PRFValues{First: prfSalt})),
	)
	if err != nil {
		fail(w, err)
		return
	}
	cid := s.eph.addCeremony(&ceremony{kind: "unlock", userID: cu.user.ID, sessionID: cu.sess.ID, credID: id, data: *sd})
	writeJSON(w, http.StatusOK, map[string]any{"ceremony": cid, "options": opts})
}

func (s *Server) handlePasskeyUnlockFinish(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Ceremony   string          `json:"ceremony"`
		Credential json.RawMessage `json:"credential"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	c := s.eph.takeCeremony(req.Ceremony, "unlock")
	if c == nil || c.userID != cu.user.ID || c.sessionID != cu.sess.ID {
		writeError(w, http.StatusBadRequest, "passkey request expired; try again")
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(req.Credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	wa, err := s.webAuthn(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cred, err := wa.ValidateLogin(waUser{cu.user}, c.data, parsed)
	if err != nil || !bytes.Equal(cred.ID, c.credID) {
		writeError(w, http.StatusBadRequest, "passkey verification failed")
		return
	}
	prf := prfOutput(parsed.ClientExtensionResults)
	if prf == nil {
		writeJSON(w, http.StatusOK, map[string]any{"passwordless": false})
		return
	}
	dek := cu.sess.DEK()
	wrapped, err := wrapWithPRF(cu.user.ID, prf, dek)
	vault.Zero(dek)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.touchPasskey(cu.user.ID, cred, wrapped); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passwordless": true})
}

func (s *Server) handlePasskeyRename(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		writeError(w, http.StatusBadRequest, "name must be 1-64 characters")
		return
	}
	id, _ := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	err := s.db.UpdateUser(cu.user.ID, func(u *store.User) error {
		if pk := findPasskey(u, id); pk != nil {
			pk.Name = name
			return nil
		}
		return store.ErrNotFound
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "passkey not found")
		return
	}
	ok(w)
}

func (s *Server) handlePasskeyDelete(w http.ResponseWriter, r *http.Request) {
	cu := current(r)
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) || !s.checkPassword(w, cu.user, req.Password) {
		return
	}
	id, _ := base64.RawURLEncoding.DecodeString(r.PathValue("id"))
	s.removeFactor(w, cu.user.ID, func(u *store.User) bool {
		for i := range u.Passkeys {
			if bytes.Equal(u.Passkeys[i].Credential.ID, id) {
				u.Passkeys = slices.Delete(u.Passkeys, i, i+1)
				return true
			}
		}
		return false
	})
}

// ---------- admin: settings and MFA reset ----------

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.db.Settings())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var req store.Settings
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.db.SetSettings(req); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) resetAppUserMFA(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == current(r).user.ID {
		writeError(w, http.StatusBadRequest, "manage your own two-factor methods on your account page")
		return
	}
	if err := s.db.UpdateUser(id, func(u *store.User) error { u.ClearMFA(); return nil }); err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	ok(w)
}
