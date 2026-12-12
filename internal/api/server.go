// Package api implements the JSON HTTP API used by the web UI.
package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/burnacid/minio-manager/internal/changelog"
	"github.com/burnacid/minio-manager/internal/session"
	"github.com/burnacid/minio-manager/internal/store"
)

// Config holds server settings.
type Config struct {
	CookieSecure bool
	SessionTTL   time.Duration
	SetupToken   string // required to create the first account; empty disables setup
	Version      string
	Repository   string
	PublicURL    string // e.g. https://minio-manager.example.com; used for passkeys
	Changelog    []changelog.Release
}

// Server is the HTTP handler.
type Server struct {
	cfg      Config
	sessions *session.Store
	db       *store.Store
	limiter  *limiter
	eph      *ephemeral
	secureTr http.RoundTripper
	skipTr   http.RoundTripper
	mux      *http.ServeMux
}

const cookieName = "mm_session"

type userCtxKey struct{}
type connCtxKey struct{}

type reqUser struct {
	sess *session.Session
	user *store.User
}

// New builds the server. static is the embedded web UI (may be nil).
func New(cfg Config, sessions *session.Store, db *store.Store, static fs.FS) *Server {
	secure := http.DefaultTransport.(*http.Transport).Clone()
	skip := http.DefaultTransport.(*http.Transport).Clone()
	skip.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // explicit per-server opt-in
	s := &Server{cfg: cfg, sessions: sessions, db: db, limiter: newLimiter(), eph: newEphemeral(), secureTr: secure, skipTr: skip, mux: http.NewServeMux()}
	s.routes(static)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes(static fs.FS) {
	m := s.mux
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// App-level: accounts and saved servers.
	m.HandleFunc("GET /api/app/status", s.handleStatus)
	m.HandleFunc("POST /api/app/setup", s.csrf(s.handleSetup))
	m.HandleFunc("POST /api/app/login", s.csrf(s.handleLogin))
	m.HandleFunc("POST /api/app/login/mfa", s.csrf(s.handleLoginCode))
	m.HandleFunc("POST /api/app/login/mfa/passkey/begin", s.csrf(s.handleLoginMFAPasskeyBegin))
	m.HandleFunc("POST /api/app/login/mfa/passkey/finish", s.csrf(s.handleLoginMFAPasskeyFinish))
	m.HandleFunc("POST /api/app/login/passkey/begin", s.csrf(s.handlePasskeyLoginBegin))
	m.HandleFunc("POST /api/app/login/passkey/finish", s.csrf(s.handlePasskeyLoginFinish))
	m.HandleFunc("POST /api/app/logout", s.csrf(s.handleLogout))

	// Allowed while MFA setup is still required (s.enroll); everything else uses s.user.
	m.HandleFunc("GET /api/app/me", s.enroll(s.handleAppMe))
	m.HandleFunc("GET /api/app/about", s.enroll(s.handleAbout))
	m.HandleFunc("GET /api/app/me/security", s.enroll(s.handleSecurity))
	m.HandleFunc("POST /api/app/me/totp/setup", s.enroll(s.handleTOTPSetup))
	m.HandleFunc("POST /api/app/me/totp/enable", s.enroll(s.handleTOTPEnable))
	m.HandleFunc("POST /api/app/me/passkeys/begin", s.enroll(s.handlePasskeyRegisterBegin))
	m.HandleFunc("POST /api/app/me/passkeys/finish", s.enroll(s.handlePasskeyRegisterFinish))
	m.HandleFunc("POST /api/app/me/passkeys/{id}/unlock/begin", s.enroll(s.handlePasskeyUnlockBegin))
	m.HandleFunc("POST /api/app/me/passkeys/{id}/unlock/finish", s.enroll(s.handlePasskeyUnlockFinish))

	m.HandleFunc("PUT /api/app/me/password", s.user(s.handleChangePassword))
	m.HandleFunc("DELETE /api/app/me/totp", s.user(s.handleTOTPDisable))
	m.HandleFunc("POST /api/app/me/recovery", s.user(s.handleRecoveryRegenerate))
	m.HandleFunc("PUT /api/app/me/passkeys/{id}", s.user(s.handlePasskeyRename))
	m.HandleFunc("DELETE /api/app/me/passkeys/{id}", s.user(s.handlePasskeyDelete))

	m.HandleFunc("GET /api/app/servers", s.user(s.listServers))
	m.HandleFunc("POST /api/app/servers", s.user(s.createServer))
	m.HandleFunc("POST /api/app/servers/test", s.user(s.testServer))
	m.HandleFunc("PUT /api/app/servers/{sid}", s.user(s.updateServer))
	m.HandleFunc("DELETE /api/app/servers/{sid}", s.user(s.deleteServer))
	m.HandleFunc("GET /api/app/overview", s.user(s.handleOverview))

	m.HandleFunc("GET /api/app/users", s.appAdmin(s.listAppUsers))
	m.HandleFunc("POST /api/app/users", s.appAdmin(s.createAppUser))
	m.HandleFunc("PUT /api/app/users/{id}", s.appAdmin(s.updateAppUser))
	m.HandleFunc("PUT /api/app/users/{id}/password", s.appAdmin(s.resetAppUserPassword))
	m.HandleFunc("DELETE /api/app/users/{id}", s.appAdmin(s.deleteAppUser))
	m.HandleFunc("DELETE /api/app/users/{id}/mfa", s.appAdmin(s.resetAppUserMFA))
	m.HandleFunc("GET /api/app/settings", s.appAdmin(s.getSettings))
	m.HandleFunc("PUT /api/app/settings", s.appAdmin(s.putSettings))
	m.HandleFunc("/api/app/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})

	// Server-scoped: everything below works on one saved MinIO server.
	srv := func(method, path string, h http.HandlerFunc) {
		m.HandleFunc(method+" /api/s/{sid}"+path, s.srv(h))
	}
	srv("GET", "/me", s.handleMe)
	srv("GET", "/dashboard", s.handleDashboard)

	srv("GET", "/users", s.listUsers)
	srv("POST", "/users", s.createUser)
	srv("GET", "/users/{name}", s.getUser)
	srv("DELETE", "/users/{name}", s.deleteUser)
	srv("PUT", "/users/{name}/status", s.setUserStatus)
	srv("PUT", "/users/{name}/secret", s.setUserSecret)
	srv("PUT", "/users/{name}/policies", s.setUserPolicies)
	srv("PUT", "/users/{name}/groups", s.setUserGroups)

	srv("GET", "/groups", s.listGroups)
	srv("POST", "/groups", s.createGroup)
	srv("GET", "/groups/{name}", s.getGroup)
	srv("DELETE", "/groups/{name}", s.deleteGroup)
	srv("PUT", "/groups/{name}/status", s.setGroupStatus)
	srv("PUT", "/groups/{name}/members", s.setGroupMembers)
	srv("PUT", "/groups/{name}/policies", s.setGroupPolicies)

	srv("GET", "/policies", s.listPolicies)
	srv("POST", "/policies/build", s.buildPolicy)
	srv("GET", "/policies/{name}", s.getPolicy)
	srv("PUT", "/policies/{name}", s.putPolicy)
	srv("DELETE", "/policies/{name}", s.deletePolicy)

	srv("GET", "/accesskeys", s.listAccessKeys)
	srv("POST", "/accesskeys", s.createAccessKey)
	srv("GET", "/accesskeys/{key}", s.getAccessKey)
	srv("PUT", "/accesskeys/{key}", s.updateAccessKey)
	srv("DELETE", "/accesskeys/{key}", s.deleteAccessKey)

	srv("GET", "/buckets", s.listBuckets)
	srv("POST", "/buckets", s.createBucket)
	srv("GET", "/buckets/{bucket}", s.getBucket)
	srv("DELETE", "/buckets/{bucket}", s.deleteBucket)
	srv("PUT", "/buckets/{bucket}/versioning", s.setVersioning)
	srv("PUT", "/buckets/{bucket}/quota", s.setQuota)
	srv("PUT", "/buckets/{bucket}/anonymous", s.setAnonymous)

	srv("GET", "/buckets/{bucket}/objects", s.listObjects)
	srv("POST", "/buckets/{bucket}/objects", s.uploadObjects)
	srv("DELETE", "/buckets/{bucket}/objects", s.deleteObjects)
	srv("POST", "/buckets/{bucket}/folders", s.createFolder)
	srv("GET", "/buckets/{bucket}/download", s.downloadObject)

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})

	if static != nil {
		m.Handle("/", spaHandler(static))
	}
}

