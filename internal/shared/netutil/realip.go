package netutil

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
)

// CloudflareIPv4CIDRs 為 Cloudflare 官方公開邊緣節點 IPv4 網段（https://www.cloudflare.com/ips-v4）。
var CloudflareIPv4CIDRs = []string{
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
}

// CloudflareIPv6CIDRs 為 Cloudflare 官方公開邊緣節點 IPv6 網段（https://www.cloudflare.com/ips-v6）。
var CloudflareIPv6CIDRs = []string{
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
}

// LocalLoopbackCIDRs 為本機 cloudflared 隧道常見的迴路來源位址。
var LocalLoopbackCIDRs = []string{
	"127.0.0.1/32",
	"::1/128",
}

// RealIPInspection 描述單次 HTTP 請求的來源 IP 解析細節，供管理後台 CF 隧道診斷使用。
type RealIPInspection struct {
	RemoteIP         string `json:"remote_ip"`
	ResolvedIP       string `json:"resolved_ip"`
	SourceHeader     string `json:"source_header"` // remote_addr | CF-Connecting-IP | X-Forwarded-For
	ViaCloudflare    bool   `json:"via_cloudflare"`
	CFRay            string `json:"cf_ray,omitempty"`
	CFCountry        string `json:"cf_country,omitempty"`
	CFVisitorProto   string `json:"cf_visitor_proto,omitempty"`
	TrustedProxyHit  bool   `json:"trusted_proxy_hit"`
	SpoofRiskWarning string `json:"spoof_risk_warning,omitempty"`
}

// RealIPResolver 統一負責受信任代理驗證與真實用戶端 IP 解析，支援靜態設定與後台熱更新。
type RealIPResolver struct {
	mu            sync.RWMutex
	staticProxies []*net.IPNet
	allProxies    []*net.IPNet
}

// NewRealIPResolver 以靜態設定檔中的 TrustedProxies 清單建立解析器。
func NewRealIPResolver(staticEntries []string) *RealIPResolver {
	staticNets, _ := ParseCIDRList(staticEntries)
	r := &RealIPResolver{
		staticProxies: staticNets,
	}
	r.rebuildLocked(false, false, nil)
	return r
}

// ParseCIDRList 解析並驗證 IP 或 CIDR 字串清單；若包含無效格式則回傳錯誤。
func ParseCIDRList(entries []string) ([]*net.IPNet, error) {
	result := make([]*net.IPNet, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			ip := net.ParseIP(entry)
			if ip == nil {
				return nil, fmt.Errorf("無效的代理 IP 位址: %s", entry)
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			result = append(result, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, cidr, err := net.ParseCIDR(entry)
		if err != nil || cidr == nil {
			return nil, fmt.Errorf("無效的代理 CIDR 網段: %s", entry)
		}
		result = append(result, cidr)
	}
	return result, nil
}

// UpdateDynamicRules 熱更新管理後台設定的代理信任規則，無須重啟服務。
func (r *RealIPResolver) UpdateDynamicRules(trustLocalCloudflared, trustCloudflareCIDRs bool, extraEntries []string) error {
	extraNets, err := ParseCIDRList(extraEntries)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rebuildLocked(trustLocalCloudflared, trustCloudflareCIDRs, extraNets)
	return nil
}

// SimulateInspect 以暫時性的草稿代理規則在記憶體中模擬解析請求，絕不影響目前線上生效的規則。
// 回傳模擬解析結果、生效代理規則總數；若 extraEntries 含無效 IP/CIDR 則回傳錯誤。
func (r *RealIPResolver) SimulateInspect(
	req *http.Request,
	trustLocalCloudflared, trustCloudflareCIDRs bool,
	extraEntries []string,
) (RealIPInspection, int, error) {
	extraNets, err := ParseCIDRList(extraEntries)
	if err != nil {
		return RealIPInspection{}, 0, err
	}

	r.mu.RLock()
	staticCopy := make([]*net.IPNet, len(r.staticProxies))
	copy(staticCopy, r.staticProxies)
	r.mu.RUnlock()

	sim := &RealIPResolver{
		staticProxies: staticCopy,
	}
	sim.rebuildLocked(trustLocalCloudflared, trustCloudflareCIDRs, extraNets)
	return sim.Inspect(req), sim.TrustedCount(), nil
}

func (r *RealIPResolver) rebuildLocked(trustLocalCloudflared, trustCloudflareCIDRs bool, extraNets []*net.IPNet) {
	combined := make([]*net.IPNet, 0, len(r.staticProxies)+len(extraNets)+24)
	combined = append(combined, r.staticProxies...)
	if trustLocalCloudflared {
		localNets, _ := ParseCIDRList(LocalLoopbackCIDRs)
		combined = append(combined, localNets...)
	}
	if trustCloudflareCIDRs {
		cfV4, _ := ParseCIDRList(CloudflareIPv4CIDRs)
		cfV6, _ := ParseCIDRList(CloudflareIPv6CIDRs)
		combined = append(combined, cfV4...)
		combined = append(combined, cfV6...)
	}
	combined = append(combined, extraNets...)
	r.allProxies = combined
}

// TrustedCount 回傳目前生效的受信任代理規則數量。
func (r *RealIPResolver) TrustedCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.allProxies)
}

