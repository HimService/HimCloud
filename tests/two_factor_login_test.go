package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestTwoFactorTwoStepLoginFlow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, nil, nil, nil, logger)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	newClient := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar}
	}

	postJSON := func(c *http.Client, path, csrf string, payload any) *http.Response {
		t.Helper()
		b, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(b))
		if err != nil {
			t.Fatalf("建立請求失敗: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set(auth.CSRFHeaderName, csrf)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("呼叫 %s 失敗: %v", path, err)
		}
		return resp
	}

	// 1. 初始化管理員帳號（預設未啟用 2FA）
	adminClient := newClient()
	resp := postJSON(adminClient, "/api/v1/setup/initialize", "", map[string]string{
		"site_name": "MyCloud 2FA Test",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "StrongPass123!",
	})
	var initResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: status=%d", resp.StatusCode)
	}

	// 2. 未啟用 2FA 時：使用新 Client 直接帳密登入應一次成功
	plainClient := newClient()
	resp = postJSON(plainClient, "/api/v1/auth/login", "", map[string]string{
		"identifier": "admin",
		"password":   "StrongPass123!",
	})
	var plainLogin struct {
		TOTPRequired bool `json:"totp_required"`
		User         struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&plainLogin)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || plainLogin.TOTPRequired || plainLogin.User.Username != "admin" {
		t.Fatalf("未啟用 2FA 應直接登入成功，實際 status=%d totp_required=%v user=%q", resp.StatusCode, plainLogin.TOTPRequired, plainLogin.User.Username)
	}

	// 3. 啟用管理員帳號的 TOTP 2FA
	resp = postJSON(adminClient, "/api/v1/auth/totp/setup", initResp.CSRFToken, nil)
	var totpSetup struct {
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&totpSetup)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || totpSetup.Secret == "" {
		t.Fatalf("TOTP setup 失敗: status=%d", resp.StatusCode)
	}

	validCode, err := security.GenerateTOTPAt(totpSetup.Secret, time.Now())
	if err != nil {
		t.Fatalf("產生 TOTP 失敗: %v", err)
	}
	resp = postJSON(adminClient, "/api/v1/auth/totp/enable", initResp.CSRFToken, map[string]string{
		"code": validCode,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("啟用 TOTP 失敗: status=%d", resp.StatusCode)
	}

	// 4. 安全性驗證：啟用 2FA 後輸入錯誤密碼，不應回傳 totp_required（防帳號列舉）
	twoFactorClient := newClient()
	resp = postJSON(twoFactorClient, "/api/v1/auth/login", "", map[string]string{
		"identifier": "admin",
		"password":   "WrongPassword!",
	})
	var badPwResp struct {
		TOTPRequired bool `json:"totp_required"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&badPwResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || badPwResp.TOTPRequired {
		t.Fatalf("錯誤密碼應回傳 401 且不揭露 totp_required，實際 status=%d totp_required=%v", resp.StatusCode, badPwResp.TOTPRequired)
	}

	// 5. 第一階段登入：正確帳密應回傳 totp_required=true 與 challenge_token，且尚未核發 Session
	resp = postJSON(twoFactorClient, "/api/v1/auth/login", "", map[string]string{
		"identifier": "admin",
		"password":   "StrongPass123!",
	})
	var step1Resp struct {
		TOTPRequired   bool   `json:"totp_required"`
		ChallengeToken string `json:"challenge_token"`
		ExpiresIn      int    `json:"expires_in"`
		Username       string `json:"username"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&step1Resp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !step1Resp.TOTPRequired || step1Resp.ChallengeToken == "" || step1Resp.Username != "admin" {
		t.Fatalf("第一階段 2FA 登入回應異常: status=%d resp=%+v", resp.StatusCode, step1Resp)
	}

	// 確認尚未通過第二階段前，無法存取 /api/v1/me
	meResp, err := twoFactorClient.Get(ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatalf("呼叫 /api/v1/me 失敗: %v", err)
	}
	meResp.Body.Close()
	if meResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("未完成 2FA 驗證前不應擁有 Session，實際 status=%d", meResp.StatusCode)
	}

	// 6. 第二階段：輸入錯誤驗證碼應回傳 401 與剩餘次數
	resp = postJSON(twoFactorClient, "/api/v1/auth/login/2fa", "", map[string]string{
		"challenge_token": step1Resp.ChallengeToken,
		"totp_code":       "000000",
	})
	var wrongCodeResp struct {
		RemainingAttempts int `json:"remaining_attempts"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&wrongCodeResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || wrongCodeResp.RemainingAttempts != auth.DefaultTwoFactorMaxAttempts-1 {
		t.Fatalf("錯誤 2FA 驗證碼回應異常: status=%d remaining=%d", resp.StatusCode, wrongCodeResp.RemainingAttempts)
	}

	// 7. 第二階段：輸入正確 6 位數驗證碼應完成登入並核發 Session Cookie
	freshCode, err := security.GenerateTOTPAt(totpSetup.Secret, time.Now())
	if err != nil {
		t.Fatalf("產生 TOTP 失敗: %v", err)
	}
	resp = postJSON(twoFactorClient, "/api/v1/auth/login/2fa", "", map[string]string{
		"challenge_token": step1Resp.ChallengeToken,
		"totp_code":       freshCode,
	})
	var step2Resp struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&step2Resp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || step2Resp.User.Username != "admin" {
		t.Fatalf("第二階段 2FA 驗證失敗: status=%d user=%q", resp.StatusCode, step2Resp.User.Username)
	}

	// 確認核發 Cookie 後可正常存取 /api/v1/me
	meResp2, err := twoFactorClient.Get(ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatalf("呼叫 /api/v1/me 失敗: %v", err)
	}
	meResp2.Body.Close()
	if meResp2.StatusCode != http.StatusOK {
		t.Fatalf("完成 2FA 登入後應可存取 /api/v1/me，實際 status=%d", meResp2.StatusCode)
	}

	// 8. 防止重放攻擊：同一 challenge_token 不可再次使用
	replayClient := newClient()
	resp = postJSON(replayClient, "/api/v1/auth/login/2fa", "", map[string]string{
		"challenge_token": step1Resp.ChallengeToken,
		"totp_code":       freshCode,
	})
	var replayResp struct {
		ChallengeExpired bool `json:"challenge_expired"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&replayResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !replayResp.ChallengeExpired {
		t.Fatalf("已消費的 challenge_token 不可重用，實際 status=%d expired=%v", resp.StatusCode, replayResp.ChallengeExpired)
	}
}
