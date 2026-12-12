// Package vault implements password hashing and the per-user key hierarchy
// used to encrypt stored MinIO secrets.
//
// Each app user has a random 32-byte data key (DEK). The DEK is stored only
// wrapped (AES-256-GCM) with a key derived from the user's password
// (argon2id), so stored secrets cannot be decrypted without the password.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"

	"golang.org/x/crypto/argon2"
)

// KDF parameters (argon2id, RFC 9106 second recommended option, lighter memory).
const (
	kdfTime    = 3
	kdfMemory  = 64 * 1024 // KiB
	kdfThreads = 2
	keyLen     = 32
	saltLen    = 16
)

// ErrDecrypt is returned when a ciphertext cannot be opened (wrong key or tampered).
var ErrDecrypt = errors.New("vault: decryption failed")

// Credentials is everything stored for a user's password.
type Credentials struct {
	PwSalt     []byte `json:"pwSalt"`
	PwHash     []byte `json:"pwHash"`
	KDFSalt    []byte `json:"kdfSalt"`
	WrappedDEK []byte `json:"wrappedDek"`
}

// Random returns n cryptographically random bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("vault: crypto/rand failed: " + err.Error())
	}
	return b
}

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, kdfTime, kdfMemory, kdfThreads, keyLen)
}

// NewCredentials creates password credentials with a fresh random DEK.
// It returns the credentials to store and the plaintext DEK.
func NewCredentials(password string) (Credentials, []byte, error) {
	dek := Random(keyLen)
	c, err := Wrap(password, dek)
	return c, dek, err
}

// Wrap creates credentials for password that wrap the given DEK.
// Used for password changes, where the DEK (and so the stored secrets) stays the same.
func Wrap(password string, dek []byte) (Credentials, error) {
	c := Credentials{PwSalt: Random(saltLen), KDFSalt: Random(saltLen)}
	c.PwHash = derive(password, c.PwSalt)
	w, err := Seal(derive(password, c.KDFSalt), dek, []byte("dek"))
	if err != nil {
		return Credentials{}, err
	}
	c.WrappedDEK = w
	return c, nil
}

// Unlock checks the password and returns the plaintext DEK.
func Unlock(c Credentials, password string) ([]byte, bool) {
	if len(c.PwSalt) == 0 || len(c.PwHash) == 0 {
		return nil, false
	}
	if subtle.ConstantTimeCompare(derive(password, c.PwSalt), c.PwHash) != 1 {
		return nil, false
	}
	dek, err := Open(derive(password, c.KDFSalt), c.WrappedDEK, []byte("dek"))
	if err != nil {
		return nil, false
	}
	return dek, true
}

// DummyCheck spends the same time as a password check, to avoid revealing
// whether a username exists.
func DummyCheck(password string) {
	_ = derive(password, make([]byte, saltLen))
}

// Seal encrypts plaintext with key (32 bytes); aad binds the ciphertext to its context.
func Seal(key, plaintext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := Random(gcm.NonceSize())
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

// Open decrypts a value produced by Seal.
func Open(key, ciphertext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return nil, ErrDecrypt
	}
	n := gcm.NonceSize()
	pt, err := gcm.Open(nil, ciphertext[:n], ciphertext[n:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != keyLen {
		return nil, errors.New("vault: key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Zero overwrites b.
func Zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// PRFKey derives a 32-byte wrapping key from a WebAuthn PRF output.
func PRFKey(prf []byte) []byte {
	k, err := hkdf.Key(sha256.New, prf, nil, "minio-manager passkey dek wrap", keyLen)
	if err != nil {
		panic("vault: hkdf: " + err.Error())
	}
	return k
}
