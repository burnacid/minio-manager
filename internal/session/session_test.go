package session

import (
	"testing"
	"time"
)

func TestStoreLifecycle(t *testing.T) {
	s := NewStore(time.Hour)
	defer s.Close()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	dek := []byte("0123456789abcdef0123456789abcdef")
	sess, err := s.Create("u1", dek)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.ID) != 64 {
		t.Fatalf("unexpected id length %d", len(sess.ID))
	}
	dek[0] = 'X'
	if got := s.Get(sess.ID); got == nil || got.UserID != "u1" || got.DEK()[0] != '0' {
		t.Fatalf("expected session with copied DEK, got %+v", got)
	}
	if s.Get("") != nil || s.Get("nope") != nil {
		t.Fatal("unknown ids must not resolve")
	}

	now = now.Add(time.Hour)
	if s.Get(sess.ID) != nil {
		t.Fatal("session should be expired")
	}
	if s.Len() != 0 {
		t.Fatal("expired session should be removed on Get")
	}
	if len(sess.DEK()) != 0 {
		t.Fatal("DEK not wiped on expiry")
	}
}

func TestSweepDeleteAndUserOps(t *testing.T) {
	s := NewStore(time.Minute)
	defer s.Close()
	now := time.Now()
	s.now = func() time.Time { return now }

	a, _ := s.Create("u1", nil)
	b, _ := s.Create("u1", nil)
	c, _ := s.Create("u2", nil)
	if a.ID == b.ID {
		t.Fatal("ids must be unique")
	}
	a.SetConn(&Conn{ServerID: "s1"})
	b.SetConn(&Conn{ServerID: "s1"})
	c.SetConn(&Conn{ServerID: "s1"})
	s.DropServer("u1", "s1")
	if a.Conn("s1") != nil || b.Conn("s1") != nil || c.Conn("s1") == nil {
		t.Fatal("DropServer affected wrong sessions")
	}

	s.DeleteUser("u1", a.ID)
	if s.Get(a.ID) == nil || s.Get(b.ID) != nil || s.Get(c.ID) == nil {
		t.Fatal("DeleteUser removed wrong sessions")
	}
	s.Delete(a.ID)
	if s.Get(a.ID) != nil {
		t.Fatal("deleted session still present")
	}
	now = now.Add(2 * time.Minute)
	s.Sweep()
	if s.Len() != 0 {
		t.Fatalf("sweep left %d sessions", s.Len())
	}
}
