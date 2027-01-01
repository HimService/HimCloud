package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/netutil"
	"github.com/mycloud/mycloud/internal/shared/security"
)

type appAPIKeyCtxKey struct{}

func applicationAPIKeyFromContext(ctx context.Context) *domain.ApplicationAPIKey {
	k, _ := ctx.Value(appAPIKeyCtxKey{}).(*domain.ApplicationAPIKey)
	return k
}

// appAPIRateLimiter 提供每組應用程式金鑰獨立的 1 分鐘滑動視窗限流保護。
type appAPIRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newAppAPIRateLimiter() *appAPIRateLimiter {
	return &appAPIRateLimiter{
		buckets: make(map[string][]time.Time),
	}
}

func (l *appAPIRateLimiter) Allow(keyID string, limitPerMin int) (allowed bool, remaining int, retryAfterSec int) {
	if limitPerMin <= 0 {
		return true, 0, 0
	}
	now := time.Now()
	cutoff := now.Add(-time.Minute)

	l.mu.Lock()
	defer l.mu.Unlock()

	// 防止大量不同金鑰佔用記憶體
	if len(l.buckets) > 10000 {
		for k, ts := range l.buckets {
			kept := pruneTimes(ts, cutoff)
			if len(kept) == 0 {
				delete(l.buckets, k)
			} else {
				l.buckets[k] = kept
			}
		}
	}

	ts := pruneTimes(l.buckets[keyID], cutoff)
	if len(ts) >= limitPerMin {
		l.buckets[keyID] = ts
		wait := int(time.Minute.Seconds() - now.Sub(ts[0]).Seconds())
		if wait < 1 {
			wait = 1
		}
		return false, 0, wait
	}
	ts = append(ts, now)
	l.buckets[keyID] = ts
	return true, limitPerMin - len(ts), 0
}

