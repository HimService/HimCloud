package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/mailer"
	"github.com/mycloud/mycloud/internal/panel/remotedl"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// --- 公開與管理員功能開關中心 ---

func (s *Server) handlePublicFeatures(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"features": cfg.Public(),
	})
}

func (s *Server) handleAdminGetFeatures(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"features": cfg.Masked(),
	})
}

func (s *Server) handleAdminSaveFeatures(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		Features          features.Settings `json:"features"`
		ClearSMTPPassword bool              `json:"clear_smtp_password"`
		ClearMetricsToken bool              `json:"clear_metrics_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的功能設定格式")
		return
	}
	saved, err := s.featMgr.Save(r.Context(), req.Features, req.ClearSMTPPassword, req.ClearMetricsToken)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.syncLocalNodeMediaSettings(r.Context())
	s.syncCloudflareProxySettings(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Username:   admin.Username,
		Action:     "admin.features.update",
		TargetType: "settings",
		TargetID:   features.SettingKey,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail: fmt.Sprintf("更新功能開關（註冊=%v、邀請碼=%v、離線下載=%v、SMTP=%v、Metrics=%v）",
			saved.Registration.Enabled, saved.Registration.RequireInvite,
			saved.RemoteDownload.Enabled, saved.SMTP.Enabled, saved.Metrics.Enabled),
		CreatedAt: time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"features": saved.Masked(),
		"message":  "功能開關與限制設定已即時套用",
	})
}

func (s *Server) handleAdminTestSMTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		To string `json:"to"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.To) == "" {
		writeError(w, http.StatusBadRequest, "請輸入測試收件電子郵件位址")
		return
	}
	cfg := s.featMgr.Get(r.Context()).SMTP
	if !cfg.Enabled {
		writeError(w, http.StatusBadRequest, "請先啟用並儲存 SMTP 設定後再發送測試信")
		return
	}
	err := s.mailSender.Send(r.Context(), cfg, mailer.Message{
		To:      strings.TrimSpace(req.To),
		Subject: "MyCloud SMTP 測試郵件",
		Body:    fmt.Sprintf("您好，這是一封來自 MyCloud 管理員後台的 SMTP 測試郵件。\n發送時間（UTC）：%s\n", time.Now().UTC().Format(time.RFC3339)),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "SMTP 測試寄信失敗: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "測試郵件已成功寄出，請檢查收件匣"})
}

// --- 管理員邀請碼管理 ---

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request) {
	list, err := s.fullStore.ListInviteCodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取邀請碼列表失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list})
}

func (s *Server) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	var req struct {
		Code          string `json:"code"`
		PlanID        string `json:"plan_id"`
		MaxUses       int    `json:"max_uses"`
		ExpiresInDays int    `json:"expires_in_days"`
		Note          string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的邀請碼參數")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	if code == "" {
		raw, err := security.GenerateRandomHex(5)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "產生邀請碼失敗")
			return
		}
		code = "MC-" + strings.ToUpper(raw)
	}
	if len(code) < 4 || len(code) > 48 {
		writeError(w, http.StatusBadRequest, "邀請碼長度需介於 4 至 48 字元")
		return
	}
	if req.PlanID != "" {
		if _, err := s.store.GetPlanByID(r.Context(), req.PlanID); err != nil {
			writeError(w, http.StatusBadRequest, "指定的儲存方案不存在")
			return
		}
	}
	if req.MaxUses < 0 {
		req.MaxUses = 1
	}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	inv := &domain.InviteCode{
		ID:        uuid.NewString(),
		Code:      code,
		PlanID:    strings.TrimSpace(req.PlanID),
		MaxUses:   req.MaxUses,
		Note:      strings.TrimSpace(req.Note),
		CreatedBy: admin.Username,
		ExpiresAt: exp,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.fullStore.CreateInviteCode(r.Context(), inv); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "此邀請碼已存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立邀請碼失敗")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv})
}

func (s *Server) handleAdminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.fullStore.RevokeInviteCode(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "找不到指定邀請碼")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已撤銷邀請碼"})
}

