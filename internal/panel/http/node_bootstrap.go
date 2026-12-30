package httpapi

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/config"
)

const (
	defaultStandaloneNodePort       = 8081
	defaultNodeReservedStorageGB    = 5
	bytesPerGiB               int64 = 1024 * 1024 * 1024
)

// NodeBootstrapSnippet 描述後端依當前 Panel 設定與節點參數動態調配出的 Node 啟動範本。
type NodeBootstrapSnippet struct {
	PanelURL        string `json:"panel_url"`
	PanelURLSource  string `json:"panel_url_source"` // config | request | default
	PanelURLIsLocal bool   `json:"panel_url_is_local"`
	NodePort        int    `json:"node_port"`
	ViaCloudflare   bool   `json:"panel_via_cloudflare"`
	YAML            string `json:"yaml"`
	Env             string `json:"env"`
	Token           string `json:"token"`
}

// validateNodePublicURL 驗證並正規化節點對外傳輸 URL，防止缺少協定或格式錯誤導致瀏覽器無法直連傳輸。
func validateNodePublicURL(raw string, required bool) (string, error) {
	cleaned := strings.TrimRight(strings.TrimSpace(raw), "/")
	if cleaned == "" {
		if required {
			return "", errors.New("請填寫對外傳輸 URL（例如 https://tw02-drive.example.com 或 http://192.168.1.10:8081）")
		}
		return "", nil
	}
	if strings.ContainsAny(cleaned, " \t\r\n") {
		return "", errors.New("對外傳輸 URL 不得包含空白字元")
	}
	parsed, err := url.Parse(cleaned)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return "", errors.New("對外傳輸 URL 格式無效，必須以 http:// 或 https:// 開頭並包含主機名稱或 IP（例如 https://tw02-drive.example.com）")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("對外傳輸 URL 不得包含查詢參數或錨點（#）")
	}
	return cleaned, nil
}

// resolvePanelPublicURL 動態決定外部節點回連 Panel 使用的網址：
// 1. 優先採用目前載入的設定檔（如 config.panel.yaml）中非本機預設的 app.public_url；
// 2. 若設定檔未改（仍為空或 localhost/127.0.0.1），且當前請求來自外部網域／反代，則自動推斷實際對外網址；
// 3. 否則回退至設定檔中的本機位址並標記 panel_url_is_local=true 供前端提醒。
func (s *Server) resolvePanelPublicURL(r *http.Request) (panelURL string, source string, isLocal bool) {
	cfgURL := strings.TrimRight(strings.TrimSpace(s.cfg.App.PublicURL), "/")
	if cfgURL != "" && !isLocalURL(cfgURL) {
		return cfgURL, "config", false
	}
	if reqURL := inferRequestOrigin(r); reqURL != "" && !isLocalURL(reqURL) {
		return reqURL, "request", false
	}
	if cfgURL != "" {
		return cfgURL, "default", isLocalURL(cfgURL)
	}
	fallback := fmt.Sprintf("http://localhost:%d", s.cfg.App.Port)
	return fallback, "default", true
}

func inferRequestOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if idx := strings.Index(host, ","); idx >= 0 {
		host = strings.TrimSpace(host[:idx])
	}
	if host == "" {
		host = strings.TrimSpace(r.Host)
	}
	if host == "" {
		return ""
	}
	proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	if proto != "http" && proto != "https" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	return fmt.Sprintf("%s://%s", proto, strings.TrimRight(host, "/"))
}

func isLocalURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" || host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// inferNodeListenPort 依節點對外傳輸 URL 推斷本機監聽連接埠：
// 若明確指定非 80/443 的連接埠（如 http://192.168.1.10:8082），直接採用該埠號；否則採用預設 8081。
func inferNodeListenPort(publicURL string) int {
	parsed, err := url.Parse(strings.TrimSpace(publicURL))
	if err != nil {
		return defaultStandaloneNodePort
	}
	portStr := parsed.Port()
	if portStr == "" {
		return defaultStandaloneNodePort
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 || p > 65535 || p == 80 || p == 443 {
		return defaultStandaloneNodePort
	}
	return p
}

// buildNodeBootstrap 依當前 Panel 設定與目標節點參數動態產生可直接複製運行的 node.yaml 與環境變數範本。
func (s *Server) buildNodeBootstrap(r *http.Request, node *domain.Node, enrollmentToken string) NodeBootstrapSnippet {
	panelURL, source, isLocal := s.resolvePanelPublicURL(r)
	effectiveMode := s.effectiveNodeTransferMode(node)
	viaCloudflare := !isLocal && (effectiveMode == config.TransferModeCloudflare || s.cfg.Transfer.Mode == config.TransferModeCloudflare)

	nodePort := defaultStandaloneNodePort
	reservedGB := int64(defaultNodeReservedStorageGB)
	publicURL := ""
	if node != nil {
		publicURL = strings.TrimRight(strings.TrimSpace(node.PublicURL), "/")
		nodePort = inferNodeListenPort(publicURL)
		if node.StorageReservedBytes >= 0 {
			reservedGB = node.StorageReservedBytes / bytesPerGiB
		}
	}

	yamlLines := []string{
		"app:",
		`  mode: "node"`,
		`  host: "0.0.0.0"`,
		fmt.Sprintf("  port: %d", nodePort),
		"",
		"node:",
		fmt.Sprintf("  panel_url: %q", panelURL),
		fmt.Sprintf("  panel_via_cloudflare: %t # 若連線至 Panel 經過 Cloudflare 請保持 true（防 100 秒斷線）", viaCloudflare),
		`  panel_proxy_url: "" # 選填：HTTP/SOCKS5 代理`,
		`  panel_tls_insecure: false # 選填：內網自簽憑證設為 true`,
	}
	if publicURL != "" {
		yamlLines = append(yamlLines, fmt.Sprintf("  public_url: %q", publicURL))
	}
	yamlLines = append(yamlLines,
		fmt.Sprintf("  enrollment_token: %q", enrollmentToken),
		`  db_path: "data/node.db"`,
		`  storage_path: "storage"`,
		fmt.Sprintf("  storage_reserved_gb: %d # 本機磁碟保留底線", reservedGB),
		"",
		"log:",
		`  level: "info"`,
		`  format: "text"`,
	)

	envLines := []string{
		"APP_MODE=node",
		fmt.Sprintf("NODE_PORT=%d", nodePort),
		fmt.Sprintf("PANEL_URL=%s", panelURL),
		fmt.Sprintf("PANEL_VIA_CLOUDFLARE=%t", viaCloudflare),
		fmt.Sprintf("NODE_ENROLLMENT_TOKEN=%s", enrollmentToken),
		fmt.Sprintf("STORAGE_RESERVED_GB=%d", reservedGB),
	}
	if publicURL != "" {
		envLines = append(envLines, fmt.Sprintf("NODE_PUBLIC_URL=%s", publicURL))
	}
	envLines = append(envLines, "# 若 Node 在內網需經代理連外，可選填 PANEL_PROXY_URL=http://127.0.0.1:7890")

	return NodeBootstrapSnippet{
		PanelURL:        panelURL,
		PanelURLSource:  source,
		PanelURLIsLocal: isLocal,
		NodePort:        nodePort,
		ViaCloudflare:   viaCloudflare,
		YAML:            strings.Join(yamlLines, "\n"),
		Env:             strings.Join(envLines, "\n"),
		Token:           "NODE_ENROLLMENT_TOKEN=" + enrollmentToken,
	}
}
