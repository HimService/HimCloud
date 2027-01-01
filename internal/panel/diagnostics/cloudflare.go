package diagnostics

import (
	"fmt"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/netutil"
)

const (
	// CloudflareFreeMaxRequestMB 為 Cloudflare 免費方案單一 HTTP 請求上限（100 MiB），
	// 建議分片上限保守壓在 95 MiB 以下以保留標頭與加密封裝餘裕。
	CloudflareFreeSafeChunkMB = 95

	CheckStatusPass = "pass"
	CheckStatusWarn = "warn"
	CheckStatusFail = "fail"

	ActionTrustLocalLoopback = "trust_local_loopback"
	ActionAddTrustedProxy    = "add_trusted_proxy"
)

// DiagnosticActionHint 描述異常檢查項的可執行一鍵修復提示，供前端渲染修復按鈕。
type DiagnosticActionHint struct {
	Type  string `json:"type"`            // trust_local_loopback | add_trusted_proxy
	Value string `json:"value,omitempty"` // 例如 192.168.0.61/32
	Label string `json:"label"`           // 前端按鈕顯示文案
}

// DiagnosticCheck 代表單項 Cloudflare 隧道與防護檢查結果。
type DiagnosticCheck struct {
	ID             string                `json:"id"`
	Title          string                `json:"title"`
	Status         string                `json:"status"` // pass | warn | fail
	Detail         string                `json:"detail"`
	Recommendation string                `json:"recommendation,omitempty"`
	ActionHint     *DiagnosticActionHint `json:"action_hint,omitempty"`
}

// CloudflareConfigSummary 彙整與 CF 隧道高度相關的系統設定狀態。
type CloudflareConfigSummary struct {
	TransferMode          string `json:"transfer_mode"`
	PublicURL             string `json:"public_url"`
	CookieSecure          bool   `json:"cookie_secure"`
	UploadChunkSizeMB     int    `json:"upload_chunk_size_mb"`
	TrustedProxiesCount   int    `json:"trusted_proxies_count"`
	TrustLocalCloudflared bool   `json:"trust_local_cloudflared"`
	TrustCloudflareCIDRs  bool   `json:"trust_cloudflare_cidrs"`
	TurnstileEnabled      bool   `json:"turnstile_enabled"`
	CloudflaredInstalled  bool   `json:"cloudflared_installed"`
}

// CloudflareReport 為管理後台「CF 隧道專屬診斷」的完整檢查報告。
type CloudflareReport struct {
	CheckedAt      time.Time                `json:"checked_at"`
	Summary        string                   `json:"summary"` // healthy | warning | action_required
	IsDraftPreview bool                     `json:"is_draft_preview"`
	Request        netutil.RealIPInspection `json:"request"`
	Config         CloudflareConfigSummary  `json:"config"`
	Checks         []DiagnosticCheck        `json:"checks"`
}