func pruneTimes(ts []time.Time, cutoff time.Time) []time.Time {
	if len(ts) == 0 {
		return nil
	}
	out := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

// mountApplicationAPI 掛載獨立的對外開發者 Application API（/api/application/v1/*）。
// 所有端點皆受「API 模式開關」、應用程式金鑰驗證（mca_...）、IP 白名單、限流與細粒度 Scope 保護。
func (s *Server) mountApplicationAPI(r chi.Router) {
	r.Route("/api/application/v1", func(app chi.Router) {
		app.Use(s.maxBodySizeMiddleware(6 << 20))
		app.Use(s.requireApplicationAPIEnabled)
		app.Use(s.requireApplicationAPIKey)

		// 金鑰驗證與基本資訊（任何有效金鑰皆可呼叫）
		app.Get("/meta", s.handleAppMeta)

		// 系統總覽
		app.With(s.requireAppScope("overview:read")).Get("/dashboard", s.handleAdminDashboard)

		// 使用者管理
		app.With(s.requireAppScope("users:read")).Get("/users", s.handleAdminListUsers)
		app.With(s.requireAppScope("users:read")).Get("/users/{id}", s.handleAppGetUser)
		app.With(s.requireAppScope("users:write")).Post("/users", s.handleAdminCreateUser)
		app.With(s.requireAppScope("users:write")).Patch("/users/{id}", s.handleAdminUpdateUser)
		app.With(s.requireAppScope("drives:read")).Get("/users/{id}/drives", s.handleAdminListUserDrives)

		// 硬碟與空間分配
		app.With(s.requireAppScope("drives:read")).Get("/drives", s.handleAdminListDrives)
		app.With(s.requireAppScope("drives:write")).Post("/drives", s.handleAdminCreateDrive)
		app.With(s.requireAppScope("drives:write")).Patch("/drives/{id}", s.handleAdminUpdateDrive)
		app.With(s.requireAppScope("drives:write")).Delete("/drives/{id}", s.handleAdminDeleteDrive)

		// 儲存方案管理
		app.With(s.requireAppScope("plans:read")).Get("/plans", s.handleAdminListPlans)
		app.With(s.requireAppScope("plans:write")).Post("/plans", s.handleAdminCreatePlan)
		app.With(s.requireAppScope("plans:write")).Patch("/plans/{id}", s.handleAdminUpdatePlan)
		app.With(s.requireAppScope("plans:write")).Delete("/plans/{id}", s.handleAdminDeletePlan)

		// 節點查詢、監控與維護
		app.With(s.requireAppScope("nodes:read")).Get("/nodes", s.handleAdminListNodes)
		app.With(s.requireAppScope("nodes:read")).Get("/nodes/{id}", s.handleAdminGetNode)
		app.With(s.requireAppScope("nodes:read")).Get("/nodes/{id}/metrics", s.handleAdminGetNodeMetrics)
		app.With(s.requireAppScope("nodes:write")).Post("/nodes/{id}/maintenance", s.handleAdminToggleNodeMaintenance)

		// 兌換碼與邀請碼
		app.With(s.requireAppScope("redeem:read")).Get("/redeem-codes", s.handleAdminListRedeemCodes)
		app.With(s.requireAppScope("redeem:write")).Post("/redeem-codes", s.handleAdminCreateRedeemCode)
		app.With(s.requireAppScope("redeem:write")).Delete("/redeem-codes/{id}", s.handleAdminRevokeRedeemCode)
		app.With(s.requireAppScope("redeem:read")).Get("/redeem-records", s.handleAdminListRedeemRecords)

		app.With(s.requireAppScope("invites:read")).Get("/invites", s.handleAdminListInvites)
		app.With(s.requireAppScope("invites:write")).Post("/invites", s.handleAdminCreateInvite)
		app.With(s.requireAppScope("invites:write")).Delete("/invites/{id}", s.handleAdminRevokeInvite)

		// 系統稽核日誌
		app.With(s.requireAppScope("audit:read")).Get("/audit-logs", s.handleAdminListAuditLogs)
	})
}

func (s *Server) requireApplicationAPIEnabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.featMgr == nil || !s.featMgr.Get(r.Context()).ApplicationAPI.Enabled {
			writeError(w, http.StatusServiceUnavailable, "Application API 模式目前未啟用，請於管理員後台開啟")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireApplicationAPIKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authHeader) <= 7 || !strings.EqualFold(authHeader[:7], "Bearer ") {
			writeError(w, http.StatusUnauthorized, "缺少 Authorization: Bearer mca_... 應用程式金鑰")
			return
		}
		rawKey := strings.TrimSpace(authHeader[7:])
		if !strings.HasPrefix(rawKey, domain.ApplicationAPIKeyPrefix) {
			writeError(w, http.StatusUnauthorized, "金鑰格式錯誤：Application API 僅接受 mca_ 開頭的應用程式金鑰")
			return
		}

		key, err := s.fullStore.GetApplicationAPIKeyByHash(r.Context(), security.SHA256Hex(rawKey))
		if err != nil {
			writeError(w, http.StatusUnauthorized, "無效的應用程式金鑰")
			return
		}
		if !key.IsActive {
			writeError(w, http.StatusForbidden, "此應用程式金鑰目前已停用")
			return
		}
		now := time.Now().UTC()
		if key.IsExpired(now) {
			writeError(w, http.StatusUnauthorized, "此應用程式金鑰已過期")
			return
		}

		cfg := s.featMgr.Get(r.Context()).ApplicationAPI
		clientIP := s.authSvc.ClientIP(r)
		if cfg.RequireIPWhitelist && len(key.AllowedIPs) == 0 {
			writeError(w, http.StatusForbidden, "系統已強制啟用 IP 白名單，請先於後台為此金鑰設定允許 IP")
			return
		}
		if !key.AllowsIP(clientIP) {
			writeError(w, http.StatusForbidden, "來源 IP 不在此應用程式金鑰的允許白名單內")
			return
		}

		if cfg.RateLimitPerMinute > 0 && s.appAPILimiter != nil {
			allowed, remaining, retryAfter := s.appAPILimiter.Allow(key.ID, cfg.RateLimitPerMinute)
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(cfg.RateLimitPerMinute))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				writeError(w, http.StatusTooManyRequests, "請求頻率超過上限，請稍後再試")
				return
			}
		}

		_ = s.fullStore.TouchApplicationAPIKey(r.Context(), key.ID, clientIP, now)
		ctx := context.WithValue(r.Context(), appAPIKeyCtxKey{}, key)
		ctx = auth.WithApplicationActor(ctx, key)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireAppScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := applicationAPIKeyFromContext(r.Context())
			if key == nil || !key.HasScope(scope) {
				writeError(w, http.StatusForbidden, "此應用程式金鑰缺少必要權限: "+scope)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// handleAppMeta 供開發者驗證金鑰有效性並查詢權限與系統版本。
func (s *Server) handleAppMeta(w http.ResponseWriter, r *http.Request) {
	key := applicationAPIKeyFromContext(r.Context())
	cfg := s.featMgr.Get(r.Context()).ApplicationAPI
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"service":               "mycloud-application-api",
		"api_version":           "v1",
		"panel_version":         PanelVersion,
		"rate_limit_per_minute": cfg.RateLimitPerMinute,
		"key": map[string]any{
			"id":          key.ID,
			"name":        key.Name,
			"prefix":      key.Prefix,
			"scopes":      key.Scopes,
			"allowed_ips": key.AllowedIPs,
			"expires_at":  key.ExpiresAt,
		},
	})
}

