// Package session keeps logged-in app users in memory, together with the
// user's data key (needed to decrypt stored MinIO secrets) and a cache of
// MinIO clients per server. Nothing here is written to disk.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7"
)

// Conn holds the authenticated clients for one MinIO server.
type Conn struct {
	ServerID  string
	AccessKey string
	Endpoint  string // display URL
	Admin     *madmin.AdminClient
	S3        *minio.Client
}

// Session is one browser login of an app user.
type Session struct {
	ID        string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time

	mu    sync.Mutex
	dek   []byte
	conns map[string]*Conn
}

// DEK returns a copy of the user's data key.
func (s *Session) DEK() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.dek...)
}

// Conn returns the cached connection for a server, or nil.
func (s *Session) Conn(serverID string) *Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[serverID]
}

// SetConn caches a connection.
func (s *Session) SetConn(c *Conn) {
	s.mu.Lock()
	s.conns[c.ServerID] = c
	s.mu.Unlock()
}

func (s *Session) dropConn(serverID string) {
	s.mu.Lock()
	delete(s.conns, serverID)
	s.mu.Unlock()
}

func (s *Session) wipe() {
	s.mu.Lock()
	for i := range s.dek {
		s.dek[i] = 0
	}
	s.dek = nil
	s.conns = map[string]*Conn{}
	s.mu.Unlock()
}

// Store is a thread-safe in-memory session store with absolute expiry.
type Store struct {
	mu       sync.Mutex
	sessions map[string]*Session
	ttl      time.Duration
	now      func() time.Time
	stop     chan struct{}
}

// NewStore creates a store; call Close to stop the background janitor.
func NewStore(ttl time.Duration) *Store {
	s := &Store{
		sessions: make(map[string]*Session),
		ttl:      ttl,
		now:      time.Now,
		stop:     make(chan struct{}),
	}
	go s.janitor()
	return s
}

// Create registers a new session for a user. The DEK is copied.
func (s *Store) Create(userID string, dek []byte) (*Session, error) {
	id, err := randomID()
	if err != nil {
		return nil, err
	}
	now := s.now()
	sess := &Session{
		ID:        id,
		UserID:    userID,
		CreatedAt: now,
		ExpiresAt: now.Add(s.ttl),
		dek:       append([]byte(nil), dek...),
		conns:     map[string]*Conn{},
	}
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	return sess, nil
}

// Get returns a live session or nil.
func (s *Store) Get(id string) *Session {
	if id == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil
	}
	if !s.now().Before(sess.ExpiresAt) {
		delete(s.sessions, id)
		sess.wipe()
		return nil
	}
	return sess
}

// Delete removes a session (logout).
func (s *Store) Delete(id string) {
	s.mu.Lock()
	sess := s.sessions[id]
	delete(s.sessions, id)
	s.mu.Unlock()
	if sess != nil {
		sess.wipe()
	}
}

// DeleteUser removes all sessions of a user except keepID (may be empty).
func (s *Store) DeleteUser(userID, keepID string) {
	s.mu.Lock()
	var gone []*Session
	for id, sess := range s.sessions {
		if sess.UserID == userID && id != keepID {
			delete(s.sessions, id)
			gone = append(gone, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range gone {
		sess.wipe()
	}
}

// DropServer clears the cached connection for a server in all of the user's sessions.
func (s *Store) DropServer(userID, serverID string) {
	s.mu.Lock()
	var list []*Session
	for _, sess := range s.sessions {
		if sess.UserID == userID {
			list = append(list, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range list {
		sess.dropConn(serverID)
	}
}

// Len returns the number of stored sessions (expired ones included until swept).
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions)
}

// Sweep removes expired sessions.
func (s *Store) Sweep() {
	now := s.now()
	s.mu.Lock()
	var gone []*Session
	for id, sess := range s.sessions {
		if !now.Before(sess.ExpiresAt) {
			delete(s.sessions, id)
			gone = append(gone, sess)
		}
	}
	s.mu.Unlock()
	for _, sess := range gone {
		sess.wipe()
	}
}

// Close stops the janitor.
func (s *Store) Close() { close(s.stop) }

func (s *Store) janitor() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			s.Sweep()
		case <-s.stop:
			return
		}
	}
}

func randomID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
