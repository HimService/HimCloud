package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/netutil"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	SessionCookieName = "mycloud_session"
	CSRFCookieName    = "mycloud_csrf"
	CSRFHeaderName    = "X-CSRF-Token"
)

type ctxKey string

const (
	ctxUserKey       ctxKey = "auth_user"
	ctxSessionKey    ctxKey = "auth_session"
	ctxAuthMethodKey ctxKey = "auth_method"
	ctxAPIKeyKey     ctxKey = "auth_api_key"
)

// APIKeyFromContext 取得本次請求所使用的 API Key（若是 Session Cookie 登入則回傳 nil）。
func APIKeyFromContext(ctx context.Context) *domain.APIKey {
	if v, ok := ctx.Value(ctxAPIKeyKey).(*domain.APIKey); ok {
		return v
	}
	return nil
}

const (
	AuthMethodSession = "session"
	AuthMethodAPIKey  = "api_key"
)

// ErrAccountDisabled 表示帳號已遭停權，僅於密碼驗證通過後回傳以避免未授權帳號枚舉。
var ErrAccountDisabled = errors.New("此帳號已被停權，請聯繫管理員")

// Service 管理初始化安裝、登入登出、兩階段 2FA 挑戰、Session Cookie、CSRF 防護與登入限流。
type Service struct {
	store          domain.Store
	cfg            *config.Config
	limiter        *loginLimiter
	totpLimiter    *loginLimiter
	publicLimiter  *loginLimiter
	challenges     *TwoFactorChallengeStore
	ipResolver     *netutil.RealIPResolver
	initMu         sync.Mutex
	totpReplayMu   sync.Mutex
	lastTOTPStep   map[string]int64
}

// NewService 建立認證服務。
func NewService(store domain.Store, cfg *config.Config) *Service {
	maxAttempts := cfg.Security.LoginMaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 10
	}
	windowSec := cfg.Security.LoginWindowSec
	if windowSec <= 0 {
		windowSec = 300
	}
	return &Service{
		store:         store,
		cfg:           cfg,
		limiter:       newLoginLimiter(maxAttempts, time.Duration(windowSec)*time.Second),
		totpLimiter:   newLoginLimiter(5, 5*time.Minute),
		publicLimiter: newLoginLimiter(10, 5*time.Minute),
		challenges:    NewTwoFactorChallengeStore(DefaultTwoFactorChallengeTTL, DefaultTwoFactorMaxAttempts),
		ipResolver:    netutil.NewRealIPResolver(cfg.Security.TrustedProxies),
		lastTOTPStep:  make(map[string]int64),
	}
}

