package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// OIDCDiscovery 描述 OpenID Connect Provider 的標準探索端點欄位。
type OIDCDiscovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	UserinfoEndpoint      string `json:"userinfo_endpoint"`
}

// OIDCUserInfo 描述 OIDC UserInfo 回傳的標準使用者欄位。
type OIDCUserInfo struct {
	Subject           string `json:"sub"`
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Name              string `json:"name"`
}

type oidcStateEntry struct {
	CodeVerifier string
	RedirectURI  string
	ExpiresAt    time.Time
}

const (
	// maxOIDCStates 限制同時存在於記憶體的 OIDC state 數量，防止未認證請求耗盡記憶體。
	maxOIDCStates = 2048
)

// OIDCManager 管理 OIDC PKCE State、Discovery 與 Authorization Code 交換（純 Go 零依賴）。
type OIDCManager struct {
	mu     sync.Mutex
	states map[string]oidcStateEntry
	client *http.Client
}

// NewOIDCManager 建立 OIDC 登入管理器。
func NewOIDCManager() *OIDCManager {
	return &OIDCManager{
		states: make(map[string]oidcStateEntry),
		client: security.NewSafeHTTPClient(10*time.Second, false),
	}
}

// BuildAuthorizeURL 產生含 PKCE (S256) 與防 CSRF state 的 OIDC 授權導向網址。
func (m *OIDCManager) BuildAuthorizeURL(ctx context.Context, cfg features.AuthExtensionSettings, redirectURI string) (string, error) {
	authURL, _, err := m.BuildAuthorizeURLWithState(ctx, cfg, redirectURI)
	return authURL, err
}

// BuildAuthorizeURLWithState 產生含 PKCE (S256) 的 OIDC 授權導向網址並回傳 state，供呼叫端寫入瀏覽器 Cookie 防止 Login CSRF。
func (m *OIDCManager) BuildAuthorizeURLWithState(ctx context.Context, cfg features.AuthExtensionSettings, redirectURI string) (string, string, error) {
	if !cfg.OIDCEnabled {
		return "", "", errors.New("管理員目前已停用 OIDC 單一登入")
	}
	disc, err := m.Discover(ctx, cfg.OIDCIssuerURL)
	if err != nil {
		return "", "", err
	}
	state, err := randomURLSafe(24)
	if err != nil {
		return "", "", err
	}
	verifier, err := randomURLSafe(32)
	if err != nil {
		return "", "", err
	}
	challengeSum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(challengeSum[:])

	m.mu.Lock()
	now := time.Now().UTC()
	m.cleanupExpiredLocked(now)
	if len(m.states) >= maxOIDCStates {
		m.mu.Unlock()
		return "", "", errors.New("目前 OIDC 登入請求過多，請稍後再試")
	}
	m.states[state] = oidcStateEntry{
		CodeVerifier: verifier,
		RedirectURI:  redirectURI,
		ExpiresAt:    now.Add(10 * time.Minute),
	}
	m.mu.Unlock()

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", cfg.OIDCClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return disc.AuthorizationEndpoint + "?" + q.Encode(), state, nil
}

// ExchangeCode 驗證 state、透過 PKCE 交換 Access Token 並取得 UserInfo。
func (m *OIDCManager) ExchangeCode(ctx context.Context, cfg features.AuthExtensionSettings, state, code string) (*OIDCUserInfo, error) {
	if !cfg.OIDCEnabled {
		return nil, errors.New("管理員目前已停用 OIDC 單一登入")
	}
	m.mu.Lock()
	entry, ok := m.states[state]
	delete(m.states, state)
	m.mu.Unlock()
	if !ok || time.Now().UTC().After(entry.ExpiresAt) {
		return nil, errors.New("OIDC 登入狀態無效或已過期，請重新登入")
	}
	disc, err := m.Discover(ctx, cfg.OIDCIssuerURL)
	if err != nil {
		return nil, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", entry.RedirectURI)
	form.Set("client_id", cfg.OIDCClientID)
	if cfg.OIDCClientSecret != "" {
		form.Set("client_secret", cfg.OIDCClientSecret)
	}
	form.Set("code_verifier", entry.CodeVerifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("交換 OIDC Token 失敗: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("OIDC Token 端點回傳 HTTP %d", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
		return nil, errors.New("無法解析 OIDC Access Token")
	}

	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, disc.UserinfoEndpoint, nil)
	if err != nil {
		return nil, err
	}
	uReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	uResp, err := m.client.Do(uReq)
	if err != nil {
		return nil, fmt.Errorf("取得 OIDC UserInfo 失敗: %w", err)
	}
	defer uResp.Body.Close()
	if uResp.StatusCode < 200 || uResp.StatusCode >= 300 {
		return nil, fmt.Errorf("OIDC UserInfo 端點回傳 HTTP %d", uResp.StatusCode)
	}
	var info OIDCUserInfo
	if err := json.NewDecoder(uResp.Body).Decode(&info); err != nil || info.Subject == "" {
		return nil, errors.New("無效的 OIDC UserInfo 回應")
	}
	return &info, nil
}

// Discover 讀取 Issuer 的 /.well-known/openid-configuration 文件。
func (m *OIDCManager) Discover(ctx context.Context, issuerURL string) (*OIDCDiscovery, error) {
	base := strings.TrimRight(strings.TrimSpace(issuerURL), "/")
	if base == "" {
		return nil, errors.New("尚未設定 OIDC Issuer URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("無法連線至 OIDC Discovery 端點: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OIDC Discovery 回傳 HTTP %d", resp.StatusCode)
	}
	var disc OIDCDiscovery
	if err := json.NewDecoder(resp.Body).Decode(&disc); err != nil {
		return nil, err
	}
	if disc.AuthorizationEndpoint == "" || disc.TokenEndpoint == "" || disc.UserinfoEndpoint == "" {
		return nil, errors.New("OIDC Discovery 缺少必要端點")
	}
	// 驗證 Discovery 回傳之各端點皆為合法 HTTP(S) URL 且不含嵌入式憑證，避免 javascript: 等非預期導向
	for _, ep := range []string{disc.AuthorizationEndpoint, disc.TokenEndpoint, disc.UserinfoEndpoint} {
		u, uErr := url.Parse(ep)
		if uErr != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return nil, errors.New("OIDC Discovery 包含不合法的端點網址")
		}
	}
	return &disc, nil
}

func (m *OIDCManager) cleanupExpiredLocked(now time.Time) {
	for k, v := range m.states {
		if now.After(v.ExpiresAt) {
			delete(m.states, k)
		}
	}
}

func randomURLSafe(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