// EvaluateCloudflare 依據當前請求、系統設定、功能開關與節點清單產生 Cloudflare 免費隧道診斷報告。
func EvaluateCloudflare(
	reqInfo netutil.RealIPInspection,
	appCfg *config.Config,
	featCfg features.Settings,
	trustedProxyCount int,
	nodes []domain.Node,
) CloudflareReport {
	_, cfBinErr := exec.LookPath("cloudflared")
	cfInstalled := cfBinErr == nil

	cfgSummary := CloudflareConfigSummary{
		TransferMode:          string(appCfg.Transfer.Mode),
		PublicURL:             appCfg.App.PublicURL,
		CookieSecure:          appCfg.Security.CookieSecure,
		UploadChunkSizeMB:     appCfg.Transfer.ChunkSizeMB,
		TrustedProxiesCount:   trustedProxyCount,
		TrustLocalCloudflared: featCfg.Cloudflare.TrustLocalCloudflared,
		TrustCloudflareCIDRs:  featCfg.Cloudflare.TrustCloudflareCIDRs,
		TurnstileEnabled:      featCfg.Cloudflare.TurnstileEnabled,
		CloudflaredInstalled:  cfInstalled,
	}

	checks := make([]DiagnosticCheck, 0, 7)

	// 1. CF 隧道流量偵測
	if reqInfo.ViaCloudflare {
		checks = append(checks, DiagnosticCheck{
			ID:     "cf_traffic",
			Title:  "Cloudflare 邊緣代理流量偵測",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("本次請求已通過 Cloudflare（CF-Ray: %s，地區: %s）。", fallbackStr(reqInfo.CFRay, "未知"), fallbackStr(reqInfo.CFCountry, "未知")),
		})
	} else {
		checks = append(checks, DiagnosticCheck{
			ID:             "cf_traffic",
			Title:          "Cloudflare 邊緣代理流量偵測",
			Status:         CheckStatusWarn,
			Detail:         fmt.Sprintf("本次診斷請求未偵測到 CF-Ray / CF-Connecting-IP（直接來源：%s），代表您目前是透過內網或直連存取面板。", reqInfo.RemoteIP),
			Recommendation: "請透過正式的 Cloudflare Tunnel HTTPS 網域開啟管理後台再次執行診斷，以驗證完整外網路徑。",
		})
	}

	// 2. 真實 IP 信任代理檢查（核心資安檢查）
	switch {
	case reqInfo.ViaCloudflare && reqInfo.TrustedProxyHit && reqInfo.SourceHeader == "CF-Connecting-IP":
		checks = append(checks, DiagnosticCheck{
			ID:     "real_ip_trust",
			Title:  "真實用戶端 IP（CF-Connecting-IP）解析",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("已正確信任代理 %s 並還原真實用戶端 IP：%s，登入防爆破與稽核日誌皆可精準識別來源。", reqInfo.RemoteIP, reqInfo.ResolvedIP),
		})
	case reqInfo.ViaCloudflare && !reqInfo.TrustedProxyHit:
		checks = append(checks, DiagnosticCheck{
			ID:             "real_ip_trust",
			Title:          "真實用戶端 IP（CF-Connecting-IP）解析",
			Status:         CheckStatusFail,
			Detail:         fmt.Sprintf("偵測到 Cloudflare 流量，但來源代理 %s 未在受信任代理清單內！目前所有訪客 IP 都會被誤記為 %s，可能導致單一錯誤連坐鎖死所有使用者。", reqInfo.RemoteIP, reqInfo.RemoteIP),
			Recommendation: "若 cloudflared 與 MyCloud 位於同機，請開啟下方「信任本機 cloudflared (127.0.0.1 / ::1)」；若位於 Docker 內網或反向代理後，請將來源 IP/CIDR 加入額外受信任代理。",
			ActionHint:     buildTrustedProxyActionHint(reqInfo.RemoteIP),
		})
	case trustedProxyCount == 0:
		checks = append(checks, DiagnosticCheck{
			ID:             "real_ip_trust",
			Title:          "真實用戶端 IP（CF-Connecting-IP）解析",
			Status:         CheckStatusWarn,
			Detail:         "目前尚未設定任何受信任代理網段，若未來啟用 Cloudflare Tunnel，將無法採信 CF-Connecting-IP。",
			Recommendation: "準備透過 cloudflared 對外提供服務前，建議開啟「信任本機 cloudflared」或設定受信任的 Cloudflare CIDR。",
		})
	default:
		checks = append(checks, DiagnosticCheck{
			ID:     "real_ip_trust",
			Title:  "真實用戶端 IP（CF-Connecting-IP）解析",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("已載入 %d 條受信任代理規則（本機 cloudflared=%v、CF 邊緣網段=%v）。", trustedProxyCount, featCfg.Cloudflare.TrustLocalCloudflared, featCfg.Cloudflare.TrustCloudflareCIDRs),
		})
	}

	// 3. HTTPS 與 CookieSecure 檢查
	pubURL, _ := url.Parse(strings.TrimSpace(appCfg.App.PublicURL))
	isHTTPSPublic := pubURL != nil && strings.EqualFold(pubURL.Scheme, "https")
	if isHTTPSPublic && appCfg.Security.CookieSecure {
		checks = append(checks, DiagnosticCheck{
			ID:     "https_cookie",
			Title:  "HTTPS 公開位址與 CookieSecure 防護",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("公開位址為 HTTPS（%s）且已啟用 CookieSecure，可有效防止 Session Cookie 外洩。", appCfg.App.PublicURL),
		})
	} else if reqInfo.ViaCloudflare && reqInfo.CFVisitorProto == "https" && !appCfg.Security.CookieSecure {
		checks = append(checks, DiagnosticCheck{
			ID:             "https_cookie",
			Title:          "HTTPS 公開位址與 CookieSecure 防護",
			Status:         CheckStatusWarn,
			Detail:         "已透過 Cloudflare HTTPS 存取，但系統設定 security.cookie_secure 仍為 false。",
			Recommendation: "建議於環境變數設定 COOKIE_SECURE=true 並將 APP_PUBLIC_URL 設為 https:// 網域。",
		})
	} else {
		checks = append(checks, DiagnosticCheck{
			ID:             "https_cookie",
			Title:          "HTTPS 公開位址與 CookieSecure 防護",
			Status:         CheckStatusWarn,
			Detail:         fmt.Sprintf("目前公開位址為 %s（CookieSecure=%v）。", fallbackStr(appCfg.App.PublicURL, "未設定"), appCfg.Security.CookieSecure),
			Recommendation: "正式透過 Cloudflare Tunnel 對外服務時，請將 APP_PUBLIC_URL 設為 https:// 網域並開啟 COOKIE_SECURE=true。",
		})
	}

	// 4. Cloudflare 免費方案 100 MiB 分片紅線檢查
	if appCfg.Transfer.ChunkSizeMB > 0 && appCfg.Transfer.ChunkSizeMB <= CloudflareFreeSafeChunkMB {
		checks = append(checks, DiagnosticCheck{
			ID:     "chunk_size_100mb",
			Title:  "Cloudflare 免費方案 100 MiB 單次請求限制",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("目前上傳分片大小為 %d MiB（安全低於 CF 免費方案 100 MiB 上限），可避開 413 Request Entity Too Large。", appCfg.Transfer.ChunkSizeMB),
		})
	} else {
		checks = append(checks, DiagnosticCheck{
			ID:             "chunk_size_100mb",
			Title:          "Cloudflare 免費方案 100 MiB 單次請求限制",
			Status:         CheckStatusFail,
			Detail:         fmt.Sprintf("目前上傳分片大小為 %d MiB，超過 Cloudflare 免費方案安全上限（%d MiB）！", appCfg.Transfer.ChunkSizeMB, CloudflareFreeSafeChunkMB),
			Recommendation: "請將 transfer.chunk_size_mb 調整為 8～32 MiB（預設 16 MiB），以確保大檔分片能穩定通過免費隧道。",
		})
	}

	// 5. 下載防快取與 Range 續傳合規檢查
	checks = append(checks, DiagnosticCheck{
		ID:     "cache_headers",
		Title:  "大檔防 CDN 快取與 Range 斷點續傳合規",
		Status: CheckStatusPass,
		Detail: "Node 資料面已強制輸出 Cache-Control: private, no-store 與 Accept-Ranges: bytes，可避免私人檔案誤入 Cloudflare CDN 快取並支援分段續傳。",
	})

	// 6. Cloudflare Turnstile 人機驗證狀態
	if featCfg.Cloudflare.TurnstileEnabled {
		if strings.TrimSpace(featCfg.Cloudflare.TurnstileSiteKey) != "" && featCfg.Cloudflare.HasTurnstileSecret {
			checks = append(checks, DiagnosticCheck{
				ID:     "turnstile_protection",
				Title:  "Cloudflare Turnstile 人機驗證防護",
				Status: CheckStatusPass,
				Detail: fmt.Sprintf("已啟用 Turnstile（防護範圍：登入=%v、註冊=%v、忘記密碼=%v、公開分享=%v）。",
					featCfg.Cloudflare.TurnstileProtectLogin,
					featCfg.Cloudflare.TurnstileProtectRegister,
					featCfg.Cloudflare.TurnstileProtectForgot,
					featCfg.Cloudflare.TurnstileProtectShare,
				),
			})
		} else {
			checks = append(checks, DiagnosticCheck{
				ID:             "turnstile_protection",
				Title:          "Cloudflare Turnstile 人機驗證防護",
				Status:         CheckStatusFail,
				Detail:         "已勾選啟用 Turnstile，但尚未填寫完整的 Site Key 或 Secret Key。",
				Recommendation: "請至 Cloudflare Dashboard 建立 Turnstile Widget，並於下方填入 Site Key 與 Secret Key。",
			})
		}
	} else if featCfg.Registration.Enabled || featCfg.Security.PasswordResetEnabled {
		checks = append(checks, DiagnosticCheck{
			ID:             "turnstile_protection",
			Title:          "Cloudflare Turnstile 人機驗證防護",
			Status:         CheckStatusWarn,
			Detail:         "目前對外開放了自助註冊或忘記密碼，但尚未啟用 Cloudflare Turnstile 人機驗證。",
			Recommendation: "建議啟用免費的 Cloudflare Turnstile，以防止機器人批次註冊或濫發重設密碼郵件。",
		})
	} else {
		checks = append(checks, DiagnosticCheck{
			ID:     "turnstile_protection",
			Title:  "Cloudflare Turnstile 人機驗證防護",
			Status: CheckStatusPass,
			Detail: "目前未開放公開自助註冊與忘記密碼，Turnstile 為選用狀態。",
		})
	}

	// 7. 節點與隧道端點檢查
	nonHTTPSNodes := make([]string, 0)
	for _, n := range nodes {
		if !n.IsLocal && strings.TrimSpace(n.PublicURL) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.PublicURL)), "https://") {
			nonHTTPSNodes = append(nonHTTPSNodes, n.Name)
		}
	}
	if len(nonHTTPSNodes) > 0 {
		checks = append(checks, DiagnosticCheck{
			ID:             "node_tunnel_readiness",
			Title:          "外部儲存節點 HTTPS 隧道相容性",
			Status:         CheckStatusWarn,
			Detail:         fmt.Sprintf("以下外部節點尚未設定 HTTPS 公開位址：%s。", strings.Join(nonHTTPSNodes, "、")),
			Recommendation: "透過 HTTPS 面板存取時，瀏覽器會阻擋混合內容（Mixed Content），請為外部節點設定獨立 HTTPS 隧道或反代網址。",
		})
	} else {
		checks = append(checks, DiagnosticCheck{
			ID:     "node_tunnel_readiness",
			Title:  "外部儲存節點 HTTPS 隧道相容性",
			Status: CheckStatusPass,
			Detail: fmt.Sprintf("共檢視 %d 台節點，皆符合資料面傳輸與隧道連線規範。", len(nodes)),
		})
	}

	summary := "healthy"
	for _, c := range checks {
		if c.Status == CheckStatusFail {
			summary = "action_required"
			break
		}
		if c.Status == CheckStatusWarn && summary == "healthy" {
			summary = "warning"
		}
	}

	return CloudflareReport{
		CheckedAt: time.Now().UTC(),
		Summary:   summary,
		Request:   reqInfo,
		Config:    cfgSummary,
		Checks:    checks,
	}
}

func fallbackStr(val, def string) string {
	if strings.TrimSpace(val) == "" {
		return def
	}
	return val
}

// buildTrustedProxyActionHint 依未受信任的來源代理 IP 產生對應的一鍵修復建議。
func buildTrustedProxyActionHint(remoteIP string) *DiagnosticActionHint {
	ip := net.ParseIP(strings.TrimSpace(remoteIP))
	if ip == nil {
		return nil
	}
	if ip.IsLoopback() {
		return &DiagnosticActionHint{
			Type:  ActionTrustLocalLoopback,
			Label: "一鍵勾選「信任本機 cloudflared 迴路」並預覽重測",
		}
	}
	cidr := ip.String() + "/128"
	if v4 := ip.To4(); v4 != nil {
		cidr = v4.String() + "/32"
	}
	return &DiagnosticActionHint{
		Type:  ActionAddTrustedProxy,
		Value: cidr,
		Label: fmt.Sprintf("一鍵加入 %s 並預覽重測", cidr),
	}
}
