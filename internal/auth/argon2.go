package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	// DefaultArgon2MemoryKiB is 64 MiB (65536 KiB) per OWASP/PHC argon2id recommendations.
	DefaultArgon2MemoryKiB uint32 = 65536
	// DefaultArgon2Iterations is 3 passes.
	DefaultArgon2Iterations uint32 = 3
	// DefaultArgon2Parallelism is 2 lanes.
	DefaultArgon2Parallelism uint8 = 2
	// DefaultArgon2SaltLen is 16 random bytes.
	DefaultArgon2SaltLen uint32 = 16
	// DefaultArgon2KeyLen is 32 derived bytes.
	DefaultArgon2KeyLen uint32 = 32
)

// Argon2Hasher implements PasswordHasher using argon2id in standard PHC string format:
// $argon2id$v=19$m=65536,t=3,p=2$<salt>$<hash>
type Argon2Hasher struct {
	Memory      uint32
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// NewArgon2Hasher returns an argon2id PasswordHasher configured with production defaults.
func NewArgon2Hasher() PasswordHasher {
	return &Argon2Hasher{
		Memory:      DefaultArgon2MemoryKiB,
		Iterations:  DefaultArgon2Iterations,
		Parallelism: DefaultArgon2Parallelism,
		SaltLength:  DefaultArgon2SaltLen,
		KeyLength:   DefaultArgon2KeyLen,
	}
}

// Hash derives a salted argon2id hash encoded in standard PHC format.
func (h *Argon2Hasher) Hash(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("password must be at least 8 characters")
	}
	mem := h.Memory
	if mem < 8192 {
		mem = DefaultArgon2MemoryKiB
	}
	iters := h.Iterations
	if iters < 1 {
		iters = DefaultArgon2Iterations
	}
	par := h.Parallelism
	if par < 1 {
		par = DefaultArgon2Parallelism
	}
	saltLen := h.SaltLength
	if saltLen < 16 {
		saltLen = DefaultArgon2SaltLen
	}
	keyLen := h.KeyLength
	if keyLen < 16 {
		keyLen = DefaultArgon2KeyLen // gitleaks:allow
	}

	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	key := argon2.IDKey([]byte(password), salt, iters, mem, par, keyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Key := base64.RawStdEncoding.EncodeToString(key)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, mem, iters, par, b64Salt, b64Key), nil
}

// Verify checks password against a PHC-encoded argon2id hash using constant-time comparison.
func (h *Argon2Hasher) Verify(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}

	var mem, iters uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iters, &par); err != nil {
		return false
	}
	// Reject extreme or zero parameters to prevent resource exhaustion from corrupted hashes.
	if mem < 1024 || mem > 1024*1024 || iters < 1 || iters > 20 || par < 1 || par > 16 {
		return false
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(expected) < 16 || len(expected) > 128 {
		return false
	}

	actual := argon2.IDKey([]byte(password), salt, iters, mem, par, uint32(len(expected)))
	return subtle.ConstantTimeCompare(actual, expected) == 1
}
