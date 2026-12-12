package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/burnacid/minio-manager/internal/vault"
)

func TestRoundTripAndIsolation(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, dek, _ := vault.NewCredentials("pw")
	u := &User{ID: NewID(), Username: "Alice", IsAdmin: true, Creds: c}
	if err := s.AddUser(u, true); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUser(&User{ID: NewID(), Username: "bob"}, true); !errors.Is(err, ErrExists) {
		t.Fatalf("onlyIfEmpty not enforced: %v", err)
	}
	if err := s.AddUser(&User{ID: NewID(), Username: "alice"}, false); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate username (case-insensitive) allowed: %v", err)
	}
	bob := &User{ID: NewID(), Username: "bob"}
	if err := s.AddUser(bob, false); err != nil {
		t.Fatal(err)
	}

	sv := &Server{ID: NewID(), OwnerID: u.ID, Name: "prod", Endpoint: "https://s3.example.com", AccessKey: "ak"}
	sv.SecretEnc, _ = vault.Seal(dek, []byte("topsecret"), []byte(u.ID+"|"+sv.ID))
	if err := s.AddServer(sv); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(dir, "store.json"))
	if strings.Contains(string(raw), "topsecret") {
		t.Fatal("plaintext secret in store file")
	}

	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Server(u.ID, sv.ID)
	if err != nil || got.Name != "prod" {
		t.Fatalf("server not persisted: %v", err)
	}
	if _, err := s2.Server(bob.ID, sv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other user can read server")
	}
	if len(s2.Servers(bob.ID)) != 0 {
		t.Fatal("other user lists server")
	}
	if err := s2.DeleteServer(bob.ID, sv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other user can delete server")
	}

	// Password reset with a new DEK wipes secrets.
	c2, _, _ := vault.NewCredentials("new")
	if err := s2.SetPassword(u.ID, c2, true); err != nil {
		t.Fatal(err)
	}
	got, _ = s2.Server(u.ID, sv.ID)
	if len(got.SecretEnc) != 0 {
		t.Fatal("secret not wiped on reset")
	}

	if err := s2.DeleteUser(u.ID); err != nil {
		t.Fatal(err)
	}
	if len(s2.Servers(u.ID)) != 0 {
		t.Fatal("servers of deleted user remain")
	}
}

func TestCopiesAreIndependent(t *testing.T) {
	s, _ := Open(t.TempDir())
	_ = s.AddUser(&User{ID: "1", Username: "a"}, false)
	u, _ := s.User("1")
	u.Username = "changed"
	u2, _ := s.User("1")
	if u2.Username != "a" {
		t.Fatal("getter returned shared pointer")
	}
}
