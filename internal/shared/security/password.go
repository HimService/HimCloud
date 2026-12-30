package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id 參數採用 OWASP 建議的平衡配置，兼顧安全性與 Pterodactyl 容器記憶體限制。
const (
	argonTime    uint32 = 3
	argonMemory  uint32 = 64 * 1024 // 64 MiB
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
	argonSaltLen int    = 16
)

// HashPassword 使用 Argon2id 產生包含參數與隨機鹽值的 PHC 格式密碼雜湊。
func HashPassword(password string) (string, error) {
	if len(password) < 8 {
		return "", errors.New("密碼長度不得少於 8 個字元")
	}

	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("產生密碼鹽值失敗: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	encoded := fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64Salt, b64Hash)
	return encoded, nil
}

// VerifyPassword 使用常數時間比對驗證明文密碼與 Argon2id 雜湊是否一致，防止時序攻擊。
func VerifyPassword(password string, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("無效的密碼雜湊格式")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return false, fmt.Errorf("解析 Argon2 版本失敗: %w", err)
	}
	if version != argon2.Version {
		return false, fmt.Errorf("不支援的 Argon2 版本: %d", version)
	}

	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return false, fmt.Errorf("解析 Argon2 參數失敗: %w", err)
	}
	// 驗證 Argon2 參數上下限，避免異常或遭竄改的雜湊字串導致 panic（p=0）或 OOM / CPU 耗盡
	if parallelism < 1 || parallelism > 8 || iterations < 1 || iterations > 10 || memory < 8*1024 || memory > 512*1024 {
		return false, errors.New("Argon2 參數超出安全允許範圍")
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, fmt.Errorf("解碼密碼鹽值失敗: %w", err)
	}

	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, fmt.Errorf("解碼密碼雜湊失敗: %w", err)
	}
	if len(expectedHash) < 16 || len(expectedHash) > 64 {
		return false, errors.New("密碼雜湊長度超出安全允許範圍")
	}

	computed := argon2.IDKey([]byte(password), salt, iterations, memory, parallelism, uint32(len(expectedHash)))
	return subtle.ConstantTimeCompare(computed, expectedHash) == 1, nil
}

// HashSecret 使用 Argon2id 雜湊分享連結密碼等短密鑰（至少 4 字元）。
func HashSecret(secret string) (string, error) {
	if len(secret) < 4 {
		return "", errors.New("密鑰長度不得少於 4 個字元")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("產生隨機鹽值失敗: %w", err)
	}
	hash := argon2.IDKey([]byte(secret), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	), nil
}
