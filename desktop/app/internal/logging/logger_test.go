package logging

import (
	"archive/zip"
	"io"
	"strings"
	"testing"
)

func TestExportDiagnosticsRedactsSecrets(t *testing.T) {
	logDir := t.TempDir()
	outDir := t.TempDir()

	mgr, err := New(logDir, "debug")
	if err != nil {
		t.Fatalf("建立日誌管理器失敗: %v", err)
	}
	mgr.Logger().Info("測試認證紀錄",
		"key", "mc_1234567890abcdef1234567890",
		"auth", "Bearer secret-jwt-token-value",
		"url", "https://node.test/files/1/content?token=signed_secret_123",
	)
	_ = mgr.Close()

	zipPath, err := mgr.ExportDiagnostics(outDir)
	if err != nil {
		t.Fatalf("匯出診斷包失敗: %v", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("開啟診斷 ZIP 失敗: %v", err)
	}
	defer zr.Close()

	if len(zr.File) == 0 {
		t.Fatalf("診斷 ZIP 不應為空")
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatalf("讀取 ZIP 內容失敗: %v", err)
	}
	raw, _ := io.ReadAll(rc)
	rc.Close()
	text := string(raw)

	for _, leaked := range []string{"mc_1234567890abcdef", "secret-jwt-token-value", "signed_secret_123"} {
		if strings.Contains(text, leaked) {
			t.Fatalf("診斷日誌不應洩漏敏感資訊 %q，實際內容：\n%s", leaked, text)
		}
	}
	if !strings.Contains(text, "[REDACTED]") {
		t.Fatalf("預期應出現遮蔽標記 [REDACTED]")
	}
}
