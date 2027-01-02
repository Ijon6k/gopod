package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 TOTP defaults to HMAC-SHA1 for authenticator app compatibility
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	totpPeriodSeconds = 30
	totpDigits        = 6
	totpIssuer        = "GoPod"
	recoveryCodeCount = 8
	recoveryAlphabet  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	mfaChallengeTTL   = 5 * time.Minute
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret returns a 160-bit Base32-encoded secret without padding.
func GenerateTOTPSecret() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(b), nil
}

// BuildTOTPURI constructs an otpauth://totp/ URI suitable for authenticator apps.
func BuildTOTPURI(issuer, account, secret string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = totpIssuer
	}
	label := url.PathEscape(issuer + ":" + strings.TrimSpace(account))
	q := url.Values{}
	q.Set("secret", strings.ToUpper(strings.TrimSpace(secret)))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateTOTPCode computes the RFC 6238 6-digit code for secret at timestamp t.
func GenerateTOTPCode(secret string, t time.Time) (string, error) {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	key, err := base32NoPad.DecodeString(clean)
	if err != nil {
		return "", fmt.Errorf("invalid base32 secret: %w", err)
	}
	counter := uint64(t.Unix() / totpPeriodSeconds) //nolint:gosec // current epoch time is always positive
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key) //nolint:gosec // RFC 6238 standard HMAC-SHA1
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	mod := binCode % 1_000_000
	return fmt.Sprintf("%0*d", totpDigits, mod), nil
}

// VerifyTOTPCode checks a 6-digit code against secret across a ±1 step window.
func VerifyTOTPCode(secret, code string, now time.Time) bool {
	clean := strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(clean) != totpDigits {
		return false
	}
	for _, delta := range []int{-1, 0, 1} {
		ts := now.Add(time.Duration(delta*totpPeriodSeconds) * time.Second)
		expected, err := GenerateTOTPCode(secret, ts)
		if err != nil {
			return false
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(clean)) == 1 {
			return true
		}
	}
	return false
}

func normalizeRecoveryCode(code string) string {
	s := strings.ToUpper(strings.TrimSpace(code))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

func hashRecoveryCode(code string) string {
	sum := sha256.Sum256([]byte("gopod-mfa:" + normalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}

// GenerateRecoveryCodes returns 8 human-readable XXXX-XXXX recovery codes and their JSON-encoded SHA-256 hashes.
func GenerateRecoveryCodes() ([]string, string, error) {
	codes := make([]string, 0, recoveryCodeCount)
	hashes := make([]string, 0, recoveryCodeCount)
	alphaLen := byte(len(recoveryAlphabet))
	for i := 0; i < recoveryCodeCount; i++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return nil, "", err
		}
		chars := make([]byte, 8)
		for j, b := range raw {
			chars[j] = recoveryAlphabet[b%alphaLen]
		}
		code := string(chars[:4]) + "-" + string(chars[4:])
		codes = append(codes, code)
		hashes = append(hashes, hashRecoveryCode(code))
	}
	encoded, err := json.Marshal(hashes)
	if err != nil {
		return nil, "", err
	}
	return codes, string(encoded), nil
}

// VerifyAndConsumeRecoveryCode checks code against stored SHA-256 hashes and removes the matched hash.
func VerifyAndConsumeRecoveryCode(hashesJSON, code string) (bool, string) {
	norm := normalizeRecoveryCode(code)
	if len(norm) < 6 || strings.TrimSpace(hashesJSON) == "" {
		return false, hashesJSON
	}
	var hashes []string
	if err := json.Unmarshal([]byte(hashesJSON), &hashes); err != nil || len(hashes) == 0 {
		return false, hashesJSON
	}
	target := hashRecoveryCode(norm)
	matchedIdx := -1
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(h), []byte(target)) == 1 {
			matchedIdx = i
			break
		}
	}
	if matchedIdx < 0 {
		return false, hashesJSON
	}
	remaining := append(hashes[:matchedIdx], hashes[matchedIdx+1:]...)
	encoded, _ := json.Marshal(remaining)
	return true, string(encoded)
}

type mfaChallenge struct {
	UserID    string
	IPAddr    string
	UserAgent string
	ExpiresAt time.Time
}

// MFAChallengeStore tracks short-lived pending MFA login tokens in memory.
type MFAChallengeStore struct {
	mu    sync.Mutex
	items map[string]mfaChallenge
}

// NewMFAChallengeStore creates a new challenge store.
func NewMFAChallengeStore() *MFAChallengeStore {
	return &MFAChallengeStore{items: make(map[string]mfaChallenge)}
}

func (s *MFAChallengeStore) Create(userID, ipAddr, userAgent string) (string, error) {
	tok, err := GenerateRandomToken(24)
	if err != nil {
		return "", err
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.items {
		if now.After(v.ExpiresAt) {
			delete(s.items, k)
		}
	}
	s.items[tok] = mfaChallenge{
		UserID:    userID,
		IPAddr:    ipAddr,
		UserAgent: userAgent,
		ExpiresAt: now.Add(mfaChallengeTTL),
	}
	return tok, nil
}

// Peek returns the challenge if valid without consuming it.
func (s *MFAChallengeStore) Peek(token string) (mfaChallenge, bool) {
	if token == "" {
		return mfaChallenge{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.items[token]
	if !ok {
		return mfaChallenge{}, false
	}
	if time.Now().After(ch.ExpiresAt) {
		delete(s.items, token)
		return mfaChallenge{}, false
	}
	return ch, true
}

// Consume removes the challenge token so it cannot be replayed.
func (s *MFAChallengeStore) Consume(token string) {
	if token == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, token)
}