// IsInitialized 回傳系統是否已完成首位管理員初始化。
func (s *Service) IsInitialized(ctx context.Context) (bool, error) {
	count, err := s.store.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// SetupRequest 初始化安裝精靈輸入參數。
type SetupRequest struct {
	SiteName   string `json:"site_name"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Password   string `json:"password"`
	SetupToken string `json:"setup_token"`
}

// Initialize 建立首位管理員帳號與預設硬碟（若存在內建節點），僅能在系統未初始化時執行一次。
func (s *Service) Initialize(ctx context.Context, req SetupRequest, clientIP string) (*domain.User, error) {
	// 以互斥鎖防止併發初始化 TOCTOU 競態建立多位管理員
	s.initMu.Lock()
	defer s.initMu.Unlock()

	if requiredToken := strings.TrimSpace(s.cfg.Security.SetupToken); requiredToken != "" {
		if !security.ConstantTimeEqual(strings.TrimSpace(req.SetupToken), requiredToken) {
			return nil, errors.New("無效的系統初始化權杖（SETUP_TOKEN）")
		}
	}

	initialized, err := s.IsInitialized(ctx)
	if err != nil {
		return nil, err
	}
	if initialized {
		return nil, domain.ErrConflict
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)
	if len(req.Username) < 3 {
		return nil, errors.New("管理員帳號至少需要 3 個字元")
	}
	if !strings.Contains(req.Email, "@") {
		return nil, errors.New("請輸入有效的電子郵件地址")
	}

	hash, err := security.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	adminUser := &domain.User{
		ID:             uuid.NewString(),
		Username:       req.Username,
		Email:          strings.ToLower(req.Email),
		PasswordHash:   hash,
		Role:           domain.RoleAdmin,
		PlanID:         "plan-admin",
		StorageLimitGB: 1024,
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if err := s.store.CreateUser(ctx, adminUser); err != nil {
		return nil, err
	}

	if siteName := strings.TrimSpace(req.SiteName); siteName != "" {
		_ = s.store.SetSetting(ctx, "site_name", siteName)
	}

	// 若 All-in-One 模式已有內建本機節點，自動為管理員建立預設「我的硬碟」
	if localNode, err := s.store.GetLocalNode(ctx); err == nil && localNode != nil {
		quotaBytes := adminUser.StorageLimitGB * 1024 * 1024 * 1024
		if localNode.StorageLimitBytes > 0 && quotaBytes > localNode.StorageLimitBytes {
			quotaBytes = localNode.StorageLimitBytes
		}
		_ = s.store.CreateDrive(ctx, &domain.Drive{
			ID:          uuid.NewString(),
			OwnerUserID: adminUser.ID,
			NodeID:      localNode.ID,
			Name:        "我的硬碟",
			IsShared:    false,
			QuotaBytes:  quotaBytes,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
	}

	_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     adminUser.ID,
		Username:   adminUser.Username,
		Action:     "system.initialize",
		TargetType: "user",
		TargetID:   adminUser.ID,
		IPAddress:  clientIP,
		Detail:     "完成系統初始化並建立首位管理員帳號",
		CreatedAt:  now,
	})

	return adminUser, nil
}

// VerifyCredentials 驗證帳號密碼、停權狀態與登入限流，但不直接核發 Session。
// 適用於兩階段登入流程（先驗帳密，再決定直接核發 Session 或進入 2FA 挑戰介面）。
func (s *Service) VerifyCredentials(ctx context.Context, identifier, password, clientIP string) (*domain.User, error) {
	normID := strings.ToLower(strings.TrimSpace(identifier))
	rateKey := clientIP + ":" + normID
	acctKey := "acct:" + normID
	if !s.limiter.Allow(rateKey) || !s.limiter.Allow(acctKey) {
		return nil, errors.New("登入失敗次數過多，請稍後再試")
	}

	user, err := s.store.GetUserByUsernameOrEmail(ctx, identifier)
	if err != nil {
		s.limiter.RecordFailure(rateKey)
		s.limiter.RecordFailure(acctKey)
		return nil, domain.ErrUnauthorized
	}

	ok, err := security.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		s.limiter.RecordFailure(rateKey)
		s.limiter.RecordFailure(acctKey)
		return nil, domain.ErrUnauthorized
	}

	// 密碼驗證通過後才檢查停權狀態，防止未驗證即洩漏帳號停權資訊與時序差異
	if !user.IsActive {
		return nil, ErrAccountDisabled
	}

	s.limiter.Reset(rateKey)
	s.limiter.Reset(acctKey)
	return user, nil
}

// IssueSession 為已通過驗證的使用者建立工作階段、寫入稽核紀錄並回傳 Session 與 CSRF Token。
func (s *Service) IssueSession(ctx context.Context, user *domain.User, clientIP, userAgent, auditDetail string) (string, string, error) {
	rawSessionToken, err := security.GenerateRandomHex(32)
	if err != nil {
		return "", "", err
	}
	csrfToken, err := security.GenerateRandomHex(24)
	if err != nil {
		return "", "", err
	}

	if strings.TrimSpace(auditDetail) == "" {
		auditDetail = "使用者登入成功"
	}

	now := time.Now().UTC()
	sess := &domain.Session{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TokenHash: security.SHA256Hex(rawSessionToken),
		CSRFToken: csrfToken,
		IPAddress: clientIP,
		UserAgent: userAgent,
		ExpiresAt: now.Add(s.cfg.SessionTTL()),
		CreatedAt: now,
	}

	if err := s.store.CreateSession(ctx, sess); err != nil {
		return "", "", fmt.Errorf("建立工作階段失敗: %w", err)
	}
	_ = s.store.TouchUserLogin(ctx, user.ID, now)
	_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "auth.login",
		TargetType: "session",
		TargetID:   sess.ID,
		IPAddress:  clientIP,
		Detail:     auditDetail,
		CreatedAt:  now,
	})

	return rawSessionToken, csrfToken, nil
}

// Login 驗證帳密並簽發 HttpOnly Session Cookie 與 CSRF Cookie（單階段流程）。
func (s *Service) Login(ctx context.Context, identifier, password, clientIP, userAgent string) (*domain.User, string, string, error) {
	user, err := s.VerifyCredentials(ctx, identifier, password, clientIP)
	if err != nil {
		return nil, "", "", err
	}
	rawSessionToken, csrfToken, err := s.IssueSession(ctx, user, clientIP, userAgent, "使用者登入成功")
	if err != nil {
		return nil, "", "", err
	}
	return user, rawSessionToken, csrfToken, nil
}

// CreateTwoFactorChallenge 在帳密驗證通過後，為啟用 2FA 的使用者核發限時單次挑戰憑證。
func (s *Service) CreateTwoFactorChallenge(user *domain.User, clientIP, userAgent string) (string, time.Time, error) {
	return s.challenges.Create(user.ID, user.Username, clientIP, userAgent)
}

// CompleteTwoFactorLogin 驗證第二階段 2FA 挑戰憑證與 6 位數 TOTP 驗證碼，通過後正式核發 Session。
func (s *Service) CompleteTwoFactorLogin(ctx context.Context, challengeToken, totpCode, clientIP, userAgent string) (*domain.User, string, string, int, error) {
	ch, err := s.challenges.Peek(strings.TrimSpace(challengeToken))
	if err != nil {
		return nil, "", "", 0, err
	}

	user, err := s.store.GetUserByID(ctx, ch.UserID)
	if err != nil || !user.IsActive {
		_, _ = s.challenges.Consume(strings.TrimSpace(challengeToken))
		return nil, "", "", 0, errors.New("此帳號狀態異常，請聯繫管理員")
	}

	extStore, ok := s.store.(domain.ExtendedStore)
	if !ok {
		return nil, "", "", 0, errors.New("系統未啟用 2FA 儲存介面")
	}
	totp, err := extStore.GetUserTOTP(ctx, user.ID)
	if err != nil || !totp.Enabled {
		_, _ = s.challenges.Consume(strings.TrimSpace(challengeToken))
		return nil, "", "", 0, ErrChallengeInvalid
	}

	if !s.totpLimiter.Allow(user.ID) {
		return nil, "", "", 0, ErrChallengeLocked
	}
	codeTrim := strings.TrimSpace(totpCode)
	matchedStep, ok := security.VerifyTOTPCodeStep(totp.Secret, codeTrim, time.Now())
	usedRecovery := false
	if !ok {
		// 嘗試以一次性 2FA 備用救援碼驗證（去除連字號與空白後轉大寫計算雜湊）
		if fullStore, okFS := s.store.(domain.FullStore); okFS {
			norm := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(codeTrim, "-", ""), " ", ""))
			if len(norm) >= 8 {
				if consumed, rErr := fullStore.ConsumeTOTPRecoveryCode(ctx, user.ID, security.SHA256Hex(norm)); rErr == nil && consumed {
					ok = true
					usedRecovery = true
				}
			}
		}
	}
	if !ok {
		s.totpLimiter.RecordFailure(user.ID)
		remaining, revoked := s.challenges.RecordFailure(strings.TrimSpace(challengeToken))
		if revoked {
			return nil, "", "", 0, ErrChallengeLocked
		}
		return nil, "", "", remaining, ErrInvalidTOTPCode
	}

	// TOTP 重放防護：同一 30 秒時間步的驗證碼禁止於登入流程中重複使用
	if !usedRecovery {
		s.totpReplayMu.Lock()
		if last, exists := s.lastTOTPStep[user.ID]; exists && matchedStep <= last {
			s.totpReplayMu.Unlock()
			return nil, "", "", 0, ErrInvalidTOTPCode
		}
		s.lastTOTPStep[user.ID] = matchedStep
		s.totpReplayMu.Unlock()
	}
	s.totpLimiter.Reset(user.ID)

	// 驗證通過後立即單次消費憑證，防止重放攻擊
	if _, err := s.challenges.Consume(strings.TrimSpace(challengeToken)); err != nil {
		return nil, "", "", 0, err
	}

	auditMsg := "使用者通過雙因素驗證登入成功"
	if usedRecovery {
		auditMsg = "使用者透過一次性備用救援碼完成 2FA 登入"
	}
	rawToken, csrfToken, err := s.IssueSession(ctx, user, clientIP, userAgent, auditMsg)
	if err != nil {
		return nil, "", "", 0, err
	}
	return user, rawToken, csrfToken, 0, nil
}

// Logout 撤銷資料庫中的工作階段。
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.store.DeleteSessionByTokenHash(ctx, security.SHA256Hex(rawToken))
}

// SetAuthCookies 將 HttpOnly Session Cookie 與前端可讀取的 CSRF Cookie 寫入回應。
func (s *Service) SetAuthCookies(w http.ResponseWriter, rawSessionToken, csrfToken string) {
	maxAge := int(s.cfg.SessionTTL().Seconds())
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawSessionToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.Security.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    csrfToken,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: false, // 前端需讀取後放入 X-CSRF-Token Header
		Secure:   s.cfg.Security.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearAuthCookies 清除認證相關 Cookie。
func (s *Service) ClearAuthCookies(w http.ResponseWriter) {
	for _, name := range []string{SessionCookieName, CSRFCookieName} {
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			HttpOnly: name == SessionCookieName,
			Secure:   s.cfg.Security.CookieSecure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

// RequireAuth 驗證 Session Cookie（含寫入型 CSRF 防護）或個人 API Key (Authorization: Bearer mc_...)。
func (s *Service) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 方式 1：API Key 認證（供桌面同步程式、WebDAV、S3、自動化腳本使用）
		if authHeader := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(authHeader, "Bearer mc_") {
			rawKey := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			if fullStore, ok := s.store.(domain.FullStore); ok {
				apiKey, err := fullStore.GetAPIKeyByHash(r.Context(), security.SHA256Hex(rawKey))
				if err != nil {
					writeAuthError(w, http.StatusUnauthorized, "無效的 API Key")
					return
				}
				if apiKey.IsExpired(time.Now().UTC()) {
					writeAuthError(w, http.StatusUnauthorized, "此 API Key 已過期")
					return
				}
				if isMutatingMethod(r.Method) {
					if !apiKey.HasScope("write") && !apiKey.HasScope("sync") {
						writeAuthError(w, http.StatusForbidden, "此 API Key 缺乏寫入權限（需要 write 或 sync scope）")
						return
					}
				} else {
					if !apiKey.HasScope("read") && !apiKey.HasScope("sync") && !apiKey.HasScope("write") {
						writeAuthError(w, http.StatusForbidden, "此 API Key 缺乏讀取權限（需要 read 或 sync scope）")
						return
					}
				}
				user, err := s.store.GetUserByID(r.Context(), apiKey.UserID)
				if err != nil || !user.IsActive {
					writeAuthError(w, http.StatusUnauthorized, "帳號狀態異常")
					return
				}
				plan, e := s.store.GetPlanByID(r.Context(), user.PlanID)
				if e != nil || plan.Policy.DisableSync {
					writeAuthError(w, 403, "方案未開放桌面同步與個人 API 存取")
					return
				}
				_ = fullStore.TouchAPIKey(r.Context(), apiKey.ID, time.Now().UTC())
				ctx := context.WithValue(r.Context(), ctxUserKey, user)
				ctx = context.WithValue(ctx, ctxAuthMethodKey, AuthMethodAPIKey)
				ctx = context.WithValue(ctx, ctxAPIKeyKey, apiKey)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
		}

		// 方式 2：HttpOnly Session Cookie + 寫入型 CSRF 防護
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			writeAuthError(w, http.StatusUnauthorized, "請先登入系統")
			return
		}

		sess, err := s.store.GetSessionByTokenHash(r.Context(), security.SHA256Hex(cookie.Value))
		if err != nil || time.Now().UTC().After(sess.ExpiresAt) {
			writeAuthError(w, http.StatusUnauthorized, "登入狀態已失效，請重新登入")
			return
		}

		// 寫入型 API（POST / PUT / PATCH / DELETE）強制驗證 CSRF Token
		if isMutatingMethod(r.Method) {
			headerToken := r.Header.Get(CSRFHeaderName)
			if headerToken == "" || !security.ConstantTimeEqual(headerToken, sess.CSRFToken) {
				writeAuthError(w, http.StatusForbidden, "CSRF 驗證失敗，請重新整理頁面後再試")
				return
			}
		}

		user, err := s.store.GetUserByID(r.Context(), sess.UserID)
		if err != nil || !user.IsActive {
			writeAuthError(w, http.StatusUnauthorized, "帳號狀態異常，請重新登入")
			return
		}

		ctx := context.WithValue(r.Context(), ctxUserKey, user)
		ctx = context.WithValue(ctx, ctxSessionKey, sess)
		ctx = context.WithValue(ctx, ctxAuthMethodKey, AuthMethodSession)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireSessionOnly 限制高敏感操作（管理員、2FA、API Key 管理等）僅能透過瀏覽器 Session 執行，禁止 API Key 存取。
func (s *Service) RequireSessionOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsAPIKeyAuth(r.Context()) {
			writeAuthError(w, http.StatusForbidden, "此操作不允許透過個人 API Key 執行，請使用瀏覽器登入操作")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsAPIKeyAuth 回傳目前請求是否為個人 API Key 認證。
func IsAPIKeyAuth(ctx context.Context) bool {
	m, _ := ctx.Value(ctxAuthMethodKey).(string)
	return m == AuthMethodAPIKey
}

// AuthenticateSession 供公開分享等選配登入端點驗證請求是否附帶有效的已登入 Session Cookie。
func (s *Service) AuthenticateSession(r *http.Request) (*domain.User, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, domain.ErrUnauthorized
	}
	sess, err := s.store.GetSessionByTokenHash(r.Context(), security.SHA256Hex(cookie.Value))
	if err != nil || time.Now().UTC().After(sess.ExpiresAt) {
		return nil, domain.ErrUnauthorized
	}
	user, err := s.store.GetUserByID(r.Context(), sess.UserID)
	if err != nil || !user.IsActive {
		return nil, domain.ErrUnauthorized
	}
	return user, nil
}

// AllowTOTP / RecordTOTPFailure / ResetTOTP 供各 2FA 端點共用使用者層級限流。
func (s *Service) AllowTOTP(userID string) bool    { return s.totpLimiter.Allow(userID) }
func (s *Service) RecordTOTPFailure(userID string) { s.totpLimiter.RecordFailure(userID) }
func (s *Service) ResetTOTP(userID string)         { s.totpLimiter.Reset(userID) }

// AllowPublicAction / RecordPublicFailure / ResetPublicAction 供公開分享解鎖與檔案收集端點限流。
func (s *Service) AllowPublicAction(key string) bool   { return s.publicLimiter.Allow(key) }
func (s *Service) RecordPublicFailure(key string)      { s.publicLimiter.RecordFailure(key) }
func (s *Service) ResetPublicAction(key string)        { s.publicLimiter.Reset(key) }

// RevokeUserSessions 撤銷指定使用者的其他（或全部，當 keepSessionID 為空）登入工作階段。
func (s *Service) RevokeUserSessions(ctx context.Context, userID, keepSessionID string) error {
	return s.store.RevokeOtherDevices(ctx, userID, keepSessionID)
}

// ClientIP 僅在請求來源命中受信任代理時才採信 CF-Connecting-IP / X-Forwarded-For，防止偽造 IP 繞過限流與稽核日誌。
func (s *Service) ClientIP(r *http.Request) string {
	return s.ipResolver.ClientIP(r)
}

// InspectRequestIP 回傳本次請求的詳細真實 IP 與 Cloudflare 標頭診斷資訊。
func (s *Service) InspectRequestIP(r *http.Request) netutil.RealIPInspection {
	return s.ipResolver.Inspect(r)
}

// SimulateInspectRequestIP 以草稿代理規則進行 Dry-Run 真實 IP 解析，不影響目前線上規則。
func (s *Service) SimulateInspectRequestIP(
	r *http.Request,
	trustLocalCloudflared, trustCloudflareCIDRs bool,
	extraEntries []string,
) (netutil.RealIPInspection, int, error) {
	return s.ipResolver.SimulateInspect(r, trustLocalCloudflared, trustCloudflareCIDRs, extraEntries)
}

// UpdateTrustedProxyRules 熱套用管理後台設定的 Cloudflare／額外受信任代理規則。
func (s *Service) UpdateTrustedProxyRules(trustLocalCloudflared, trustCloudflareCIDRs bool, extraEntries []string) error {
	return s.ipResolver.UpdateDynamicRules(trustLocalCloudflared, trustCloudflareCIDRs, extraEntries)
}

// TrustedProxyCount 回傳目前生效的受信任代理規則總數。
func (s *Service) TrustedProxyCount() int {
	return s.ipResolver.TrustedCount()
}

// RequireAdmin 限制僅管理員角色可存取。
func (s *Service) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := UserFromContext(r.Context())
		if user == nil || user.Role != domain.RoleAdmin {
			writeAuthError(w, http.StatusForbidden, "需要管理員權限才能執行此操作")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// UserFromContext 從 Request Context 取得已驗證的使用者。
func UserFromContext(ctx context.Context) *domain.User {
	u, _ := ctx.Value(ctxUserKey).(*domain.User)
	return u
}

// WithApplicationActor 為已通過 Application API 金鑰驗證的請求注入稽核用虛擬管理員身分，
// 使現有管理端點可重用同一套業務邏輯與稽核日誌機制，同時標記來源為應用程式金鑰。
func WithApplicationActor(ctx context.Context, key *domain.ApplicationAPIKey) context.Context {
	if key == nil {
		return ctx
	}
	actor := &domain.User{
		ID:       "app:" + key.ID,
		Username: "app:" + key.Name,
		Role:     domain.RoleAdmin,
		IsActive: true,
	}
	ctx = context.WithValue(ctx, ctxUserKey, actor)
	ctx = context.WithValue(ctx, ctxAuthMethodKey, "application_api")
	return ctx
}

// ExtractClientIP 安全取得來源 IP（預設僅回傳 RemoteAddr，避免未設定 TrustedProxies 時遭客戶端標頭偽造）。
func ExtractClientIP(r *http.Request) string {
	return netutil.RemoteAddrIP(r.RemoteAddr)
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func writeAuthError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(fmt.Sprintf(`{"error":%q}`, msg)))
}

// loginLimiter 簡易記憶體滑動視窗限流器，防止暴力破解密碼。
type loginLimiter struct {
	mu          sync.Mutex
	maxAttempts int
	window      time.Duration
	attempts    map[string][]time.Time
}

func newLoginLimiter(maxAttempts int, window time.Duration) *loginLimiter {
	return &loginLimiter{
		maxAttempts: maxAttempts,
		window:      window,
		attempts:    make(map[string][]time.Time),
	}
}

func (l *loginLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.prune(key, time.Now())
	return len(l.attempts[key]) < l.maxAttempts
}

func (l *loginLimiter) RecordFailure(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// 防止大量不同鍵值耗盡記憶體：達上限時先行清理過期鍵
	if len(l.attempts) >= 10000 {
		for k := range l.attempts {
			l.prune(k, now)
		}
		if len(l.attempts) >= 10000 {
			return
		}
	}
	l.prune(key, now)
	l.attempts[key] = append(l.attempts[key], now)
}

func (l *loginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func (l *loginLimiter) prune(key string, now time.Time) {
	list := l.attempts[key]
	if len(list) == 0 {
		return
	}
	cutoff := now.Add(-l.window)
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(l.attempts, key)
	} else {
		l.attempts[key] = kept
	}
}

func CurrentSessionID(ctx context.Context) string {
	if sess, ok := ctx.Value(ctxSessionKey).(*domain.Session); ok {
		return sess.ID
	}
	return ""
}
