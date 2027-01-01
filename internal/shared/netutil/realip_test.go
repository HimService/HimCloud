package netutil

import (
	"net/http/httptest"
	"testing"
)

func TestRealIPResolver_UntrustedSpoofRejected(t *testing.T) {
	r := NewRealIPResolver(nil)
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "198.51.100.25:44321"
	req.Header.Set("CF-Connecting-IP", "203.0.113.9")
	req.Header.Set("CF-Ray", "89abc123-TPE")

	insp := r.Inspect(req)
	if insp.ResolvedIP != "198.51.100.25" {
		t.Fatalf("未受信任來源不應採信 CF-Connecting-IP，實際=%s", insp.ResolvedIP)
	}
	if insp.TrustedProxyHit {
		t.Fatalf("預期 TrustedProxyHit=false")
	}
	if insp.SpoofRiskWarning == "" {
		t.Fatalf("預期出現未信任代理警告訊息")
	}
}

func TestRealIPResolver_TrustLocalCloudflaredAndDynamicRules(t *testing.T) {
	r := NewRealIPResolver(nil)
	if err := r.UpdateDynamicRules(true, false, []string{"172.17.0.0/16"}); err != nil {
		t.Fatalf("更新動態規則失敗: %v", err)
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "127.0.0.1:52341"
	req.Header.Set("CF-Connecting-IP", "203.0.113.42")
	req.Header.Set("CF-Ray", "89abc456-TPE")
	req.Header.Set("CF-Visitor", `{"scheme":"https"}`)

	insp := r.Inspect(req)
	if insp.ResolvedIP != "203.0.113.42" || insp.SourceHeader != "CF-Connecting-IP" {
		t.Fatalf("預期還原 CF-Connecting-IP=203.0.113.42，實際=%+v", insp)
	}
	if insp.CFVisitorProto != "https" || !insp.TrustedProxyHit {
		t.Fatalf("預期 https 與 TrustedProxyHit=true，實際=%+v", insp)
	}

	// 驗證格式異常的 CF-Connecting-IP 不得被採信（防止日誌注入）
	badReq := httptest.NewRequest("GET", "/", nil)
	badReq.RemoteAddr = "127.0.0.1:52341"
	badReq.Header.Set("CF-Connecting-IP", "not-an-ip\r\ninjected")
	if got := r.ClientIP(badReq); got != "127.0.0.1" {
		t.Fatalf("不合法 IP 標頭應回退為 RemoteAddr，實際=%s", got)
	}
}

func TestRealIPResolver_TrustCloudflareCIDRs(t *testing.T) {
	r := NewRealIPResolver(nil)
	if err := r.UpdateDynamicRules(false, true, nil); err != nil {
		t.Fatalf("啟用 Cloudflare CIDR 失敗: %v", err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "173.245.48.10:12345"
	req.Header.Set("CF-Connecting-IP", "198.51.100.88")
	if got := r.ClientIP(req); got != "198.51.100.88" {
		t.Fatalf("預期信任 Cloudflare 官方網段，實際=%s", got)
	}

	if err := r.UpdateDynamicRules(false, false, []string{"invalid-cidr/999"}); err == nil {
		t.Fatalf("預期無效 CIDR 回傳錯誤")
	}
}

func TestRealIPResolver_SimulateInspectDoesNotMutateLiveRules(t *testing.T) {
	r := NewRealIPResolver(nil)
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.168.0.61:51234"
	req.Header.Set("CF-Connecting-IP", "203.0.113.77")
	req.Header.Set("CF-Ray", "a733273a2f2a03f0-TPE")

	// 線上尚未信任 192.168.0.61
	if live := r.Inspect(req); live.TrustedProxyHit || live.ResolvedIP != "192.168.0.61" {
		t.Fatalf("預期線上未信任 192.168.0.61，實際=%+v", live)
	}

	// Dry-Run 模擬加入 192.168.0.61/32
	sim, count, err := r.SimulateInspect(req, false, false, []string{"192.168.0.61/32"})
	if err != nil {
		t.Fatalf("模擬解析失敗: %v", err)
	}
	if !sim.TrustedProxyHit || sim.ResolvedIP != "203.0.113.77" || sim.SourceHeader != "CF-Connecting-IP" {
		t.Fatalf("預期模擬還原真實 IP 203.0.113.77，實際=%+v", sim)
	}
	if count != 1 {
		t.Fatalf("預期模擬規則數為 1，實際=%d", count)
	}

	// 確認線上規則未被污染
	if liveAfter := r.Inspect(req); liveAfter.TrustedProxyHit || r.TrustedCount() != 0 {
		t.Fatalf("SimulateInspect 不得修改線上規則，實際=%+v, count=%d", liveAfter, r.TrustedCount())
	}

	// 無效格式如 127.0.0.1/::1 應回傳明確錯誤
	if _, _, err := r.SimulateInspect(req, false, false, []string{"127.0.0.1/::1"}); err == nil {
		t.Fatalf("預期 127.0.0.1/::1 回傳格式錯誤")
	}
}