// handleAppGetUser 依使用者 ID 查詢單筆使用者基本資料。
func (s *Server) handleAppGetUser(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(chi.URLParam(r, "id"))
	if userID == "" {
		writeError(w, http.StatusBadRequest, "缺少使用者 ID")
		return
	}
	u, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定的使用者")
			return
		}
		writeError(w, http.StatusInternalServerError, "查詢使用者失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

// --- 管理後台 Application API 開關與金鑰管理（僅限瀏覽器管理員 Session） ---

func (s *Server) handleAdminGetApplicationAPISettings(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context()).ApplicationAPI
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": cfg,
		"scopes":   domain.AllowedApplicationAPIScopes,
	})
}

func (s *Server) handleAdminSaveApplicationAPISettings(w http.ResponseWriter, r *http.Request) {
	var req features.ApplicationAPISettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的設定格式")
		return
	}
	cur := s.featMgr.Get(r.Context())
	cur.ApplicationAPI = req
	saved, err := s.featMgr.Save(r.Context(), cur, false, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	admin := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.application_api.settings",
		TargetType: "settings",
		TargetID:   "application_api",
		IPAddress:  s.authSvc.ClientIP(r),
		Detail: fmt.Sprintf("更新 Application API 模式設定（enabled=%v, public_docs=%v, rate_limit=%d, require_ip_whitelist=%v）",
			saved.ApplicationAPI.Enabled, saved.ApplicationAPI.PublicDocsEnabled,
			saved.ApplicationAPI.RateLimitPerMinute, saved.ApplicationAPI.RequireIPWhitelist),
		CreatedAt: time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": saved.ApplicationAPI,
		"message":  "Application API 模式設定已儲存並即時生效",
	})
}

