package mailer

import (
	"strings"
	"testing"
)

func TestBuildRawMessage(t *testing.T) {
	raw, err := BuildRawMessage("MyCloud <noreply@example.com>", "user@example.com", "重設密碼", "請點擊連結重設密碼")
	if err != nil {
		t.Fatalf("建立合法郵件失敗: %v", err)
	}
	if !strings.Contains(string(raw), "Subject: 重設密碼\r\n") {
		t.Fatalf("郵件內容缺少 Subject: %s", string(raw))
	}

	if _, err := BuildRawMessage("noreply@example.com", "user@example.com", "注入\r\nBcc: evil@evil.com", "hi"); err == nil {
		t.Fatal("應阻擋包含換行字元的 Header Injection")
	}
}
