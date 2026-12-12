package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/minio/madmin-go/v3"

	"github.com/burnacid/minio-manager/internal/changelog"
	"github.com/burnacid/minio-manager/internal/session"
	"github.com/burnacid/minio-manager/internal/store"
	"github.com/burnacid/minio-manager/internal/vault"
)

const minPasswordLen = 10

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$`)

func validateAccount(username, password string) error {
	if !usernameRe.MatchString(username) {
		return errors.New("username must be 1-64 characters: letters, digits, '.', '_', '@' or '-'")
	}
	return validatePassword(password)
}

func validatePassword(password string) error {
	if len(password) < minPasswordLen {
		return fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	if len(password) > 256 {
		return errors.New("password is too long")
	}
	return nil
}

// ---------- login rate limiting ----------

type attempt struct {
	fails int
	until time.Time
	last  time.Time
}

// limiter slows down password guessing per client IP + username.
type limiter struct {
	mu sync.Mutex
	m  map[string]*attempt
}

func newLimiter() *limiter { return &limiter{m: map[string]*attempt{}} }

const freeAttempts = 5

func (l *limiter) wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.m[key]; a != nil {
		if d := time.Until(a.until); d > 0 {
			return d
		}
	}
	return 0
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.m) > 10000 {
		for k, a := range l.m {
			if now.Sub(a.last) > time.Hour {
				delete(l.m, k)
			}
		}
	}
	a := l.m[key]
	if a == nil || now.Sub(a.last) > time.Hour {
		a = &attempt{}
		l.m[key] = a
	}
	a.fails++
	a.last = now
	if a.fails >= freeAttempts {
		d := time.Second << min(a.fails-freeAttempts, 10)
		if d > 15*time.Minute {
			d = 15 * time.Minute
		}
		a.until = now.Add(d)
	}
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.m, key)
	l.mu.Unlock()
}

// resetUser clears login lockouts for a username from every client IP.
func (l *limiter) resetUser(username string) {
	suffix := "|" + strings.ToLower(username)
	l.mu.Lock()
	for k := range l.m {
		if strings.HasSuffix(k, suffix) {
			delete(l.m, k)
		}
	}
	l.mu.Unlock()
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------- session / account ----------

type appMe struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	IsAdmin  bool   `json:"isAdmin"`
	HasMFA   bool   `json:"hasMfa"`
	// MFASetupRequired: MFA is required but not set up; only setup is allowed.
	MFASetupRequired bool `json:"mfaSetupRequired"`
}

func (s *Server) appMe(u *store.User) appMe {
	return appMe{u.ID, u.Username, u.IsAdmin, u.HasMFA(), !u.HasMFA() && s.db.Settings().RequireMFA}
}

func (s *Server) startSession(w http.ResponseWriter, u *store.User, dek []byte) error {
	se, err := s.sessions.Create(u.ID, dek)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    se.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode,
		Expires:  se.ExpiresAt,
	})
	return nil
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"setupRequired": s.db.UserCount() == 0})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.db.UserCount() > 0 {
		writeError(w, http.StatusConflict, "setup is already done; log in instead")
		return
	}
	key := "setup|" + clientIP(r)
	if d := s.limiter.wait(key); d > 0 {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("too many attempts; try again in %d seconds", int(d.Seconds())+1))
		return
	}
	if s.cfg.SetupToken == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(req.Token)), []byte(s.cfg.SetupToken)) != 1 {
		s.limiter.fail(key)
		writeError(w, http.StatusForbidden, "invalid setup token (see the container logs)")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := validateAccount(req.Username, req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	creds, dek, err := vault.NewCredentials(req.Password)
	if err != nil {
		fail(w, err)
		return
	}
	defer vault.Zero(dek)
	u := &store.User{ID: store.NewID(), Username: req.Username, IsAdmin: true, Creds: creds, CreatedAt: time.Now().UTC()}
	if err := s.db.AddUser(u, true); err != nil {
		if errors.Is(err, store.ErrExists) {
			writeError(w, http.StatusConflict, "setup is already done; log in instead")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot save account: "+err.Error())
		return
	}
	s.limiter.reset(key)
	if err := s.startSession(w, u, dek); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.appMe(u))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}
	key := clientIP(r) + "|" + strings.ToLower(req.Username)
	if d := s.limiter.wait(key); d > 0 {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %d seconds", int(d.Seconds())+1))
		return
	}
	u, err := s.db.UserByName(req.Username)
	var dek []byte
	okPw := false
	if err == nil {
		dek, okPw = vault.Unlock(u.Creds, req.Password)
	} else {
		vault.DummyCheck(req.Password)
	}
	if !okPw {
		s.limiter.fail(key)
		writeError(w, http.StatusUnauthorized, "Invalid username or password.")
		return
	}
	defer vault.Zero(dek)
	s.limiter.reset(key)
	if u.HasMFA() {
		s.beginSecondFactor(w, u, dek)
		return
	}
	if err := s.startSession(w, u, dek); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.appMe(u))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.sessions.Delete(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	ok(w)
}

func (s *Server) handleAppMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.appMe(current(r).user))
}

// handleAbout returns the version, project link and changelog. Only for
// logged-in users, so the version is not disclosed to anonymous visitors.
func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	cl := s.cfg.Changelog
	if cl == nil {
		cl = []changelog.Release{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": s.cfg.Version, "repository": s.cfg.Repository, "changelog": cl})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	key := "pw|" + u.user.ID
	if d := s.limiter.wait(key); d > 0 {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts; try again in %d seconds", int(d.Seconds())+1))
		return
	}
	dek, okPw := vault.Unlock(u.user.Creds, req.Current)
	if !okPw {
		s.limiter.fail(key)
		writeError(w, http.StatusBadRequest, "current password is wrong")
		return
	}
	defer vault.Zero(dek)
	s.limiter.reset(key)
	if err := validatePassword(req.New); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	creds, err := vault.Wrap(req.New, dek)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.db.SetPassword(u.user.ID, creds, false); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.sessions.DeleteUser(u.user.ID, u.sess.ID) // log out other browsers
	ok(w)
}

// ---------- saved servers ----------

type serverDTO struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Endpoint   string    `json:"endpoint"`
	SkipVerify bool      `json:"skipVerify"`
	AccessKey  string    `json:"accessKey"`
	HasSecret  bool      `json:"hasSecret"`
	CreatedAt  time.Time `json:"createdAt"`
}

func toServerDTO(sv *store.Server) serverDTO {
	return serverDTO{sv.ID, sv.Name, sv.Endpoint, sv.SkipVerify, sv.AccessKey, len(sv.SecretEnc) > 0, sv.CreatedAt}
}

type serverReq struct {
	ID         string `json:"id"` // only for test: use the stored secret when SecretKey is empty
	Name       string `json:"name"`
	Endpoint   string `json:"endpoint"`
	SkipVerify bool   `json:"skipVerify"`
	AccessKey  string `json:"accessKey"`
	SecretKey  string `json:"secretKey"`
	SkipCheck  bool   `json:"skipCheck"` // save even if the server cannot be reached
}

type testResult struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
	Admin   bool   `json:"admin"`
	Version string `json:"version,omitempty"`
}

// check verifies the credentials against MinIO (read-only).
func (s *Server) check(ctx context.Context, c *session.Conn) testResult {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := c.Admin.AccountInfo(ctx, madmin.AccountOpts{}); err != nil {
		_, msg := classify(err)
		return testResult{Error: msg}
	}
	res := testResult{OK: true}
	if info, err := c.Admin.ServerInfo(ctx); err == nil {
		res.Admin = true
		if len(info.Servers) > 0 {
			res.Version = info.Servers[0].Version
		}
	}
	return res
}

// storedSecret decrypts the stored secret of a server of the current user.
func (s *Server) storedSecret(u *reqUser, sv *store.Server) (string, error) {
	if len(sv.SecretEnc) == 0 {
		return "", errors.New("no stored secret key; enter it")
	}
	dek := u.sess.DEK()
	defer vault.Zero(dek)
	b, err := vault.Open(dek, sv.SecretEnc, secretAAD(u.user.ID, sv.ID))
	if err != nil {
		return "", errors.New("stored secret key cannot be decrypted; enter it again")
	}
	return string(b), nil
}

func (r *serverReq) normalise() error {
	r.Name = strings.TrimSpace(r.Name)
	r.AccessKey = strings.TrimSpace(r.AccessKey)
	if r.Name == "" || len(r.Name) > 100 {
		return errors.New("name is required (max 100 characters)")
	}
	if r.AccessKey == "" {
		return errors.New("access key is required")
	}
	ep, err := parseEndpoint(r.Endpoint)
	if err != nil {
		return err
	}
	r.Endpoint = ep.Display
	return nil
}

func (s *Server) listServers(w http.ResponseWriter, r *http.Request) {
	out := []serverDTO{}
	for _, sv := range s.db.Servers(current(r).user.ID) {
		out = append(out, toServerDTO(sv))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) testServer(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	var req serverReq
	if !readJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		req.Name = "test"
	}
	if err := req.normalise(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	secret := req.SecretKey
	if secret == "" && req.ID != "" {
		sv, err := s.db.Server(u.user.ID, req.ID)
		if err != nil {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
		if secret, err = s.storedSecret(u, sv); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if secret == "" {
		writeError(w, http.StatusBadRequest, "secret key is required")
		return
	}
	c, err := s.dial(req.Endpoint, req.SkipVerify, req.AccessKey, secret)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.check(r.Context(), c))
}

func (s *Server) createServer(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	var req serverReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := req.normalise(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.SecretKey == "" {
		writeError(w, http.StatusBadRequest, "secret key is required")
		return
	}
	if !req.SkipCheck {
		c, err := s.dial(req.Endpoint, req.SkipVerify, req.AccessKey, req.SecretKey)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res := s.check(r.Context(), c); !res.OK {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "Connection check failed: " + res.Error, "checkFailed": true})
			return
		}
	}
	sv := &store.Server{ID: store.NewID(), OwnerID: u.user.ID, Name: req.Name, Endpoint: req.Endpoint, SkipVerify: req.SkipVerify, AccessKey: req.AccessKey, CreatedAt: time.Now().UTC()}
	dek := u.sess.DEK()
	defer vault.Zero(dek)
	enc, err := vault.Seal(dek, []byte(req.SecretKey), secretAAD(u.user.ID, sv.ID))
	if err != nil {
		fail(w, err)
		return
	}
	sv.SecretEnc = enc
	if err := s.db.AddServer(sv); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toServerDTO(sv))
}

func (s *Server) updateServer(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	id := r.PathValue("sid")
	existing, err := s.db.Server(u.user.ID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	var req serverReq
	if !readJSON(w, r, &req) {
		return
	}
	if err := req.normalise(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	secret := req.SecretKey
	if secret == "" {
		if secret, err = s.storedSecret(u, existing); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	connChanged := req.Endpoint != existing.Endpoint || req.SkipVerify != existing.SkipVerify || req.AccessKey != existing.AccessKey || req.SecretKey != ""
	if connChanged && !req.SkipCheck {
		c, err := s.dial(req.Endpoint, req.SkipVerify, req.AccessKey, secret)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if res := s.check(r.Context(), c); !res.OK {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "Connection check failed: " + res.Error, "checkFailed": true})
			return
		}
	}
	var enc []byte
	if req.SecretKey != "" {
		dek := u.sess.DEK()
		enc, err = vault.Seal(dek, []byte(req.SecretKey), secretAAD(u.user.ID, id))
		vault.Zero(dek)
		if err != nil {
			fail(w, err)
			return
		}
	}
	var updated *store.Server
	err = s.db.UpdateServer(u.user.ID, id, func(sv *store.Server) error {
		sv.Name, sv.Endpoint, sv.SkipVerify, sv.AccessKey = req.Name, req.Endpoint, req.SkipVerify, req.AccessKey
		if enc != nil {
			sv.SecretEnc = enc
		}
		c := *sv
		updated = &c
		return nil
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.sessions.DropServer(u.user.ID, id)
	writeJSON(w, http.StatusOK, toServerDTO(updated))
}

func (s *Server) deleteServer(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	id := r.PathValue("sid")
	if err := s.db.DeleteServer(u.user.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "server not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.sessions.DropServer(u.user.ID, id)
	ok(w)
}

// ---------- overview ----------

type overviewItem struct {
	serverDTO
	Status       string  `json:"status"` // ok | error | credentials
	Error        string  `json:"error,omitempty"`
	IsAdmin      bool    `json:"isAdmin"`
	Version      string  `json:"version,omitempty"`
	Uptime       int64   `json:"uptime,omitempty"`
	Nodes        int     `json:"nodes,omitempty"`
	NodesOnline  int     `json:"nodesOnline,omitempty"`
	Drives       int     `json:"drives,omitempty"`
	DrivesOnline int     `json:"drivesOnline,omitempty"`
	Users        *int    `json:"users,omitempty"`
	Groups       *int    `json:"groups,omitempty"`
	Policies     *int    `json:"policies,omitempty"`
	Buckets      *int    `json:"buckets,omitempty"`
	Usage        *uint64 `json:"usage,omitempty"`
	Objects      *uint64 `json:"objects,omitempty"`
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	u := current(r)
	servers := s.db.Servers(u.user.ID)
	out := make([]overviewItem, len(servers))
	var wg sync.WaitGroup
	for i, sv := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.overviewOf(r.Context(), u, sv)
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) overviewOf(ctx context.Context, u *reqUser, sv *store.Server) overviewItem {
	it := overviewItem{serverDTO: toServerDTO(sv)}
	c, status, msg := s.connFor(u, sv.ID)
	if c == nil {
		it.Status, it.Error = "error", msg
		if status == http.StatusConflict {
			it.Status = "credentials"
		}
		return it
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	acct, err := c.Admin.AccountInfo(ctx, madmin.AccountOpts{})
	if err != nil {
		_, it.Error = classify(err)
		it.Status = "error"
		return it
	}
	it.Status = "ok"
	var size, objects uint64
	for _, b := range acct.Buckets {
		size += b.Size
		objects += b.Objects
	}
	it.Usage, it.Objects = &size, &objects

	count := func(n int, err error) *int {
		if err != nil {
			return nil
		}
		return &n
	}
	var wg sync.WaitGroup
	run := func(fn func()) {
		wg.Add(1)
		go func() { defer wg.Done(); fn() }()
	}
	run(func() { v, err := c.Admin.ListUsers(ctx); it.Users = count(len(v), err) })
	run(func() { v, err := c.Admin.ListGroups(ctx); it.Groups = count(len(v), err) })
	run(func() { v, err := c.Admin.ListCannedPolicies(ctx); it.Policies = count(len(v), err) })
	run(func() {
		if v, err := c.S3.ListBuckets(ctx); err == nil {
			it.Buckets = count(len(v), nil)
		} else {
			it.Buckets = count(len(acct.Buckets), nil)
		}
	})
	run(func() {
		info, err := c.Admin.ServerInfo(ctx)
		if err != nil {
			return
		}
		for _, p := range info.Servers {
			it.Nodes++
			if p.State == "online" || p.State == "ok" {
				it.NodesOnline++
			}
			if it.Version == "" {
				it.Version, it.Uptime = p.Version, p.Uptime
			}
			for _, d := range p.Disks {
				it.Drives++
				if d.State == "ok" {
					it.DrivesOnline++
				}
			}
		}
	})
	wg.Wait()
	it.IsAdmin = it.Users != nil && it.Policies != nil
	return it
}

// ---------- app users (admins only) ----------

type appUserDTO struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	IsAdmin   bool      `json:"isAdmin"`
	MFA       bool      `json:"mfa"`
	Servers   int       `json:"servers"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) listAppUsers(w http.ResponseWriter, r *http.Request) {
	out := []appUserDTO{}
	for _, u := range s.db.Users() {
		out = append(out, appUserDTO{u.ID, u.Username, u.IsAdmin, u.HasMFA(), len(s.db.Servers(u.ID)), u.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createAppUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"isAdmin"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if err := validateAccount(req.Username, req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	creds, dek, err := vault.NewCredentials(req.Password)
	vault.Zero(dek)
	if err != nil {
		fail(w, err)
		return
	}
	u := &store.User{ID: store.NewID(), Username: req.Username, IsAdmin: req.IsAdmin, Creds: creds, CreatedAt: time.Now().UTC()}
	if err := s.db.AddUser(u, false); err != nil {
		if errors.Is(err, store.ErrExists) {
			writeError(w, http.StatusConflict, "a user with this name already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, appUserDTO{u.ID, u.Username, u.IsAdmin, false, 0, u.CreatedAt})
}

func (s *Server) adminCount() int {
	n := 0
	for _, u := range s.db.Users() {
		if u.IsAdmin {
			n++
		}
	}
	return n
}

func (s *Server) updateAppUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IsAdmin bool `json:"isAdmin"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	target, err := s.db.User(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.IsAdmin && !req.IsAdmin && s.adminCount() <= 1 {
		writeError(w, http.StatusConflict, "there must be at least one app administrator")
		return
	}
	if err := s.db.UpdateUser(id, func(u *store.User) error { u.IsAdmin = req.IsAdmin; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	ok(w)
}

func (s *Server) resetAppUserPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if id == current(r).user.ID {
		writeError(w, http.StatusBadRequest, "use 'Change password' on your account page to change your own password")
		return
	}
	target, err := s.db.User(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err := validatePassword(req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The old data key is only recoverable with the old password, so the user's
	// stored MinIO secrets are lost and must be entered again.
	creds, dek, err := vault.NewCredentials(req.Password)
	vault.Zero(dek)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.db.SetPassword(id, creds, true); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.sessions.DeleteUser(id, "")
	s.limiter.resetUser(target.Username)
	ok(w)
}

func (s *Server) deleteAppUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == current(r).user.ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	target, err := s.db.User(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if target.IsAdmin && s.adminCount() <= 1 {
		writeError(w, http.StatusConflict, "there must be at least one app administrator")
		return
	}
	if err := s.db.DeleteUser(id); err != nil {
		writeError(w, http.StatusInternalServerError, "cannot save: "+err.Error())
		return
	}
	s.sessions.DeleteUser(id, "")
	ok(w)
}
