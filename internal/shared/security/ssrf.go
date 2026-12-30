package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// IsPrivateOrReservedIP 判斷目標 IP 是否屬於本機迴路、私有內網、雲端中繼資料（Link-Local）或保留網段。
func IsPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	// 額外檢查 0.0.0.0/8、CGNAT (100.64.0.0/10)、IETF 保留/測試網段與 240.0.0.0/4（含廣播位址）
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0:
			return true
		case v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127:
			return true
		case v4[0] == 192 && v4[1] == 0 && (v4[2] == 0 || v4[2] == 2):
			return true
		case v4[0] == 198 && (v4[1] == 18 || v4[1] == 19):
			return true
		case v4[0] == 198 && v4[1] == 51 && v4[2] == 100:
			return true
		case v4[0] == 203 && v4[1] == 0 && v4[2] == 113:
			return true
		case v4[0] >= 240:
			return true
		}
	}
	return false
}

// NewSafeHTTPClient 建立具備防 SSRF 與防 DNS Rebinding 保護的外連 HTTP 客戶端。
// 預設停用自動重導向（避免繞過目標網域檢查），並在 Dial 階段逐一檢驗解析後的實際 IP。
func NewSafeHTTPClient(timeout time.Duration, blockPrivateIPs bool) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	if blockPrivateIPs {
		// 啟用私有網段封鎖時停用環境變數 Proxy，避免代理伺服器繞過 Dial 層級的 IP 驗證
		transport.Proxy = nil
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("無效的連線位址: %w", err)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("解析目標主機失敗: %w", err)
			}
			for _, ipAddr := range ips {
				if IsPrivateOrReservedIP(ipAddr.IP) {
					return nil, fmt.Errorf("安全原則拒絕連線至私有或保留網段 (%s)", ipAddr.IP.String())
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ValidateDiscordWebhookURL 嚴格驗證 Discord Webhook 網址（必須為 HTTPS 且主機為官方網域、路徑以 /api/webhooks/ 開頭）。
func ValidateDiscordWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil // 允許清空設定以停用通知
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return errors.New("Discord Webhook 必須為有效的 HTTPS 網址")
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "discord.com", "discordapp.com", "ptb.discord.com", "canary.discord.com":
	default:
		return errors.New("Discord Webhook 主機必須為 discord.com 或 discordapp.com")
	}
	if !strings.HasPrefix(u.Path, "/api/webhooks/") {
		return errors.New("Discord Webhook 路徑必須以 /api/webhooks/ 開頭")
	}
	return nil
}

// ValidateExternalURL 驗證外部端點 URL 格式與協定，拒絕嵌入憑證或非預期 Scheme。
func ValidateExternalURL(raw string, requireHTTPS bool) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return errors.New("無效的外部端點網址")
	}
	scheme := strings.ToLower(u.Scheme)
	if requireHTTPS {
		if scheme != "https" {
			return errors.New("外部端點必須使用 HTTPS 協定")
		}
	} else if scheme != "https" && scheme != "http" {
		return errors.New("外部端點僅允許 HTTP 或 HTTPS 協定")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && IsPrivateOrReservedIP(ip) {
		return errors.New("安全原則拒絕指向私有或保留 IP 位址")
	}
	return nil
}

// IsValidSHA256Hex 驗證字串是否為合法的 64 字元十六進位 SHA-256 雜湊值。
func IsValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < 64; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
