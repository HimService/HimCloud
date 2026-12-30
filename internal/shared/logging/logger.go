package logging

import (
	"log/slog"
	"net/url"
	"os"
	"strings"
)

// sensitiveQueryKeys 列出禁止在存取日誌中以明文出現的查詢參數名稱。
var sensitiveQueryKeys = map[string]struct{}{
	"token":            {},
	"access_token":     {},
	"enrollment_token": {},
	"api_key":          {},
	"secret":           {},
	"password":         {},
	"signature":        {},
}

// New 建立結構化 slog.Logger，統一系統日誌格式。
func New(level string, format string) *slog.Logger {
	var slogLevel slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		slogLevel = slog.LevelDebug
	case "warn", "warning":
		slogLevel = slog.LevelWarn
	case "error":
		slogLevel = slog.LevelError
	default:
		slogLevel = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: slogLevel,
	}

	if strings.ToLower(strings.TrimSpace(format)) == "json" {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

// RedactURLQuery 將 URL 中的敏感查詢參數（如 Signed URL 的 token）遮蔽，避免日誌洩漏憑證。
func RedactURLQuery(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := parsed.Query()
	changed := false
	for k := range q {
		if _, ok := sensitiveQueryKeys[strings.ToLower(k)]; ok {
			q.Set(k, "[REDACTED]")
			changed = true
		}
	}
	if !changed {
		return rawURL
	}
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

// MaskSecret 僅保留前 4 碼供除錯辨識，避免完整金鑰寫入日誌。
func MaskSecret(secret string) string {
	if len(secret) <= 8 {
		return "***"
	}
	return secret[:4] + "****"
}
