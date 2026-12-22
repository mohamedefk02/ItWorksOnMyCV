package auth

import "testing"

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := HashPassword("s3cr3t-pass!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "s3cr3t-pass!") {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword(hash, "wrong-pass") {
		t.Fatal("expected wrong password to fail verification")
	}
	if VerifyPassword("not-a-hash", "s3cr3t-pass!") {
		t.Fatal("expected malformed hash to fail verification")
	}
}
