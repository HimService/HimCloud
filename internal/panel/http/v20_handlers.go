package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/notifier"
	"github.com/mycloud/mycloud/internal/panel/redeem"
	"github.com/mycloud/mycloud/internal/panel/remotedl"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const oidcStateCookieName = "mycloud_oidc_state"

// --- Phase 1: 空間／方案兌換碼 ---

func (s *Server) handleUserRedeemCode(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var req struct {
		Code    string `json:"code"`
		DriveID string `json:"drive_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	msg, err := s.redeemSvc.RedeemWithOptions(r.Context(), u, req.Code, req.DriveID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     u.ID,
		Username:   u.Username,
		Action:     "user.redeem",
		TargetType: "redeem_code",
		TargetID:   strings.ToUpper(strings.TrimSpace(req.Code)),
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     msg,
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (s *Server) handleUserRedeemSummary(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	summary, err := s.redeemSvc.GetUserSummary(r.Context(), u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取額度與兌換明細失敗")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleAdminListRedeemRecords(w http.ResponseWriter, r *http.Request) {
	_, _ = s.redeemSvc.RevertExpiredBenefits(r.Context(), time.Now().UTC())
	records, err := s.fullStore.ListAllRedeemRecords(r.Context(), 200)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取全站兌換明細失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}

func (s *Server) handleAdminListRedeemCodes(w http.ResponseWriter, r *http.Request) {
	list, err := s.fullStore.ListRedeemCodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取兌換碼列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"redeem_codes": list})
}

func (s *Server) handleAdminCreateRedeemCode(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req redeem.CreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的兌換碼參數")
		return
	}
	rc, err := s.redeemSvc.Create(r.Context(), admin.Username, req)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "此兌換碼已存在")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"redeem_code": rc})
}

func (s *Server) handleAdminRevokeRedeemCode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.fullStore.RevokeRedeemCode(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "找不到指定兌換碼")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已撤銷兌換碼"})
}

// --- Phase 1: Bit-Rot 巡檢與孤兒物件 GC ---

func (s *Server) handleAdminListIntegrityRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.fullStore.ListIntegrityRuns(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取巡檢紀錄失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleAdminRunScrub(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID string `json:"node_id"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	runs, err := s.integritySvc.RunScrub(r.Context(), req.NodeID, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "message": "Bit-Rot 完整性巡檢已完成"})
}

func (s *Server) handleAdminRunOrphanGC(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID string `json:"node_id"`
		DryRun bool   `json:"dry_run"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	runs, err := s.integritySvc.RunOrphanGC(r.Context(), req.NodeID, req.DryRun, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "message": "孤兒物件掃描／清理已完成"})
}

// --- Phase 1: 多通道通知測試與手動配額預警 ---

func (s *Server) handleAdminTestNotification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	err := s.notifierSvc.Notify(r.Context(), notifier.Event{
		Type:    "test",
		Title:   "MyCloud 系統通知測試",
		Message: "這是一則來自 MyCloud 管理後台的測試通知，代表您的通知管道設定運作正常。",
		Email:   strings.TrimSpace(req.Email),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "測試通知已發送"})
}

func (s *Server) handleAdminCheckQuotaAlerts(w http.ResponseWriter, r *http.Request) {
	sent := s.notifierSvc.CheckQuotaAlerts(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"sent": sent, "message": "已完成配額預警檢查"})
}

// --- Phase 2: 離線下載批次提交 ---

func (s *Server) handleBatchRemoteDownloads(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	var req remotedl.BatchSubmitRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的批次下載參數")
		return
	}
	// 驗證硬碟範圍受限之 API Key 不得越權寫入其他硬碟
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(req.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權寫入指定硬碟")
		return
	}
	items, err := s.remoteDL.SubmitBatch(r.Context(), u, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": items})
}

// --- Phase 3: 檔案標籤與 SQLite FTS5 全文檢索 ---

func (s *Server) handleListMyTags(w http.ResponseWriter, r *http.Request) {
	if !s.featMgr.Get(r.Context()).Search.TagsEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用檔案標籤功能")
		return
	}
	u := auth.UserFromContext(r.Context())
	tags, err := s.fullStore.ListUserTags(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取標籤列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

func (s *Server) handleListFileTags(w http.ResponseWriter, r *http.Request) {
	if !s.featMgr.Get(r.Context()).Search.TagsEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用檔案標籤功能")
		return
	}
	u := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode == nil {
		writeError(w, http.StatusNotFound, "找不到指定檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), u, fileNode.DriveID, false); err != nil {
		writeError(w, http.StatusForbidden, "無權檢視此檔案的標籤")
		return
	}
	tags, err := s.fullStore.ListFileTags(r.Context(), fileID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取檔案標籤失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

func (s *Server) handleAddFileTag(w http.ResponseWriter, r *http.Request) {
	if !s.featMgr.Get(r.Context()).Search.TagsEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用檔案標籤功能")
		return
	}
	u := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode == nil {
		writeError(w, http.StatusNotFound, "找不到指定檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), u, fileNode.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "無權為此檔案新增標籤")
		return
	}
	var req struct {
		Tag   string `json:"tag"`
		Color string `json:"color"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的標籤參數")
		return
	}
	tag := &domain.FileTag{
		FileID:    fileID,
		UserID:    u.ID,
		Tag:       strings.TrimSpace(req.Tag),
		Color:     strings.TrimSpace(req.Color),
		CreatedAt: time.Now().UTC(),
	}
	if err := s.fullStore.AddFileTag(r.Context(), tag); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"tag": tag})
}

