package diagnostics

import (
	"testing"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/netutil"
)

func TestEvaluateCloudflare_ActionRequiredOnUntrustedProxyAndLargeChunk(t *testing.T) {
	cfg := config.Default()
	cfg.Transfer.ChunkSizeMB = 128 // 超過 CF 免費方案 100 MiB 上限
	feat := features.DefaultSettings()

	reqInfo := netutil.RealIPInspection{
		RemoteIP:        "127.0.0.1",
		ResolvedIP:      "127.0.0.1",
		SourceHeader:    "remote_addr",
		ViaCloudflare:   true,
		CFRay:           "89abc-TPE",
		TrustedProxyHit: false,
	}

	report := EvaluateCloudflare(reqInfo, cfg, feat, 0, nil)
	if report.Summary != "action_required" {
		t.Fatalf("預期 summary=action_required，實際=%s", report.Summary)
	}
	foundRealIPFail := false
	foundChunkFail := false
	for _, c := range report.Checks {
		if c.ID == "real_ip_trust" && c.Status == CheckStatusFail {
			foundRealIPFail = true
		}
		if c.ID == "chunk_size_100mb" && c.Status == CheckStatusFail {
			foundChunkFail = true
		}
	}
	if !foundRealIPFail || !foundChunkFail {
		t.Fatalf("預期偵測到 real_ip_trust 與 chunk_size_100mb 異常，checks=%+v", report.Checks)
	}
}

func TestEvaluateCloudflare_Healthy(t *testing.T) {
	cfg := config.Default()
	cfg.App.PublicURL = "https://cloud.example.com"
	cfg.Security.CookieSecure = true
	cfg.Transfer.ChunkSizeMB = 16

	feat := features.DefaultSettings()
	feat.Cloudflare.TrustLocalCloudflared = true

	reqInfo := netutil.RealIPInspection{
		RemoteIP:        "127.0.0.1",
		ResolvedIP:      "203.0.113.5",
		SourceHeader:    "CF-Connecting-IP",
		ViaCloudflare:   true,
		CFRay:           "89abc-TPE",
		CFCountry:       "TW",
		CFVisitorProto:  "https",
		TrustedProxyHit: true,
	}

	nodes := []domain.Node{
		{ID: "local", Name: "Local", IsLocal: true},
		{ID: "n2", Name: "Node2", IsLocal: false, PublicURL: "https://node2.example.com"},
	}

	report := EvaluateCloudflare(reqInfo, cfg, feat, 2, nodes)
	if report.Summary != "healthy" {
		t.Fatalf("預期 summary=healthy，實際=%s，checks=%+v", report.Summary, report.Checks)
	}
}
