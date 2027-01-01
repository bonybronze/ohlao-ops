package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6238 / RFC 4226 TOTP standard uses HMAC-SHA1 for authenticator app compatibility.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpDigits     = 6
	totpPeriodSecs = 30
	totpSkewSteps  = 1
)

var recoveryAlphabet = []byte("ABCDEFGHJKLMNPQRSTUVWXYZ23456789")

// GenerateTOTPSecret creates a 160-bit random RFC 3548 base32 secret (no padding).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildTOTPURI constructs a standard otpauth:// URI for authenticator QR scanning.
func BuildTOTPURI(issuer, account, secret string) string {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		issuer = "OPS"
	}
	account = strings.TrimSpace(account)
	if account == "" {
		account = "admin"
	}
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", normalizeBase32Secret(secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateTOTPCode computes the 6-digit RFC 6238 code for a given timestamp.
func GenerateTOTPCode(secret string, at time.Time) (string, error) {
	return generateTOTPForStep(secret, at.Unix()/totpPeriodSecs)
}

// VerifyTOTPCode verifies a 6-digit TOTP code within +/-1 time step (30s) and
// rejects any step <= lastUsedStep to prevent single-window replay.
func VerifyTOTPCode(secret, code string, now time.Time, lastUsedStep int64) (int64, bool) {
	cleaned := normalizeTOTPCode(code)
	if len(cleaned) != totpDigits {
		return 0, false
	}
	curStep := now.Unix() / totpPeriodSecs
	for offset := int64(-totpSkewSteps); offset <= totpSkewSteps; offset++ {
		step := curStep + offset
		if step <= 0 || step <= lastUsedStep {
			continue
		}
		expected, err := generateTOTPForStep(secret, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(cleaned), []byte(expected)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func generateTOTPForStep(secret string, step int64) (string, error) {
	key, err := decodeBase32Secret(secret)
	if err != nil {
		return "", err
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", binCode%1_000_000), nil
}

func decodeBase32Secret(secret string) ([]byte, error) {
	norm := normalizeBase32Secret(secret)
	if norm == "" {
		return nil, errors.New("empty totp secret")
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(norm)
}

func normalizeBase32Secret(secret string) string {
	s := strings.ToUpper(strings.TrimSpace(secret))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.TrimRight(s, "=")
	return s
}

func normalizeTOTPCode(code string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(code) {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GenerateRecoveryCodes generates count single-use recovery codes (e.g. XXXX-XXXX-XX)
// along with their SHA-256 hex hashes for safe storage.
func GenerateRecoveryCodes(count int) ([]string, []string, error) {
	if count <= 0 {
		count = 8
	}
	plain := make([]string, 0, count)
	hashes := make([]string, 0, count)
	buf := make([]byte, 10)
	for i := 0; i < count; i++ {
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		chars := make([]byte, 10)
		for j, b := range buf {
			chars[j] = recoveryAlphabet[int(b)%len(recoveryAlphabet)]
		}
		formatted := string(chars[0:4]) + "-" + string(chars[4:8]) + "-" + string(chars[8:10])
		plain = append(plain, formatted)
		hashes = append(hashes, HashRecoveryCode(formatted))
	}
	return plain, hashes, nil
}

// HashRecoveryCode normalizes and SHA-256 hashes a recovery code.
func HashRecoveryCode(code string) string {
	norm := strings.ToUpper(strings.TrimSpace(code))
	norm = strings.ReplaceAll(norm, "-", "")
	norm = strings.ReplaceAll(norm, " ", "")
	sum := sha256.Sum256([]byte("ops-recovery:" + norm))
	return hex.EncodeToString(sum[:])
}

// ConsumeRecoveryCode checks candidate against stored hashes in constant time and
// returns the remaining slice with the matched hash removed.
func ConsumeRecoveryCode(hashes []string, candidate string) ([]string, bool) {
	trimmed := strings.TrimSpace(candidate)
	if trimmed == "" || len(hashes) == 0 {
		return hashes, false
	}
	target := []byte(HashRecoveryCode(trimmed))
	matchedIdx := -1
	for i, h := range hashes {
		if len(h) == len(target) && subtle.ConstantTimeCompare([]byte(h), target) == 1 {
			matchedIdx = i
		}
	}
	if matchedIdx < 0 {
		return hashes, false
	}
	remaining := make([]string, 0, len(hashes)-1)
	remaining = append(remaining, hashes[:matchedIdx]...)
	remaining = append(remaining, hashes[matchedIdx+1:]...)
	return remaining, true
}