func (s *Server) handleRemoveFileTag(w http.ResponseWriter, r *http.Request) {
	if !s.featMgr.Get(r.Context()).Search.TagsEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用檔案標籤功能")
		return
	}
	u := auth.UserFromContext(r.Context())
	fileID := chi.URLParam(r, "id")
	fileNode, err := s.extStore.GetFileByID(r.Context(), fileID)
	if err != nil || fileNode == nil {
		writeError(w, http.StatusNotFound, "找不到指定檔案")
		return
	}
	if _, err := s.canAccessDrive(r.Context(), u, fileNode.DriveID, true); err != nil {
		writeError(w, http.StatusForbidden, "無權移除此檔案的標籤")
		return
	}
	tag := chi.URLParam(r, "tag")
	if err := s.fullStore.RemoveFileTag(r.Context(), fileID, u.ID, tag); err != nil {
		writeError(w, http.StatusInternalServerError, "移除標籤失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已移除標籤"})
}

func (s *Server) handleFTSSearch(w http.ResponseWriter, r *http.Request) {
	if !s.featMgr.Get(r.Context()).Search.FTSEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用全文檢索功能")
		return
	}
	u := auth.UserFromContext(r.Context())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	hits, err := s.fullStore.SearchFilesFTS(r.Context(), u.ID, q, 30)
	if err != nil {
		writeError(w, http.StatusBadRequest, "全文檢索語法錯誤或查詢失敗")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.FTSSearchHit, 0, len(hits))
		for _, h := range hits {
			if key.AllowsDrive(h.DriveID) {
				filtered = append(filtered, h)
			}
		}
		hits = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

// --- Phase 4: OIDC 單一登入與 WebAuthn Passkey ---

