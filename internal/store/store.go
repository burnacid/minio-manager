// Package store persists app users and their MinIO server entries in a JSON
// file. Server secrets are stored encrypted (see package vault); this package
// never sees plaintext secrets.
package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/burnacid/minio-manager/internal/vault"
)

// Errors returned by the store.
var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
)

// User is an app account.
type User struct {
	ID        string            `json:"id"`
	Username  string            `json:"username"`
	IsAdmin   bool              `json:"isAdmin"`
	Creds     vault.Credentials `json:"creds"`
	CreatedAt time.Time         `json:"createdAt"`

	// Multi-factor authentication.
	TOTPSecretEnc   []byte    `json:"totpSecretEnc,omitempty"` // encrypted with the user's data key
	TOTPLastCounter int64     `json:"totpLastCounter,omitempty"`
	RecoveryHashes  []string  `json:"recoveryHashes,omitempty"` // SHA-256 of unused recovery codes
	WebAuthnID      []byte    `json:"webauthnId,omitempty"`     // passkey user handle
	Passkeys        []Passkey `json:"passkeys,omitempty"`
}

// HasMFA reports whether a second factor is configured.
func (u *User) HasMFA() bool { return len(u.TOTPSecretEnc) > 0 || len(u.Passkeys) > 0 }

// ClearMFA removes every second factor and passkey.
func (u *User) ClearMFA() {
	u.TOTPSecretEnc, u.TOTPLastCounter, u.RecoveryHashes, u.Passkeys = nil, 0, nil, nil
}

// Passkey is a registered WebAuthn credential.
type Passkey struct {
	Name       string              `json:"name"`
	Credential webauthn.Credential `json:"credential"`
	// WrappedDEK is the user's data key encrypted with a key derived from the
	// passkey's PRF output. Empty: the passkey works only as a second factor.
	WrappedDEK []byte    `json:"wrappedDek,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitzero"`
}

// Settings are app-wide options.
type Settings struct {
	RequireMFA bool `json:"requireMfa"`
}

// Server is a MinIO instance saved by a user.
type Server struct {
	ID         string    `json:"id"`
	OwnerID    string    `json:"ownerId"`
	Name       string    `json:"name"`
	Endpoint   string    `json:"endpoint"` // URL, e.g. https://s3.example.com
	SkipVerify bool      `json:"skipVerify"`
	AccessKey  string    `json:"accessKey"`
	SecretEnc  []byte    `json:"secretEnc,omitempty"` // empty = credentials must be re-entered
	CreatedAt  time.Time `json:"createdAt"`
}

type data struct {
	Version  int       `json:"version"`
	Settings Settings  `json:"settings"`
	Users    []*User   `json:"users"`
	Servers  []*Server `json:"servers"`
}

// Store is a thread-safe JSON-file store. Getters return copies.
type Store struct {
	mu   sync.Mutex
	path string
	d    data
}

// Open loads (or initialises) the store at dir/store.json.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "store.json"), d: data{Version: 1}}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.d); err != nil {
		return nil, errors.New("store.json is corrupt: " + err.Error())
	}
	return s, nil
}

// NewID returns a random identifier.
func NewID() string { return hex.EncodeToString(vault.Random(12)) }

// save writes atomically; caller holds mu.
func (s *Store) save() error {
	b, err := json.MarshalIndent(&s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".store-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmp.Name(), 0o600)
	return os.Rename(tmp.Name(), s.path)
}

// mutate applies fn and saves; on save failure the change is rolled back.
func (s *Store) mutate(fn func(d *data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup, _ := json.Marshal(&s.d)
	if err := fn(&s.d); err != nil {
		return err
	}
	if err := s.save(); err != nil {
		var restored data
		_ = json.Unmarshal(backup, &restored)
		s.d = restored
		return err
	}
	return nil
}

func cp[T any](v *T) *T { c := *v; return &c }

// cpUser deep-copies the slices callers may modify.
func cpUser(u *User) *User {
	c := *u
	c.RecoveryHashes = append([]string(nil), u.RecoveryHashes...)
	c.Passkeys = append([]Passkey(nil), u.Passkeys...)
	return &c
}

// ---------- settings ----------

// Settings returns the app-wide settings.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Settings
}

// SetSettings saves the app-wide settings.
func (s *Store) SetSettings(v Settings) error {
	return s.mutate(func(d *data) error { d.Settings = v; return nil })
}

// ---------- users ----------

// UserCount returns the number of app users.
func (s *Store) UserCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.Users)
}

