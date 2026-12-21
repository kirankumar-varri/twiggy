package auth

import (
	"strings"
	"testing"
)

func TestArgon2HasherPHCFormatAndVerify(t *testing.T) {
	h := NewArgon2Hasher()

	if _, err := h.Hash("short"); err == nil {
		t.Fatal("expected short password to be rejected")
	}

	encoded, err := h.Hash("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("expected PHC argon2id prefix, got %q", encoded)
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 {
		t.Fatalf("expected 6 PHC segments, got %d", len(parts))
	}

	if !h.Verify("correct-horse-battery-staple", encoded) {
		t.Fatal("expected valid password to verify")
	}
	if h.Verify("wrong-horse-battery-staple", encoded) {
		t.Fatal("expected wrong password to fail verification")
	}
	if h.Verify("correct-horse-battery-staple", encoded+"A") {
		t.Fatal("expected tampered hash to fail verification")
	}
	if h.Verify("correct-horse-battery-staple", "$argon2id$v=18$m=65536,t=3,p=2$abcd$abcd") {
		t.Fatal("expected unsupported version to fail verification")
	}
	if h.Verify("correct-horse-battery-staple", "hmac-sha256$100000$aaa$bbb") {
		t.Fatal("expected non-argon2id format to fail verification")
	}

	// Same password must produce distinct salted hashes.
	encoded2, err := h.Hash("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("second Hash failed: %v", err)
	}
	if encoded == encoded2 {
		t.Fatal("expected unique random salt per hash")
	}
}