func (s *Server) handleOIDCLogin(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context()).Auth
	if !cfg.OIDCEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用 OIDC 單一登入")
		return
	}
	// 強制採用系統設定之公開網址，禁止信任請求 Host 與 X-Forwarded-Proto 以防範 Host Header Injection
	baseURL := strings.TrimRight(strings.TrimSpace(s.cfg.App.PublicURL), "/")
	if baseURL == "" {
		writeError(w, http.StatusServiceUnavailable, "系統尚未設定公開網址（APP_URL），無法啟動 OIDC 登入")
		return
	}
	redirectURI := baseURL + "/api/v1/auth/oidc/callback"
	authURL, state, err := s.oidcMgr.BuildAuthorizeURLWithState(r.Context(), cfg, redirectURI)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	// 將 OIDC state 雜湊綁定至瀏覽器 HttpOnly Cookie，防範 OIDC Login CSRF 攻擊
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    security.SHA256Hex(state),
		Path:     "/api/v1/auth/oidc/callback",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   s.cfg.Security.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context()).Auth
	if !cfg.OIDCEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用 OIDC 單一登入")
		return
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	stateCookie, cErr := r.Cookie(oidcStateCookieName)
	// 無論成功或失敗皆立即清除一次性 OIDC State Cookie
	http.SetCookie(w, &http.Cookie{
		Name:     oidcStateCookieName,
		Value:    "",
		Path:     "/api/v1/auth/oidc/callback",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cfg.Security.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
	if cErr != nil || state == "" || !security.ConstantTimeEqual(stateCookie.Value, security.SHA256Hex(state)) {
		writeError(w, http.StatusUnauthorized, "OIDC 狀態驗證失敗（CSRF 防護），請重新發起登入")
		return
	}

	info, err := s.oidcMgr.ExchangeCode(r.Context(), cfg, state, code)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	userID, err := s.fullStore.FindUserIDByOIDC(r.Context(), cfg.OIDCIssuerURL, info.Subject)
	if err != nil {
		writeError(w, http.StatusForbidden, "此 OIDC 帳號尚未綁定本系統使用者，請聯繫管理員或啟用自動建立帳號")
		return
	}
	user, err := s.store.GetUserByID(r.Context(), userID)
	if err != nil || !user.IsActive {
		writeError(w, http.StatusForbidden, "使用者帳號不存在或已停用")
		return
	}
	rawToken, csrfToken, err := s.authSvc.IssueSession(r.Context(), user, s.authSvc.ClientIP(r), r.UserAgent(), "OIDC 單一登入成功")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "建立登入工作階段失敗")
		return
	}
	s.authSvc.SetAuthCookies(w, rawToken, csrfToken)
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) handlePasskeyChallenge(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context()).Auth
	if !cfg.PasskeyEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用 Passkey 無密碼登入")
		return
	}
	rateKey := "passkey:" + s.authSvc.ClientIP(r)
	if !s.authSvc.AllowPublicAction(rateKey) {
		writeError(w, http.StatusTooManyRequests, "Passkey 請求過於頻繁，請稍後再試")
		return
	}
	s.authSvc.RecordPublicFailure(rateKey)

	purpose := strings.TrimSpace(r.URL.Query().Get("purpose"))
	if purpose == "" {
		purpose = "login"
	}
	if purpose != "login" && purpose != "register" {
		writeError(w, http.StatusBadRequest, "無效的 Passkey 挑戰用途")
		return
	}
	uid := ""
	if purpose == "register" {
		// 註冊用途必須驗證已登入 Session 並綁定使用者 ID，防止跨帳號挑戰混用
		u, err := s.authSvc.AuthenticateSession(r)
		if err != nil || u == nil {
			writeError(w, http.StatusUnauthorized, "註冊 Passkey 需先以瀏覽器登入系統")
			return
		}
		uid = u.ID
	}
	ch, err := s.passkeyCh.Issue(uid, purpose)
	if err != nil {
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge": ch,
		"rp_id":     cfg.PasskeyRPID,
	})
}

func (s *Server) handleListPasskeys(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	list, err := s.fullStore.ListPasskeysByUser(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取 Passkey 列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": list})
}

func (s *Server) handleRegisterPasskey(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context()).Auth
	if !cfg.PasskeyEnabled {
		writeError(w, http.StatusForbidden, "管理員目前已停用 Passkey 無密碼登入")
		return
	}
	u := auth.UserFromContext(r.Context())
	var req struct {
		Challenge      string `json:"challenge"`
		Name           string `json:"name"`
		CredentialID   string `json:"credential_id"`
		PublicKeyB64   string `json:"public_key_b64"`
		ClientDataJSON string `json:"client_data_json"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的 Passkey 註冊資料")
		return
	}
	if err := s.passkeyCh.Consume(req.Challenge, u.ID, "register"); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.ClientDataJSON) == "" {
		writeError(w, http.StatusBadRequest, "缺少 WebAuthn client_data_json 驗證資料")
		return
	}
	expectedOrigin := cfg.PasskeyRPOrigin
	if expectedOrigin == "" {
		expectedOrigin = strings.TrimRight(strings.TrimSpace(s.cfg.App.PublicURL), "/")
	}
	if err := auth.VerifyClientDataJSON(req.ClientDataJSON, "webauthn.create", req.Challenge, expectedOrigin); err != nil {
		writeError(w, http.StatusBadRequest, "WebAuthn 驗證失敗: "+err.Error())
		return
	}
	if strings.TrimSpace(req.CredentialID) == "" || strings.TrimSpace(req.PublicKeyB64) == "" {
		writeError(w, http.StatusBadRequest, "缺少憑證識別碼或公鑰資料")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "我的裝置 Passkey"
	}
	cred := &domain.PasskeyCredential{
		ID:           uuid.NewString(),
		UserID:       u.ID,
		Name:         name,
		CredentialID: strings.TrimSpace(req.CredentialID),
		PublicKeyB64: strings.TrimSpace(req.PublicKeyB64),
		CreatedAt:    time.Now().UTC(),
	}
	if err := s.fullStore.SavePasskey(r.Context(), cred); err != nil {
		writeError(w, http.StatusConflict, "儲存 Passkey 失敗（此憑證可能已註冊）")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"credential": cred})
}

func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if err := s.fullStore.DeletePasskey(r.Context(), chi.URLParam(r, "id"), u.ID); err != nil {
		writeError(w, http.StatusNotFound, "找不到指定 Passkey")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已移除 Passkey"})
}
