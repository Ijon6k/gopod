package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// RecoveryPublicKeyPrefix prefixes encoded X25519 backup recovery public keys.
	RecoveryPublicKeyPrefix = "gopod-rk-pub-v1:"
	// RecoveryPrivateKeyPrefix prefixes encoded X25519 backup recovery private keys.
	RecoveryPrivateKeyPrefix = "GOPOD-RK-SECRET-V1:"

	recoveryEnvelopeMagic = "GRK1"
	recoveryHKDFInfo      = "gopod-backup-recovery-v1"
	recoveryKeyBytes      = 32
	recoveryNonceBytes    = 12
	recoveryTagBytes      = 16
)

var (
	errInvalidRecoveryKey = errors.New("invalid recovery key format")
	errInvalidEnvelope    = errors.New("invalid encrypted recovery envelope")
)

// GenerateRecoveryKeypair creates a new X25519 asymmetric keypair for encrypting
// master.key inside disaster recovery archives. Only the public key should be
// stored on the server; the private key is shown once to the operator.
func GenerateRecoveryKeypair() (publicKey, privateKey, fingerprint string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", "", fmt.Errorf("generate x25519 key: %w", err)
	}
	pub := priv.PublicKey()
	publicKey = RecoveryPublicKeyPrefix + base64.RawURLEncoding.EncodeToString(pub.Bytes())
	privateKey = RecoveryPrivateKeyPrefix + base64.RawURLEncoding.EncodeToString(priv.Bytes())
	sum := sha256.Sum256(pub.Bytes())
	fingerprint = hex.EncodeToString(sum[:])[:16]
	return publicKey, privateKey, fingerprint, nil
}

// RecoveryPublicKeyFingerprint parses an encoded recovery public key and
// returns its 16-hex-char SHA-256 prefix fingerprint.
func RecoveryPublicKeyFingerprint(publicKey string) (string, error) {
	pub, err := parseRecoveryPublicKey(publicKey)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(pub.Bytes())
	return hex.EncodeToString(sum[:])[:16], nil
}

func parseRecoveryPublicKey(encoded string) (*ecdh.PublicKey, error) {
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, RecoveryPublicKeyPrefix) {
		return nil, errInvalidRecoveryKey
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, RecoveryPublicKeyPrefix))
	if err != nil || len(raw) != recoveryKeyBytes {
		return nil, errInvalidRecoveryKey
	}
	pub, err := ecdh.X25519().NewPublicKey(raw)
	if err != nil {
		return nil, errInvalidRecoveryKey
	}
	return pub, nil
}

func parseRecoveryPrivateKey(encoded string) (*ecdh.PrivateKey, error) {
	trimmed := strings.TrimSpace(encoded)
	if !strings.HasPrefix(trimmed, RecoveryPrivateKeyPrefix) {
		return nil, errInvalidRecoveryKey
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, RecoveryPrivateKeyPrefix))
	if err != nil || len(raw) != recoveryKeyBytes {
		return nil, errInvalidRecoveryKey
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return nil, errInvalidRecoveryKey
	}
	return priv, nil
}

// EncryptWithRecoveryKey seals plaintext to an X25519 recipient public key using
// ephemeral ECDH + HKDF-SHA256 + AES-256-GCM.
// Envelope format: magic(4) || ephPub(32) || nonce(12) || ciphertext+tag.
func EncryptWithRecoveryKey(plaintext []byte, publicKey string) ([]byte, error) {
	recipientPub, err := parseRecoveryPublicKey(publicKey)
	if err != nil {
		return nil, err
	}

	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral key: %w", err)
	}
	shared, err := eph.ECDH(recipientPub)
	if err != nil {
		return nil, fmt.Errorf("derive shared secret: %w", err)
	}

	salt := make([]byte, 0, recoveryKeyBytes*2)
	salt = append(salt, eph.PublicKey().Bytes()...)
	salt = append(salt, recipientPub.Bytes()...)

	aesKey, err := hkdf.Key(sha256.New, shared, salt, recoveryHKDFInfo, recoveryKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("derive aes key: %w", err)
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	aad := []byte(recoveryEnvelopeMagic)
	ct := gcm.Seal(nil, nonce, plaintext, aad)

	out := make([]byte, 0, len(recoveryEnvelopeMagic)+recoveryKeyBytes+len(nonce)+len(ct))
	out = append(out, aad...)
	out = append(out, eph.PublicKey().Bytes()...)
	out = append(out, nonce...)
	out = append(out, ct...)
	return out, nil
}

// DecryptWithRecoveryKey opens an envelope produced by EncryptWithRecoveryKey
// using the matching X25519 private recovery key.
func DecryptWithRecoveryKey(envelope []byte, privateKey string) ([]byte, error) {
	headerLen := len(recoveryEnvelopeMagic) + recoveryKeyBytes + recoveryNonceBytes
	if len(envelope) < headerLen+recoveryTagBytes {
		return nil, errInvalidEnvelope
	}
	if string(envelope[:len(recoveryEnvelopeMagic)]) != recoveryEnvelopeMagic {
		return nil, errInvalidEnvelope
	}

	priv, err := parseRecoveryPrivateKey(privateKey)
	if err != nil {
		return nil, err
	}

	ephStart := len(recoveryEnvelopeMagic)
	ephEnd := ephStart + recoveryKeyBytes
	nonceEnd := ephEnd + recoveryNonceBytes

	ephPub, err := ecdh.X25519().NewPublicKey(envelope[ephStart:ephEnd])
	if err != nil {
		return nil, errInvalidEnvelope
	}
	shared, err := priv.ECDH(ephPub)
	if err != nil {
		return nil, fmt.Errorf("derive shared secret: %w", err)
	}

	salt := make([]byte, 0, recoveryKeyBytes*2)
	salt = append(salt, ephPub.Bytes()...)
	salt = append(salt, priv.PublicKey().Bytes()...)

	aesKey, err := hkdf.Key(sha256.New, shared, salt, recoveryHKDFInfo, recoveryKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("derive aes key: %w", err)
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := envelope[ephEnd:nonceEnd]
	ct := envelope[nonceEnd:]
	aad := []byte(recoveryEnvelopeMagic)
	plaintext, err := gcm.Open(nil, nonce, ct, aad)
	if err != nil {
		return nil, fmt.Errorf("decrypt recovery envelope: %w", err)
	}
	return plaintext, nil
}

// EncryptWithPassphrase encrypts plaintext using SHA-256(passphrase) and AES-256-GCM.
// Matches the existing master.key.enc format for backward compatibility.
func EncryptWithPassphrase(plaintext []byte, passphrase string) ([]byte, error) {
	sum := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// DecryptWithPassphrase opens ciphertext produced by EncryptWithPassphrase.
func DecryptWithPassphrase(ciphertext []byte, passphrase string) ([]byte, error) {
	sum := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize+recoveryTagBytes {
		return nil, errors.New("ciphertext too short")
	}
	nonce, ct := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt with passphrase: %w", err)
	}
	return plaintext, nil
}