// Users returns all users sorted by username.
func (s *Store) Users() []*User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*User, 0, len(s.d.Users))
	for _, u := range s.d.Users {
		out = append(out, cpUser(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// UserByName finds a user (case-insensitive).
func (s *Store) UserByName(name string) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if strings.EqualFold(u.Username, name) {
			return cpUser(u), nil
		}
	}
	return nil, ErrNotFound
}

// User finds a user by ID.
func (s *Store) User(id string) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if u.ID == id {
			return cpUser(u), nil
		}
	}
	return nil, ErrNotFound
}

// UserByWebAuthnID finds a user by passkey user handle.
func (s *Store) UserByWebAuthnID(handle []byte) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.d.Users {
		if len(u.WebAuthnID) > 0 && string(u.WebAuthnID) == string(handle) {
			return cpUser(u), nil
		}
	}
	return nil, ErrNotFound
}

// AddUser stores a new user. If onlyIfEmpty is set it fails unless there are no users yet.
func (s *Store) AddUser(u *User, onlyIfEmpty bool) error {
	return s.mutate(func(d *data) error {
		if onlyIfEmpty && len(d.Users) > 0 {
			return ErrExists
		}
		for _, x := range d.Users {
			if strings.EqualFold(x.Username, u.Username) {
				return ErrExists
			}
		}
		d.Users = append(d.Users, cpUser(u))
		return nil
	})
}

// UpdateUser applies fn to the stored user.
func (s *Store) UpdateUser(id string, fn func(u *User) error) error {
	return s.mutate(func(d *data) error {
		for _, u := range d.Users {
			if u.ID == id {
				return fn(u)
			}
		}
		return ErrNotFound
	})
}

// SetPassword replaces a user's credentials. If wipeSecrets is set (the DEK
// changed), the user's stored server secrets become unreadable and are removed.
func (s *Store) SetPassword(id string, c vault.Credentials, wipeSecrets bool) error {
	return s.mutate(func(d *data) error {
		found := false
		for _, u := range d.Users {
			if u.ID == id {
				u.Creds = c
				found = true
			}
		}
		if !found {
			return ErrNotFound
		}
		if wipeSecrets {
			// MFA data is bound to the old data key or to the old account state.
			for _, u := range d.Users {
				if u.ID == id {
					u.ClearMFA()
				}
			}
			for _, sv := range d.Servers {
				if sv.OwnerID == id {
					sv.SecretEnc = nil
				}
			}
		}
		return nil
	})
}

// DeleteUser removes a user and all their servers.
func (s *Store) DeleteUser(id string) error {
	return s.mutate(func(d *data) error {
		idx := -1
		for i, u := range d.Users {
			if u.ID == id {
				idx = i
			}
		}
		if idx < 0 {
			return ErrNotFound
		}
		d.Users = append(d.Users[:idx], d.Users[idx+1:]...)
		kept := d.Servers[:0]
		for _, sv := range d.Servers {
			if sv.OwnerID != id {
				kept = append(kept, sv)
			}
		}
		d.Servers = kept
		return nil
	})
}

// ---------- servers ----------

// Servers returns the servers owned by a user, sorted by name.
func (s *Store) Servers(ownerID string) []*Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []*Server{}
	for _, sv := range s.d.Servers {
		if sv.OwnerID == ownerID {
			out = append(out, cp(sv))
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Server returns a server only if it belongs to ownerID.
func (s *Store) Server(ownerID, id string) (*Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sv := range s.d.Servers {
		if sv.ID == id && sv.OwnerID == ownerID {
			return cp(sv), nil
		}
	}
	return nil, ErrNotFound
}

// AddServer stores a new server.
func (s *Store) AddServer(sv *Server) error {
	return s.mutate(func(d *data) error {
		d.Servers = append(d.Servers, cp(sv))
		return nil
	})
}

// UpdateServer applies fn to a server owned by ownerID.
func (s *Store) UpdateServer(ownerID, id string, fn func(sv *Server) error) error {
	return s.mutate(func(d *data) error {
		for _, sv := range d.Servers {
			if sv.ID == id && sv.OwnerID == ownerID {
				return fn(sv)
			}
		}
		return ErrNotFound
	})
}

// DeleteServer removes a server owned by ownerID.
func (s *Store) DeleteServer(ownerID, id string) error {
	return s.mutate(func(d *data) error {
		for i, sv := range d.Servers {
			if sv.ID == id && sv.OwnerID == ownerID {
				d.Servers = append(d.Servers[:i], d.Servers[i+1:]...)
				return nil
			}
		}
		return ErrNotFound
	})
}