// --- 自助註冊（受管理後台開關、邀請碼與 Email 網域限制控管） ---

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	ip := s.authSvc.ClientIP(r)
	rateKey := "register:" + ip
	if !s.authSvc.AllowPublicAction(rateKey) {
		writeError(w, http.StatusTooManyRequests, "註冊請求過於頻繁，請稍後再試")
		return
	}

	regCfg := s.featMgr.Get(r.Context()).Registration
	if !regCfg.Enabled {
		writeError(w, http.StatusForbidden, "系統目前未開放自助註冊，請聯繫管理員")
		return
	}

	var req struct {
		Username       string `json:"username"`
		Email          string `json:"email"`
		Password       string `json:"password"`
		InviteCode     string `json:"invite_code"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的註冊資料格式")
		return
	}
	if ok, msg := s.verifyTurnstileIfRequired(r, "register", req.TurnstileToken); !ok {
		writeError(w, http.StatusForbidden, msg)
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.InviteCode = strings.TrimSpace(req.InviteCode)

	if len(req.Username) < 3 || len(req.Username) > 32 {
		writeError(w, http.StatusBadRequest, "使用者帳號長度需介於 3 至 32 字元")
		return
	}
	if !strings.Contains(req.Email, "@") || !regCfg.IsEmailAllowed(req.Email) {
		writeError(w, http.StatusForbidden, "此電子郵件網域不在允許註冊清單中或格式無效")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "密碼長度至少需要 8 個字元")
		return
	}

	planID := regCfg.DefaultPlanID
	if regCfg.RequireInvite && req.InviteCode == "" {
		writeError(w, http.StatusBadRequest, "系統目前已啟用邀請制，請輸入有效的邀請碼")
		return
	}

	// 先原子化消費邀請碼，防止併發註冊 TOCTOU 競態繞過 max_uses 上限
	inviteConsumed := false
	if req.InviteCode != "" {
		inv, err := s.fullStore.ConsumeInviteCode(r.Context(), req.InviteCode, time.Now().UTC())
		if err != nil {
			s.authSvc.RecordPublicFailure(rateKey)
			writeError(w, http.StatusBadRequest, "邀請碼無效、已過期或已達使用上限")
			return
		}
		inviteConsumed = true
		if inv.PlanID != "" {
			planID = inv.PlanID
		}
	}
	refundInvite := func() {
		if inviteConsumed && req.InviteCode != "" {
			_ = s.fullStore.RefundInviteCode(context.Background(), req.InviteCode)
			inviteConsumed = false
		}
	}

	plan, err := s.store.GetPlanByID(r.Context(), planID)
	if err != nil {
		plan, err = s.store.GetPlanByID(r.Context(), "plan-free")
		if err != nil {
			refundInvite()
			writeError(w, http.StatusInternalServerError, "系統預設註冊方案異常，請聯繫管理員")
			return
		}
	}

	hash, err := security.HashPassword(req.Password)
	if err != nil {
		refundInvite()
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	now := time.Now().UTC()
	user := &domain.User{
		ID:             uuid.NewString(),
		Username:       req.Username,
		Email:          req.Email,
		PasswordHash:   hash,
		Role:           domain.RoleUser,
		PlanID:         plan.ID,
		StorageLimitGB: plan.StorageLimitGB,
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	var defaultDrive *domain.Drive
	if regCfg.AutoCreateDrive && plan.StorageLimitGB > 0 {
		s.placementMu.Lock()
		nodeID := s.place(r.Context(), plan.ID, "", plan.StorageLimitGB)
		if nodeID == "" {
			if localNode, lErr := s.store.GetLocalNode(r.Context()); lErr == nil && localNode != nil {
				nodeID = localNode.ID
			}
		}
		if nodeID != "" {
			defaultDrive = &domain.Drive{
				ID:          uuid.NewString(),
				OwnerUserID: user.ID,
				NodeID:      nodeID,
				Name:        "我的硬碟",
				QuotaBytes:  plan.StorageLimitGB << 30,
				CreatedAt:   now,
				UpdatedAt:   now,
			}
		}
		err = s.store.Provision(r.Context(), user, defaultDrive)
		s.placementMu.Unlock()
	} else {
		err = s.store.CreateUser(r.Context(), user)
	}
	if err != nil {
		refundInvite()
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "此帳號或電子郵件已被註冊")
			return
		}
		writeError(w, http.StatusInternalServerError, "註冊失敗")
		return
	}

	s.authSvc.ResetPublicAction(rateKey)

	rawToken, csrfToken, err := s.authSvc.IssueSession(r.Context(), user, ip, r.UserAgent(), "使用者自助註冊並自動登入")
	if err == nil {
		s.authSvc.SetAuthCookies(w, rawToken, csrfToken)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":       user,
		"csrf_token": csrfToken,
		"message":    "註冊成功",
	})
}

// --- 忘記密碼與重設密碼（透過管理員設定之 SMTP 寄信） ---

func (s *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	ip := s.authSvc.ClientIP(r)
	rateKey := "forgot:" + ip
	if !s.authSvc.AllowPublicAction(rateKey) {
		writeError(w, http.StatusTooManyRequests, "請求過於頻繁，請稍後再試")
		return
	}
	s.authSvc.RecordPublicFailure(rateKey)

	cfg := s.featMgr.Get(r.Context())
	if !cfg.Security.PasswordResetEnabled || !cfg.SMTP.Enabled {
		writeError(w, http.StatusForbidden, "系統目前未啟用忘記密碼郵件重設功能")
		return
	}

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.SMTP.PublicBaseURL), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(s.cfg.App.PublicURL), "/")
	}
	// 禁止回退信任 HTTP Host 標頭以防範 Host Header Injection（密碼重設連結投毒）
	if baseURL == "" {
		s.logger.Warn("忘記密碼功能缺少安全公開網址設定（APP_URL 或 SMTP PublicBaseURL）")
		writeError(w, http.StatusServiceUnavailable, "系統尚未設定公開網址，請聯繫管理員完成設定")
		return
	}

	var req struct {
		Identifier     string `json:"identifier"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Identifier) == "" {
		writeError(w, http.StatusBadRequest, "請輸入註冊帳號或電子郵件")
		return
	}
	if ok, msg := s.verifyTurnstileIfRequired(r, "forgot", req.TurnstileToken); !ok {
		writeError(w, http.StatusForbidden, msg)
		return
	}

	// 無論帳號是否存在皆回傳一致訊息，避免帳號枚舉攻擊
	genericResp := map[string]any{"message": "若該帳號或電子郵件存在，我們已寄出密碼重設連結，請於 30 分鐘內查收"}
	user, err := s.store.GetUserByUsernameOrEmail(r.Context(), strings.TrimSpace(req.Identifier))
	if err != nil || user == nil || !user.IsActive {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}

	rawToken, err := security.GenerateRandomHex(32)
	if err != nil {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}
	now := time.Now().UTC()
	if err := s.fullStore.CreatePasswordReset(r.Context(), &domain.PasswordResetToken{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TokenHash: security.SHA256Hex(rawToken),
		ExpiresAt: now.Add(30 * time.Minute),
		CreatedAt: now,
	}); err != nil {
		writeJSON(w, http.StatusOK, genericResp)
		return
	}

	resetLink := fmt.Sprintf("%s/forgot-password?token=%s", baseURL, rawToken)
	go func(to, username, link string, smtpCfg features.SMTPSettings) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := s.mailSender.Send(ctx, smtpCfg, mailer.Message{
			To:      to,
			Subject: "MyCloud 密碼重設連結",
			Body: fmt.Sprintf("您好 %s：\n\n我們收到了您的密碼重設請求，請點擊以下連結設定新密碼（30 分鐘內有效，僅可使用一次）：\n%s\n\n若非本人操作，請直接忽略此郵件。\n",
				username, link),
		}); err != nil {
			s.logger.Warn("寄送重設密碼郵件失敗", "to", to, "error", err)
		}
	}(user.Email, user.Username, resetLink, cfg.SMTP)

	writeJSON(w, http.StatusOK, genericResp)
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	cfg := s.featMgr.Get(r.Context())
	if !cfg.Security.PasswordResetEnabled {
		writeError(w, http.StatusForbidden, "系統目前未啟用密碼重設功能")
		return
	}
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}
	if strings.TrimSpace(req.Token) == "" || len(req.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "重設憑證不可為空，且新密碼至少需要 8 個字元")
		return
	}

	tok, err := s.fullStore.ConsumePasswordReset(r.Context(), security.SHA256Hex(strings.TrimSpace(req.Token)), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, "重設連結無效、已使用或已過期")
		return
	}
	hash, err := security.HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.fullStore.UpdateUserPassword(r.Context(), tok.UserID, hash); err != nil {
		writeError(w, http.StatusInternalServerError, "更新密碼失敗")
		return
	}
	_ = s.fullStore.DeleteAllSessionsByUser(r.Context(), tok.UserID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "密碼已重設完成，請使用新密碼重新登入"})
}

