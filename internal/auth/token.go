package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	TokenPrefixPAT     = "twg_pat_"
	TokenPrefixSession = "twg_ses_"
	TokenPrefixEval    = "twg_evl_"
	rawTokenBytes      = 32
)

// GenerateToken creates a cryptographically random prefixed opaque token and its SHA-256 hex digest.
func GenerateToken(prefix string) (raw string, hash string, err error) {
	buf := make([]byte, rawTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate token: %w", err)
	}
	raw = prefix + base64.RawURLEncoding.EncodeToString(buf)
	return raw, HashToken(raw), nil
}

// HashToken returns the SHA-256 hex digest of a raw bearer token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// IsValidTokenPrefix checks that raw starts with a recognized Twiggy token prefix.
func IsValidTokenPrefix(raw string) bool {
	return strings.HasPrefix(raw, TokenPrefixPAT) ||
		strings.HasPrefix(raw, TokenPrefixSession) ||
		strings.HasPrefix(raw, TokenPrefixEval)
}

// PasswordHasher abstracts password hashing so argon2id can replace the stdlib default cleanly.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encoded string) bool
}

// IteratedHMACSHA256Hasher is a pure-stdlib salted key-stretching hasher.
// Production PostgreSQL wiring replaces this with argon2id (see docs/INTERFACES.md).
type IteratedHMACSHA256Hasher struct {
	Iterations int
}

// NewPasswordHasher constructs the default stdlib password hasher.
func NewPasswordHasher() PasswordHasher {
	return &IteratedHMACSHA256Hasher{Iterations: 100000}
}

func (h *IteratedHMACSHA256Hasher) Hash(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	iters := h.Iterations
	if iters < 10000 {
		iters = 10000
	}
	dk := stretch(password, salt, iters)
	return fmt.Sprintf("hmac-sha256$%d$%s$%s",
		iters,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func (h *IteratedHMACSHA256Hasher) Verify(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "hmac-sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 1 || iters > 500000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) != sha256.Size {
		return false
	}
	got := stretch(password, salt, iters)
	return subtle.ConstantTimeCompare(got, expected) == 1
}

func stretch(password string, salt []byte, iterations int) []byte {
	mac := hmac.New(sha256.New, []byte(password))
	mac.Write(salt)
	block := mac.Sum(nil)
	out := make([]byte, len(block))
	copy(out, block)
	for i := 1; i < iterations; i++ {
		mac.Reset()
		mac.Write(block)
		block = mac.Sum(nil)
		for j := range out {
			out[j] ^= block[j]
		}
	}
	return out
}
