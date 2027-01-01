package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultTurnstileVerifyURL 為 Cloudflare Turnstile 官方伺服器端驗證端點。
	DefaultTurnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	// DefaultTurnstileTimeout 為單次人機驗證請求逾時上限，避免阻塞登入／註冊流程。
	DefaultTurnstileTimeout = 10 * time.Second
)

// TurnstileVerifier 定義 Cloudflare Turnstile 人機驗證介面，方便單元測試與未來替換驗證提供者。
type TurnstileVerifier interface {
	Verify(ctx context.Context, secretKey, token, remoteIP string) error
}

// CloudflareTurnstileVerifier 實作對 Cloudflare Turnstile siteverify API 的驗證呼叫。
type CloudflareTurnstileVerifier struct {
	endpoint   string
	httpClient *http.Client
}

// NewTurnstileVerifier 建立預設 Cloudflare Turnstile 驗證器。
func NewTurnstileVerifier(endpoint string, client *http.Client) *CloudflareTurnstileVerifier {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = DefaultTurnstileVerifyURL
	}
	if client == nil {
		client = &http.Client{Timeout: DefaultTurnstileTimeout}
	}
	return &CloudflareTurnstileVerifier{
		endpoint:   endpoint,
		httpClient: client,
	}
}

type turnstileVerifyResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
	Hostname   string   `json:"hostname"`
}

// Verify 向 Cloudflare Turnstile 驗證前端回傳的一次性權杖。
func (v *CloudflareTurnstileVerifier) Verify(ctx context.Context, secretKey, token, remoteIP string) error {
	secretKey = strings.TrimSpace(secretKey)
	token = strings.TrimSpace(token)
	if secretKey == "" {
		return errors.New("伺服器尚未設定 Cloudflare Turnstile Secret Key")
	}
	if token == "" {
		return errors.New("請先完成人機驗證（Cloudflare Turnstile）")
	}

	form := url.Values{}
	form.Set("secret", secretKey)
	form.Set("response", token)
	if ip := strings.TrimSpace(remoteIP); ip != "" {
		form.Set("remoteip", ip)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("建立 Turnstile 驗證請求失敗: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("無法連線至 Cloudflare Turnstile 驗證服務: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Cloudflare Turnstile 驗證服務回應異常 (HTTP %d)", resp.StatusCode)
	}

	var parsed turnstileVerifyResponse
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return fmt.Errorf("解析 Turnstile 驗證回應失敗: %w", err)
	}
	if !parsed.Success {
		if len(parsed.ErrorCodes) > 0 {
			return fmt.Errorf("人機驗證失敗或已過期，請重新驗證 (%s)", strings.Join(parsed.ErrorCodes, ", "))
		}
		return errors.New("人機驗證失敗或已過期，請重新驗證")
	}
	return nil
}
