package vault

import (
	"bytes"
	"testing"
)

func TestCredentialsUnlock(t *testing.T) {
	c, dek, err := NewCredentials("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := Unlock(c, "correct horse")
	if !ok || !bytes.Equal(got, dek) {
		t.Fatal("unlock with right password failed")
	}
	if _, ok := Unlock(c, "wrong"); ok {
		t.Fatal("unlock with wrong password succeeded")
	}
	if _, ok := Unlock(Credentials{}, "x"); ok {
		t.Fatal("unlock of empty credentials succeeded")
	}
}

func TestPasswordChangeKeepsDEK(t *testing.T) {
	c, dek, _ := NewCredentials("old")
	secret, err := Seal(dek, []byte("s3cr3t"), []byte("u1|srv1"))
	if err != nil {
		t.Fatal(err)
	}
	c2, err := Wrap("new", dek)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := Unlock(c2, "old"); ok {
		t.Fatal("old password still works")
	}
	dek2, ok := Unlock(c2, "new")
	if !ok {
		t.Fatal("new password does not work")
	}
	pt, err := Open(dek2, secret, []byte("u1|srv1"))
	if err != nil || string(pt) != "s3cr3t" {
		t.Fatalf("secret not readable after password change: %v", err)
	}
	_ = c
}

func TestSealBindsAAD(t *testing.T) {
	key := Random(32)
	ct, _ := Seal(key, []byte("x"), []byte("a"))
	if _, err := Open(key, ct, []byte("b")); err == nil {
		t.Fatal("open with other aad succeeded")
	}
	if _, err := Open(Random(32), ct, []byte("a")); err == nil {
		t.Fatal("open with other key succeeded")
	}
	ct[len(ct)-1] ^= 1
	if _, err := Open(key, ct, []byte("a")); err == nil {
		t.Fatal("open of tampered ciphertext succeeded")
	}
	if _, err := Open(key, []byte{1, 2}, nil); err == nil {
		t.Fatal("open of short ciphertext succeeded")
	}
}
