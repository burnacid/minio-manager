// Package totp implements RFC 6238 time-based one-time passwords
// (HMAC-SHA1, 30-second steps, 6 digits), as used by authenticator apps.
package totp

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // RFC 6238 default, required by authenticator apps
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	step   = 30
	digits = 6
	// window is how many steps before/after now are accepted (clock drift).
	window = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// EncodeSecret returns the base32 form shown to users and put in QR codes.
func EncodeSecret(secret []byte) string { return b32.EncodeToString(secret) }

// DecodeSecret parses a base32 secret (case and spaces ignored).
func DecodeSecret(s string) ([]byte, error) {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	return b32.DecodeString(strings.TrimRight(s, "="))
}

// URI returns an otpauth:// URI for QR codes.
func URI(issuer, account string, secret []byte) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", EncodeSecret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(digits))
	q.Set("period", fmt.Sprint(step))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Code returns the code for a time-step counter.
func Code(secret []byte, counter int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", digits, v%1_000_000)
}

// Counter returns the time-step counter for t.
func Counter(t time.Time) int64 { return t.Unix() / step }

// Verify checks code at time now and returns the matched counter. Codes with a
// counter <= lastUsed are rejected, so a code cannot be used twice.
func Verify(secret []byte, code string, now time.Time, lastUsed int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != digits {
		return 0, false
	}
	c := Counter(now)
	for d := int64(-window); d <= window; d++ {
		n := c + d
		if n <= lastUsed {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(Code(secret, n)), []byte(code)) == 1 {
			return n, true
		}
	}
	return 0, false
}
