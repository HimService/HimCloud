package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/mycloud/mycloud/internal/panel/diagnostics"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// SetTurnstileVerifier 允許測試或外掛注入自訂 Cloudflare Turnstile 驗證實作。
func (s *Server) SetTurnstileVerifier(v security.TurnstileVerifier) {
	if v != nil {
		s.turnstile = v
	}
}

// syncCloudflareProxySettings 將管理後台設定的 Cloudflare 信任代理規則即時同步至 auth.Service。
func (s *Server) syncCloudflareProxySettings(ctx context.Context) {
	if s.featMgr == nil || s.authSvc == nil {
		return
	}
	cf := s.featMgr.Get(ctx).Cloudflare
	if err := s.authSvc.UpdateTrustedProxyRules(cf.TrustLocalCloudflared, cf.TrustCloudflareCIDRs, cf.ExtraTrustedProxies); err != nil {
		if s.logger != nil {
			s.logger.Warn("同步 Cloudflare 受信任代理規則失敗", "error", err)
		}
	}
}

// verifyTurnstileIfRequired 依管理員設定檢查指定公開動作是否需要通過 Cloudflare Turnstile 人機驗證。
func (s *Server) verifyTurnstileIfRequired(r *http.Request, scope, token string) (bool, string) {
	if s.featMgr == nil {
		return true, ""
	}
	cf := s.featMgr.Get(r.Context()).Cloudflare
	if !cf.TurnstileEnabled {
		return true, ""
	}
	required := false
	switch scope {
	case "login":
		required = cf.TurnstileProtectLogin
	case "register":
		required = cf.TurnstileProtectRegister
	case "forgot":
		required = cf.TurnstileProtectForgot
	case "share":
		required = cf.TurnstileProtectShare
	}
	if !required {
		return true, ""
	}
	if strings.TrimSpace(cf.TurnstileSecretKey) == "" || strings.TrimSpace(cf.TurnstileSiteKey) == "" {
		// 若設定不完整，採保守失敗並提示管理員修正
		return false, "系統已啟用人機驗證但設定尚未完成，請聯繫管理員"
	}
	verifier := s.turnstile
	if verifier == nil {
		verifier = security.NewTurnstileVerifier("", nil)
	}
	if err := verifier.Verify(r.Context(), cf.TurnstileSecretKey, token, s.authSvc.ClientIP(r)); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// handleAdminCloudflareDiagnostics 執行 Cloudflare 免費隧道專屬診斷與真實 IP 防護健檢。
func (s *Server) handleAdminCloudflareDiagnostics(w http.ResponseWriter, r *http.Request) {
	reqInfo := s.authSvc.InspectRequestIP(r)
	featCfg := s.featMgr.Get(r.Context()).Masked()
	nodes, err := s.store.ListNodes(r.Context())
	if err != nil {
		nodes = nil
	}
	report := diagnostics.EvaluateCloudflare(
		reqInfo,
		s.cfg,
		featCfg,
		s.authSvc.TrustedProxyCount(),
		nodes,
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"report": report,
	})
}
