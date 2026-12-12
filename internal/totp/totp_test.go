package totp

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238 appendix B test vectors (SHA1, 8 digits -> last 6 digits here).
func TestRFCVectors(t *testing.T) {
	secret := []byte("12345678901234567890")
	cases := map[int64]string{
		59:          "287082",
		1111111109:  "081804",
		1111111111:  "050471",
		1234567890:  "005924",
		2000000000:  "279037",
		20000000000: "353130",
	}
	for ts, want := range cases {
		if got := Code(secret, ts/step); got != want {
			t.Errorf("t=%d: got %s want %s", ts, got, want)
		}
	}
}

func TestVerifyWindowAndReplay(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(1111111111, 0)
	c := Counter(now)
	if n, ok := Verify(secret, Code(secret, c), now, 0); !ok || n != c {
		t.Fatal("current code rejected")
	}
	if _, ok := Verify(secret, Code(secret, c-1), now, 0); !ok {
		t.Fatal("previous step rejected (drift)")
	}
	if _, ok := Verify(secret, Code(secret, c-2), now, 0); ok {
		t.Fatal("code two steps old accepted")
	}
	if _, ok := Verify(secret, Code(secret, c), now, c); ok {
		t.Fatal("replayed code accepted")
	}
	if _, ok := Verify(secret, "12345", now, 0); ok {
		t.Fatal("short code accepted")
	}
}

func TestSecretAndURI(t *testing.T) {
	s := []byte("hello world secret!!")
	d, err := DecodeSecret(strings.ToLower(EncodeSecret(s)))
	if err != nil || string(d) != string(s) {
		t.Fatalf("round trip failed: %v", err)
	}
	u := URI("MinIO Manager", "alice", s)
	if !strings.HasPrefix(u, "otpauth://totp/MinIO%20Manager:alice?") || !strings.Contains(u, "secret="+EncodeSecret(s)) {
		t.Fatalf("bad uri %s", u)
	}
}
