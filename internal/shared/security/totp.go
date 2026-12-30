package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30
	totpDigits = 6
)

// GenerateTOTPSecret 產生符合 RFC 6238 的 Base32 密鑰（20 bytes）。
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildOTPAuthURI 產生可供 Google Authenticator / Authy 掃描的 otpauth:// URI。
func BuildOTPAuthURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// VerifyTOTPCode 驗證 6 位數 TOTP 驗證碼（容許前後 ±1 個 30 秒視窗以抵消裝置時鐘誤差）。
func VerifyTOTPCode(secret, code string, now time.Time) bool {
	_, ok := VerifyTOTPCodeStep(secret, code, now)
	return ok
}

// VerifyTOTPCodeStep 驗證 6 位數 TOTP 驗證碼並回傳命中的時間步（供重放防護追蹤使用）。
func VerifyTOTPCodeStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return 0, false
	}

	counter := now.UTC().Unix() / totpPeriod
	for delta := int64(-1); delta <= 1; delta++ {
		step := counter + delta
		if step < 0 {
			continue
		}
		if ConstantTimeEqual(generateTOTP(key, uint64(step)), code) {
			return step, true
		}
	}
	return 0, false
}

// GenerateTOTPAt 供測試或伺服器端產生指定時間的 6 位數 TOTP。
func GenerateTOTPAt(secret string, now time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}
	counter := uint64(now.UTC().Unix() / totpPeriod)
	return generateTOTP(key, counter), nil
}

func generateTOTP(key []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	truncated := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	otp := truncated % 1000000
	return fmt.Sprintf("%06d", otp)
}
