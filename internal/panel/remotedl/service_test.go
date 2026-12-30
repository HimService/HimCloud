package remotedl

import (
	"testing"

	"github.com/mycloud/mycloud/internal/panel/features"
)

func TestValidateTargetURLAndSSRF(t *testing.T) {
	policy := features.DefaultSettings().RemoteDownload
	policy.Enabled = true
	policy.AllowedDomains = []string{"releases.example.com"}
	policy.BlockedDomains = []string{"evil.releases.example.com"}

	if _, err := ValidateTargetURL("ftp://releases.example.com/a.zip", policy); err == nil {
		t.Fatal("不應允許 ftp 協定")
	}
	if _, err := ValidateTargetURL("https://other.com/a.zip", policy); err == nil {
		t.Fatal("不應允許白名單外網域")
	}
	if _, err := ValidateTargetURL("https://evil.releases.example.com/a.zip", policy); err == nil {
		t.Fatal("黑名單子網域應被封鎖")
	}
	if _, err := ValidateTargetURL("https://releases.example.com/v1/app.zip", policy); err != nil {
		t.Fatalf("合法白名單網址不應失敗: %v", err)
	}

	// SSRF 內網位址阻擋
	openPolicy := features.DefaultSettings().RemoteDownload
	openPolicy.Enabled = true
	for _, bad := range []string{"http://127.0.0.1/secret", "http://192.168.1.10/a", "http://10.0.0.1/a", "http://169.254.169.254/latest/meta-data/"} {
		if _, err := ValidateTargetURL(bad, openPolicy); err == nil {
			t.Fatalf("SSRF 防護應阻擋 %s", bad)
		}
	}
}