func (s *Server) handleAdminListApplicationAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.fullStore.ListApplicationAPIKeys(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取應用程式金鑰清單失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Server) handleAdminCreateApplicationAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string   `json:"name"`
		Description   string   `json:"description"`
		Scopes        []string `json:"scopes"`
		AllowedIPs    []string `json:"allowed_ips"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "請輸入應用程式金鑰名稱")
		return
	}
	scopes, err := normalizeApplicationScopes(req.Scopes)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(scopes) == 0 {
		writeError(w, http.StatusBadRequest, "請至少選擇一項 API 權限範圍（Scopes）")
		return
	}
	allowedIPs, err := normalizeAllowedIPs(req.AllowedIPs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.featMgr.Get(r.Context()).ApplicationAPI.RequireIPWhitelist && len(allowedIPs) == 0 {
		writeError(w, http.StatusBadRequest, "系統目前已強制要求 IP 白名單，請至少填寫一組允許的 IP 或 CIDR")
		return
	}
	if req.ExpiresInDays < 0 || req.ExpiresInDays > 3650 {
		writeError(w, http.StatusBadRequest, "有效天數須介於 0（永不過期）至 3650 天之間")
		return
	}
	var expiresAt *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		expiresAt = &t
	}
	randHex, err := security.GenerateRandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生隨機金鑰失敗")
		return
	}
	rawKey := domain.ApplicationAPIKeyPrefix + randHex
	admin := auth.UserFromContext(r.Context())
	now := time.Now().UTC()
	k := &domain.ApplicationAPIKey{
		ID:          uuid.NewString(),
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Prefix:      rawKey[:12],
		KeyHash:     security.SHA256Hex(rawKey),
		Scopes:      scopes,
		AllowedIPs:  allowedIPs,
		IsActive:    true,
		CreatedBy:   admin.ID,
		ExpiresAt:   expiresAt,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.fullStore.CreateApplicationAPIKey(r.Context(), k); err != nil {
		writeError(w, http.StatusInternalServerError, "儲存應用程式金鑰失敗")
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.application_api.key_create",
		TargetType: "application_api_key",
		TargetID:   k.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("建立應用程式金鑰 %s（%s），權限：%s", k.Name, k.Prefix, strings.Join(k.Scopes, ",")),
		CreatedAt:  now,
	})
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":     k,
		"raw_key": rawKey, // 明文金鑰僅於建立時回傳一次
	})
}

func (s *Server) handleAdminUpdateApplicationAPIKey(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	existing, err := s.fullStore.GetApplicationAPIKeyByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定的應用程式金鑰")
			return
		}
		writeError(w, http.StatusInternalServerError, "讀取應用程式金鑰失敗")
		return
	}
	var req struct {
		Name        *string  `json:"name"`
		Description *string  `json:"description"`
		Scopes      []string `json:"scopes"`
		AllowedIPs  []string `json:"allowed_ips"`
		HasIPs      bool     `json:"update_allowed_ips"`
		IsActive    *bool    `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	if req.Name != nil {
		n := strings.TrimSpace(*req.Name)
		if n == "" {
			writeError(w, http.StatusBadRequest, "金鑰名稱不可為空")
			return
		}
		existing.Name = n
	}
	if req.Description != nil {
		existing.Description = strings.TrimSpace(*req.Description)
	}
	if len(req.Scopes) > 0 {
		scopes, err := normalizeApplicationScopes(req.Scopes)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(scopes) == 0 {
			writeError(w, http.StatusBadRequest, "請至少保留一項權限範圍")
			return
		}
		existing.Scopes = scopes
	}
	if req.HasIPs || req.AllowedIPs != nil {
		ips, err := normalizeAllowedIPs(req.AllowedIPs)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		existing.AllowedIPs = ips
	}
	if req.IsActive != nil {
		existing.IsActive = *req.IsActive
	}
	if err := s.fullStore.UpdateApplicationAPIKey(r.Context(), existing); err != nil {
		writeError(w, http.StatusInternalServerError, "更新應用程式金鑰失敗")
		return
	}
	admin := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.application_api.key_update",
		TargetType: "application_api_key",
		TargetID:   existing.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("更新應用程式金鑰 %s（active=%v）", existing.Name, existing.IsActive),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"key": existing})
}

func (s *Server) handleAdminDeleteApplicationAPIKey(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	existing, err := s.fullStore.GetApplicationAPIKeyByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定的應用程式金鑰")
			return
		}
		writeError(w, http.StatusInternalServerError, "讀取應用程式金鑰失敗")
		return
	}
	if err := s.fullStore.DeleteApplicationAPIKey(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "撤銷應用程式金鑰失敗")
		return
	}
	admin := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.application_api.key_delete",
		TargetType: "application_api_key",
		TargetID:   id,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     fmt.Sprintf("撤銷並刪除應用程式金鑰 %s（%s）", existing.Name, existing.Prefix),
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"message": "已撤銷應用程式金鑰"})
}

func normalizeApplicationScopes(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		sc := strings.ToLower(strings.TrimSpace(item))
		if sc == "" {
			continue
		}
		if !domain.IsValidApplicationAPIScope(sc) {
			return nil, fmt.Errorf("不支援的 Application API 權限範圍: %s", sc)
		}
		if _, dup := seen[sc]; dup {
			continue
		}
		seen[sc] = struct{}{}
		out = append(out, sc)
	}
	return out, nil
}

func normalizeAllowedIPs(raw []string) ([]string, error) {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		ip := strings.TrimSpace(entry)
		if ip == "" {
			continue
		}
		if _, dup := seen[ip]; dup {
			continue
		}
		seen[ip] = struct{}{}
		out = append(out, ip)
	}
	if len(out) > 0 {
		if _, err := netutil.ParseCIDRList(out); err != nil {
			return nil, fmt.Errorf("IP 白名單格式錯誤: %w", err)
		}
	}
	return out, nil
}
