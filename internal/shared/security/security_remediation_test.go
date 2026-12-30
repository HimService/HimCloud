package security_test

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestSSRFValidatorsAndPrivateIPCheck(t *testing.T) {
	// 1. 私有與保留 IP 必須一律拒絕
	blockedIPs := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
	}
	for _, s := range blockedIPs {
		if !security.IsPrivateOrReservedIP(net.ParseIP(s)) {
			t.Errorf("預期 %s 應被判定為私有/保留 IP", s)
		}
	}
	if security.IsPrivateOrReservedIP(net.ParseIP("1.1.1.1")) {
		t.Error("1.1.1.1 為公開 IP，不應被誤判為私有 IP")
	}

	// 2. Discord Webhook URL 嚴格白名單
	if err := security.ValidateDiscordWebhookURL("https://discord.com/api/webhooks/123456/abcdef"); err != nil {
		t.Errorf("合法 Discord Webhook 不應失敗: %v", err)
	}
	for _, bad := range []string{
		"http://discord.com/api/webhooks/123/abc",
		"https://evil.example.com/api/webhooks/123/abc",
		"https://169.254.169.254/latest/meta-data/",
		"https://discord.com/other/path",
	} {
		if err := security.ValidateDiscordWebhookURL(bad); err == nil {
			t.Errorf("不合法 Discord Webhook 應被拒絕: %s", bad)
		}
	}

	// 3. 外部端點驗證
	if err := security.ValidateExternalURL("https://s3.example.com/bucket", true); err != nil {
		t.Errorf("合法 HTTPS 端點不應失敗: %v", err)
	}
	for _, bad := range []string{
		"http://s3.example.com/bucket",
		"https://127.0.0.1:9000/bucket",
		"https://169.254.169.254/latest",
		"https://user:pass@s3.example.com/bucket",
	} {
		if err := security.ValidateExternalURL(bad, true); err == nil {
			t.Errorf("不合法外部端點應被拒絕: %s", bad)
		}
	}
}

func TestDeriveNodeSecretNeverReturnsMaster(t *testing.T) {
	master := "master-secret-0123456789abcdef0123456789"
	derivedEmpty := security.DeriveNodeSecret(master, "")
	if derivedEmpty == master {
		t.Fatal("空白 nodeID 絕不可直接回傳原始 masterSecret")
	}
	if derivedEmpty == security.DeriveNodeSecret(master, "node-a") {
		t.Fatal("空白 nodeID 衍生金鑰不應與具體節點碰撞")
	}
}

func TestArgon2ParameterBoundsAndShortSecret(t *testing.T) {
	// 異常 p=0 與過大記憶體參數應被拒絕而非 panic 或 OOM
	badHashes := []string{
		"$argon2id$v=19$m=65536,t=1,p=0$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaA",
		"$argon2id$v=19$m=9999999,t=1,p=1$c2FsdHNhbHRzYWx0$aGFzaGhhc2hoYXNoaGFzaA",
	}
	for _, h := range badHashes {
		if ok, err := security.VerifyPassword("password123", h); err == nil || ok {
			t.Errorf("異常 Argon2 參數應回傳錯誤: %s", h)
		}
	}

	// 分享短密碼 Argon2id 雜湊與驗證
	h, err := security.HashSecret("1234")
	if err != nil {
		t.Fatalf("HashSecret 失敗: %v", err)
	}
	if !strings.HasPrefix(h, "$argon2id$") {
		t.Fatalf("預期 Argon2id 格式，實際=%s", h)
	}
	if ok, err := security.VerifyPassword("1234", h); err != nil || !ok {
		t.Fatalf("HashSecret 驗證失敗: ok=%v err=%v", ok, err)
	}
}

func TestTOTPStepAndAPIKeyQueryRedaction(t *testing.T) {
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		t.Fatalf("產生 TOTP 密鑰失敗: %v", err)
	}
	now := time.Now()
	code, err := security.GenerateTOTPAt(secret, now)
	if err != nil {
		t.Fatalf("產生 TOTP 失敗: %v", err)
	}
	step, ok := security.VerifyTOTPCodeStep(secret, code, now)
	if !ok || step != now.UTC().Unix()/30 {
		t.Fatalf("TOTP 驗證與時間步不符: ok=%v step=%d", ok, step)
	}

	redacted := logging.RedactURLQuery("/s3/drive-1/obj?api_key=mc_secret123&other=1")
	if strings.Contains(redacted, "mc_secret123") {
		t.Fatalf("api_key 查詢參數應被日誌遮蔽: %s", redacted)
	}
}
