package updater

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v2.0.0", "1.9.0-rc.1", 1},
		{"2.0.0", "2.0.0-rc.1", 1},
		{"2.0.0-rc.2", "2.0.0-rc.1", 1},
		{"v1.9.0-rc.1", "1.9.0-rc.1", 0},
		{"1.8.5", "1.9.0", -1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestExpectedAssetName(t *testing.T) {
	if got := ExpectedAssetName("linux", "amd64"); got != "mycloud-linux-amd64.tar.gz" {
		t.Fatalf("unexpected linux asset name: %s", got)
	}
	if got := ExpectedAssetName("windows", "amd64"); got != "mycloud-windows-amd64.zip" {
		t.Fatalf("unexpected windows asset name: %s", got)
	}
}

func createTestTarGz(t *testing.T, dest string, files map[string]string) {
	t.Helper()
	f, err := os.Create(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()

	for name, content := range files {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o755,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExtractReleaseArchive_ValidAndZipSlip(t *testing.T) {
	tmp := t.TempDir()
	goodTar := filepath.Join(tmp, "mycloud-linux-amd64.tar.gz")
	createTestTarGz(t, goodTar, map[string]string{
		"mycloud-linux-amd64/mycloud":             "#!/bin/sh\necho ok\n",
		"mycloud-linux-amd64/web/dist/index.html": "<html>ok</html>",
	})

	outDir := filepath.Join(tmp, "out-good")
	binPath, err := ExtractReleaseArchive(goodTar, outDir, "linux")
	if err != nil {
		t.Fatalf("合法壓縮包解壓失敗: %v", err)
	}
	if !strings.HasSuffix(binPath, "mycloud") {
		t.Fatalf("預期回傳 mycloud 執行檔路徑，實際=%s", binPath)
	}

	// 驗證防路徑穿越（Zip Slip）
	badTar := filepath.Join(tmp, "evil.tar.gz")
	createTestTarGz(t, badTar, map[string]string{
		"../../outside.txt": "pwned",
	})
	if _, err := ExtractReleaseArchive(badTar, filepath.Join(tmp, "out-bad"), "linux"); err == nil {
		t.Fatal("應阻擋路徑穿越壓縮包，但未回傳錯誤")
	}
}

func TestCheckApplyAndRollbackFlow(t *testing.T) {
	tmp := t.TempDir()
	tarPath := filepath.Join(tmp, "mycloud-linux-amd64.tar.gz")
	createTestTarGz(t, tarPath, map[string]string{
		"mycloud-linux-amd64/mycloud":             "binary-v2.0.0",
		"mycloud-linux-amd64/web/dist/index.html": "<html>v2.0.0</html>",
	})
	tarBytes, err := os.ReadFile(tarPath)
	if err != nil {
		t.Fatal(err)
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/HimService/HimCloud/releases/tags/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "latest",
				"name":         "主線自動建置 (main @ abc1234)",
				"body":         "自動建置自 main 分支",
				"html_url":     "https://github.com/HimService/HimCloud/releases/tag/latest",
				"prerelease":   true,
				"published_at": time.Now().UTC().Format(time.RFC3339),
				"assets": []map[string]any{
					{
						"name":                 "manifest.json",
						"browser_download_url": srv.URL + "/download/manifest.json",
						"size":                 120,
					},
					{
						"name":                 "mycloud-linux-amd64.tar.gz",
						"browser_download_url": srv.URL + "/download/mycloud-linux-amd64.tar.gz",
						"size":                 len(tarBytes),
					},
				},
			})
		case "/download/manifest.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"channel":        "main",
				"commit":         "abc1234567890abcdef1234567890abcdef12345",
				"short_sha":      "abc1234",
				"commit_message": "feat: auto rolling build",
				"built_at":       time.Now().UTC().Format(time.RFC3339),
			})
		case "/repos/HimService/HimCloud/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":     "v2.0.0",
					"name":         "Release v2.0.0",
					"body":         "新增管理員後台更新中心",
					"html_url":     "https://github.com/HimService/HimCloud/releases/tag/v2.0.0",
					"prerelease":   false,
					"published_at": time.Now().UTC().Format(time.RFC3339),
					"assets": []map[string]any{
						{
							"name":                 "mycloud-linux-amd64.tar.gz",
							"browser_download_url": srv.URL + "/download/mycloud-linux-amd64.tar.gz",
							"size":                 len(tarBytes),
						},
					},
				},
			})
		case "/download/mycloud-linux-amd64.tar.gz":
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(tarBytes)
		case "/webhook":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := NewService(nil, nil, nil)
	svc.updateRoot = filepath.Join(tmp, "updates")
	svc.apiBaseURL = srv.URL
	svc.targetOS = "linux"
	svc.targetArch = "amd64"
	svc.currentVersion = "1.9.0-rc.1"
	svc.currentCommit = "0000000"
	svc.httpClient = srv.Client()

	var restarted atomic.Int32
	svc.SetRestartHandler(func() {
		restarted.Add(1)
	})

	ctx := context.Background()
	snap, err := svc.CheckUpdates(ctx)
	if err != nil {
		t.Fatalf("CheckUpdates 失敗: %v", err)
	}
	if !snap.HasUpdate || snap.LatestRelease == nil || snap.LatestRelease.InstallKey != "main-abc1234" {
		t.Fatalf("預期偵測到主線自動建置 main-abc1234，實際=%+v", snap)
	}

	if err := svc.StartApplyRelease(ctx, "main-abc1234"); err != nil {
		t.Fatalf("StartApplyRelease 失敗: %v", err)
	}

	// 等待背景套用完成並觸發重啟
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if restarted.Load() > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if restarted.Load() == 0 {
		t.Fatalf("預期套用完成後觸發重啟，目前狀態=%+v", svc.Status(ctx))
	}

	after := svc.Status(ctx)
	if after.Environment.ActiveReleaseTag != "main-abc1234" {
		t.Fatalf("預期目前啟用版本為 main-abc1234，實際=%q", after.Environment.ActiveReleaseTag)
	}

	// 測試還原為映像檔原始版本
	if err := svc.Rollback(ctx, "", true); err != nil {
		t.Fatalf("Rollback 失敗: %v", err)
	}
	if got := readPointerFile(filepath.Join(svc.updateRoot, "current.txt")); got != "" {
		t.Fatalf("預期還原映像原始版後 current.txt 清空，實際=%q", got)
	}
}
