package crypto

import (
	"bytes"
	"strings"
	"testing"
)

func TestRecoveryKeypairAndFingerprint(t *testing.T) {
	pub, priv, fp, err := GenerateRecoveryKeypair()
	if err != nil {
		t.Fatalf("GenerateRecoveryKeypair: %v", err)
	}
	if !strings.HasPrefix(pub, RecoveryPublicKeyPrefix) {
		t.Fatalf("unexpected public key prefix: %q", pub)
	}
	if !strings.HasPrefix(priv, RecoveryPrivateKeyPrefix) {
		t.Fatalf("unexpected private key prefix: %q", priv)
	}
	if len(fp) != 16 {
		t.Fatalf("expected 16-char fingerprint, got %q", fp)
	}
	gotFP, err := RecoveryPublicKeyFingerprint(pub)
	if err != nil {
		t.Fatalf("RecoveryPublicKeyFingerprint: %v", err)
	}
	if gotFP != fp {
		t.Fatalf("fingerprint mismatch: want %q, got %q", fp, gotFP)
	}
}

func TestRecoveryKeyEncryptDecryptRoundTrip(t *testing.T) {
	pub, priv, _, err := GenerateRecoveryKeypair()
	if err != nil {
		t.Fatalf("GenerateRecoveryKeypair: %v", err)
	}
	_, otherPriv, _, err := GenerateRecoveryKeypair()
	if err != nil {
		t.Fatalf("GenerateRecoveryKeypair (other): %v", err)
	}

	plaintext := []byte("0123456789abcdef0123456789abcdef")
	env, err := EncryptWithRecoveryKey(plaintext, pub)
	if err != nil {
		t.Fatalf("EncryptWithRecoveryKey: %v", err)
	}
	if bytes.Contains(env, plaintext) {
		t.Fatal("envelope must not contain plaintext")
	}

	decrypted, err := DecryptWithRecoveryKey(env, priv)
	if err != nil {
		t.Fatalf("DecryptWithRecoveryKey: %v", err)
	}
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("round-trip mismatch: want %q, got %q", plaintext, decrypted)
	}

	if _, err := DecryptWithRecoveryKey(env, otherPriv); err == nil {
		t.Fatal("expected decryption failure with wrong private key")
	}

	// Tamper ciphertext byte
	tampered := append([]byte(nil), env...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := DecryptWithRecoveryKey(tampered, priv); err == nil {
		t.Fatal("expected decryption failure on tampered envelope")
	}

	// Corrupt magic header
	badMagic := append([]byte(nil), env...)
	badMagic[0] = 'X'
	if _, err := DecryptWithRecoveryKey(badMagic, priv); err == nil {
		t.Fatal("expected failure on bad magic header")
	}

	// Invalid key prefix
	if _, err := EncryptWithRecoveryKey(plaintext, "bad-key"); err == nil {
		t.Fatal("expected error for invalid public key prefix")
	}
	if _, err := DecryptWithRecoveryKey(env, "bad-key"); err == nil {
		t.Fatal("expected error for invalid private key prefix")
	}
}

func TestPassphraseEncryptDecryptRoundTrip(t *testing.T) {
	plaintext := []byte("super-secret-master-key-bytes-32")
	ct, err := EncryptWithPassphrase(plaintext, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("EncryptWithPassphrase: %v", err)
	}
	if bytes.Contains(ct, plaintext) {
		t.Fatal("ciphertext must not contain plaintext")
	}

	decrypted, err := DecryptWithPassphrase(ct, "correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("DecryptWithPassphrase: %v", err)
	}
	if !bytes.Equal(decrypted, plaintext) {
		t.Fatalf("round-trip mismatch: want %q, got %q", plaintext, decrypted)
	}

	if _, err := DecryptWithPassphrase(ct, "wrong-passphrase"); err == nil {
		t.Fatal("expected failure with wrong passphrase")
	}
}