// --- 2FA 一次性備用救援碼 ---

func generateRecoveryCodes(count int) (plain []string, hashes []string, err error) {
	if count <= 0 {
		count = 8
	}
	plain = make([]string, 0, count)
	hashes = make([]string, 0, count)
	buf := make([]byte, 5)
	for i := 0; i < count; i++ {
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		hexStr := strings.ToUpper(hex.EncodeToString(buf)) // 10 chars
		formatted := hexStr[:5] + "-" + hexStr[5:]
		plain = append(plain, formatted)
		hashes = append(hashes, security.SHA256Hex(hexStr))
	}
	return plain, hashes, nil
}

func (s *Server) handleRegenerateTOTPRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	totp, err := s.extStore.GetUserTOTP(r.Context(), user.ID)
	if err != nil || totp == nil || !totp.Enabled {
		writeError(w, http.StatusBadRequest, "請先啟用雙因素驗證 (2FA)")
		return
	}
	if !s.authSvc.AllowTOTP(user.ID) {
		writeError(w, http.StatusTooManyRequests, "2FA 驗證失敗次數過多，請稍後再試")
		return
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || strings.TrimSpace(req.Password) == "" || strings.TrimSpace(req.Code) == "" {
		writeError(w, http.StatusBadRequest, "重新產生備用救援碼須提供目前密碼與現行 6 位數驗證碼")
		return
	}
	ip := s.authSvc.ClientIP(r)
	if _, err := s.authSvc.VerifyCredentials(r.Context(), user.Username, req.Password, ip); err != nil {
		writeError(w, http.StatusForbidden, "目前密碼驗證失敗")
		return
	}
	if !security.VerifyTOTPCode(totp.Secret, req.Code, time.Now()) {
		s.authSvc.RecordTOTPFailure(user.ID)
		writeError(w, http.StatusUnauthorized, "雙因素驗證碼錯誤")
		return
	}
	s.authSvc.ResetTOTP(user.ID)

	plain, hashes, err := generateRecoveryCodes(8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生救援碼失敗")
		return
	}
	if err := s.fullStore.ReplaceTOTPRecoveryCodes(r.Context(), user.ID, hashes); err != nil {
		writeError(w, http.StatusInternalServerError, "儲存救援碼失敗")
		return
	}
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     user.ID,
		Username:   user.Username,
		Action:     "auth.totp.recovery.regenerate",
		TargetType: "user",
		TargetID:   user.ID,
		IPAddress:  ip,
		Detail:     "使用者驗證密碼與 TOTP 後重新產生 8 組備用救援碼",
		CreatedAt:  time.Now().UTC(),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"recovery_codes": plain,
		"message":        "已重新產生 8 組一次性備用救援碼，舊救援碼已失效，請妥善保存",
	})
}

