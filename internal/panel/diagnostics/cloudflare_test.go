package diagnostics

import (
	"testing"

	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/netutil"
)

func TestEvaluateCloudflare_ActionHintForUntrustedProxy(t *testing.T) {
	appCfg := &config.Config{}
	appCfg.App.PublicURL = "https://cloud.example.com"
	appCfg.Security.CookieSecure = true
	appCfg.Transfer.ChunkSizeMB = 64

	featCfg := features.Settings{}

	// 1. 內網代理 IP 192.168.0.61 -> 應建議加入 192.168.0.61/32
	lanReport := EvaluateCloudflare(netutil.RealIPInspection{
		RemoteIP:        "192.168.0.61",
		ResolvedIP:      "192.168.0.61",
		SourceHeader:    "remote_addr",
		ViaCloudflare:   true,
		CFRay:           "test-TPE",
		TrustedProxyHit: false,
	}, appCfg, featCfg, 0, nil)

	var lanRealIPCheck *DiagnosticCheck
	for i := range lanReport.Checks {
		if lanReport.Checks[i].ID == "real_ip_trust" {
			lanRealIPCheck = &lanReport.Checks[i]
			break
		}
	}
	if lanRealIPCheck == nil || lanRealIPCheck.ActionHint == nil {
		t.Fatalf("預期 real_ip_trust 異常包含 ActionHint，實際=%+v", lanRealIPCheck)
	}
	if lanRealIPCheck.ActionHint.Type != ActionAddTrustedProxy || lanRealIPCheck.ActionHint.Value != "192.168.0.61/32" {
		t.Fatalf("預期建議加入 192.168.0.61/32，實際=%+v", lanRealIPCheck.ActionHint)
	}

	// 2. 本機迴路 127.0.0.1 -> 應建議勾選信任本機 cloudflared 迴路
	loopbackReport := EvaluateCloudflare(netutil.RealIPInspection{
		RemoteIP:        "127.0.0.1",
		ResolvedIP:      "127.0.0.1",
		SourceHeader:    "remote_addr",
		ViaCloudflare:   true,
		CFRay:           "test-TPE",
		TrustedProxyHit: false,
	}, appCfg, featCfg, 0, nil)

	var lbCheck *DiagnosticCheck
	for i := range loopbackReport.Checks {
		if loopbackReport.Checks[i].ID == "real_ip_trust" {
			lbCheck = &loopbackReport.Checks[i]
			break
		}
	}
	if lbCheck == nil || lbCheck.ActionHint == nil || lbCheck.ActionHint.Type != ActionTrustLocalLoopback {
		t.Fatalf("預期本機迴路建議勾選 trust_local_loopback，實際=%+v", lbCheck)
	}
}