// csrf requires a custom header on state-changing requests. Browsers cannot
// send it cross-origin without a CORS preflight, which we never allow.
func (s *Server) csrf(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != "minio-manager" {
			writeError(w, http.StatusForbidden, "missing CSRF header")
			return
		}
		next(w, r)
	}
}

// user requires a logged-in app user who has completed any required MFA setup.
func (s *Server) user(next http.HandlerFunc) http.HandlerFunc { return s.userWith(true, next) }

// enroll requires a logged-in app user, but also lets users through who still
// have to set up MFA (for the setup endpoints themselves).
func (s *Server) enroll(next http.HandlerFunc) http.HandlerFunc { return s.userWith(false, next) }

func (s *Server) userWith(enforceMFA bool, next http.HandlerFunc) http.HandlerFunc {
	return s.csrf(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		var se *session.Session
		if err == nil {
			se = s.sessions.Get(c.Value)
		}
		if se == nil {
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		u, err := s.db.User(se.UserID)
		if err != nil { // account was deleted
			s.sessions.Delete(se.ID)
			writeError(w, http.StatusUnauthorized, "not logged in")
			return
		}
		if enforceMFA && !u.HasMFA() && s.db.Settings().RequireMFA {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "Set up two-factor authentication first.", "mfaSetupRequired": true})
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userCtxKey{}, &reqUser{se, u})))
	})
}

// appAdmin requires a logged-in app administrator.
func (s *Server) appAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request) {
		if !current(r).user.IsAdmin {
			writeError(w, http.StatusForbidden, "only app administrators can manage app users")
			return
		}
		next(w, r)
	})
}

// srv resolves {sid} to a MinIO connection of the logged-in user.
func (s *Server) srv(next http.HandlerFunc) http.HandlerFunc {
	return s.user(func(w http.ResponseWriter, r *http.Request) {
		c, status, msg := s.connFor(current(r), r.PathValue("sid"))
		if c == nil {
			writeError(w, status, msg)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), connCtxKey{}, c)))
	})
}

func current(r *http.Request) *reqUser {
	return r.Context().Value(userCtxKey{}).(*reqUser)
}

func conn(r *http.Request) *session.Conn {
	return r.Context().Value(connCtxKey{}).(*session.Conn)
}

// spaHandler serves static files and falls back to index.html for client routes.
func spaHandler(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(static, p); err != nil {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func ok(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) }

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}