// --- 離線下載 API（受後台開關、網域、大小與並發限制控管） ---

func (s *Server) handleListRemoteDownloads(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	tasks, err := s.fullStore.ListRemoteDownloadsByUser(r.Context(), user.ID, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取離線下載紀錄失敗")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.RemoteDownloadTask, 0, len(tasks))
		for _, t := range tasks {
			if key.AllowsDrive(t.DriveID) {
				filtered = append(filtered, t)
			}
		}
		tasks = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) handleCreateRemoteDownload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	var req remotedl.SubmitRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的離線下載請求")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && !key.AllowsDrive(req.DriveID) {
		writeError(w, http.StatusForbidden, "此 API Key 無權寫入指定硬碟")
		return
	}
	task, err := s.remoteDL.Submit(r.Context(), user, req)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			writeError(w, http.StatusForbidden, "您沒有權限寫入目標硬碟")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到目標硬碟")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"task":    task,
		"message": "已建立離線下載任務並於背景開始下載",
	})
}

func (s *Server) handleDeleteRemoteDownload(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		task, err := s.fullStore.GetRemoteDownloadByID(r.Context(), id)
		if err != nil || !key.AllowsDrive(task.DriveID) {
			writeError(w, http.StatusForbidden, "此 API Key 無權操作該硬碟的離線下載任務")
			return
		}
	}
	if err := s.remoteDL.Cancel(r.Context(), id, user.ID); err != nil {
		writeError(w, http.StatusNotFound, "找不到該離線下載任務或無權操作")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "已取消或移除離線下載任務"})
}