// IsTrustedProxy 檢查來源 IP 是否屬於受信任代理範圍。
func (r *RealIPResolver) IsTrustedProxy(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, cidr := range r.allProxies {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ClientIP 回傳驗證後的真實用戶端 IP；未命中受信任代理時絕不採信轉發標頭。
func (r *RealIPResolver) ClientIP(req *http.Request) string {
	return r.Inspect(req).ResolvedIP
}

// Inspect 分析請求的代理標頭與 Cloudflare 屬性，同時確保取出的 IP 經過嚴格格式驗證。
func (r *RealIPResolver) Inspect(req *http.Request) RealIPInspection {
	if req == nil {
		return RealIPInspection{SourceHeader: "remote_addr"}
	}
	remoteIP := RemoteAddrIP(req.RemoteAddr)
	cfRay := strings.TrimSpace(req.Header.Get("CF-Ray"))
	cfIPRaw := strings.TrimSpace(req.Header.Get("CF-Connecting-IP"))
	cfCountry := strings.TrimSpace(req.Header.Get("CF-IPCountry"))
	cfVisitor := strings.TrimSpace(req.Header.Get("CF-Visitor"))
	xffRaw := strings.TrimSpace(req.Header.Get("X-Forwarded-For"))

	viaCF := cfRay != "" || cfIPRaw != ""
	trusted := r.IsTrustedProxy(remoteIP)

	res := RealIPInspection{
		RemoteIP:        remoteIP,
		ResolvedIP:      remoteIP,
		SourceHeader:    "remote_addr",
		ViaCloudflare:   viaCF,
		CFRay:           cfRay,
		CFCountry:       cfCountry,
		CFVisitorProto:  parseCFVisitorProto(cfVisitor),
		TrustedProxyHit: trusted,
	}

	if trusted {
		if parsed := parseValidIP(cfIPRaw); parsed != "" {
			res.ResolvedIP = parsed
			res.SourceHeader = "CF-Connecting-IP"
			return res
		}
		if xffRaw != "" {
			// 由左至右取第一個合法 IP；並過濾不合法字元防止日誌注入
			parts := strings.Split(xffRaw, ",")
			if parsed := parseValidIP(parts[0]); parsed != "" {
				res.ResolvedIP = parsed
				res.SourceHeader = "X-Forwarded-For"
				return res
			}
		}
		return res
	}

	if viaCF {
		res.SpoofRiskWarning = fmt.Sprintf(
			"偵測到 Cloudflare 標頭（CF-Connecting-IP=%s），但來源代理 IP（%s）未列入受信任代理清單，系統已保守忽略該標頭；若確實經由 cloudflared 連線，請於後台開啟「信任本機 cloudflared」或將 %s 加入受信任代理。",
			sanitizeHeaderPreview(cfIPRaw), remoteIP, remoteIP,
		)
	}
	return res
}

// RemoteAddrIP 從 http.Request.RemoteAddr 抽出純 IP 字串。
func RemoteAddrIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		return strings.TrimSpace(remoteAddr)
	}
	return strings.TrimSpace(host)
}

func parseValidIP(raw string) string {
	clean := strings.TrimSpace(raw)
	if clean == "" {
		return ""
	}
	ip := net.ParseIP(clean)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func parseCFVisitorProto(raw string) string {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, `"https"`) {
		return "https"
	}
	if strings.Contains(lower, `"http"`) {
		return "http"
	}
	return ""
}

func sanitizeHeaderPreview(raw string) string {
	if raw == "" {
		return "(空)"
	}
	if len(raw) > 45 {
		return raw[:45] + "..."
	}
	return raw
}
