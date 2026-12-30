package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLoginAutoIssuesDesktopAPIKeyAndDownloadsWithRange(t *testing.T) {
	payload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user":       map[string]any{"id": "u1", "username": "admin", "role": "admin"},
				"csrf_token": "csrf-123",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/api-keys":
			if r.Header.Get("X-CSRF-Token") != "csrf-123" {
				http.Error(w, "missing csrf", http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"raw_key": "mc_desktop_test_key_0001",
				"api_key": map[string]any{"prefix": "mc_desktop_"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/logout":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "ok"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/files/f1/download-ticket":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":  "/node/api/v1/files/obj1/content?token=t1",
				"file": map[string]any{"id": "f1", "name": "sample.txt", "size_bytes": len(payload)},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/node/api/v1/files/obj1/content":
			if r.Header.Get("Range") == "bytes=10-" {
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[10:])
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// 1. 測試帳密登入自動換發桌面 API Key
	res, err := NewClient(srv.URL, "").LoginWithPassword(context.Background(), "admin", "pass", "TestPC")
	if err != nil {
		t.Fatalf("帳密登入失敗: %v", err)
	}
	if res.Requires2FA || res.APIKey != "mc_desktop_test_key_0001" {
		t.Fatalf("未取得預期 API Key: %+v", res)
	}

	// 2. 測試 HTTP Range 斷點續傳下載（先預放前 10 bytes .mycloudpart）
	destPath := filepath.Join(t.TempDir(), "sample.txt")
	if err := os.WriteFile(destPath+".mycloudpart", payload[:10], 0o640); err != nil {
		t.Fatalf("建立斷點暫存檔失敗: %v", err)
	}
	if err := NewClient(srv.URL, res.APIKey).DownloadFile(context.Background(), "f1", destPath, nil); err != nil {
		t.Fatalf("斷點續傳下載失敗: %v", err)
	}
	got, err := os.ReadFile(destPath)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("續傳後檔案內容不符預期: got=%q err=%v", string(got), err)
	}
}

func TestGetFilePreviewTextAndZipAndSave(t *testing.T) {
	savedBody := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/files/txt1/download-ticket":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"url":  "/node/api/v1/files/obj_txt/content?token=t1",
				"file": map[string]any{"id": "txt1", "name": "notes.md", "mime_type": "text/markdown", "size_bytes": 11},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/node/api/v1/files/obj_txt/content":
			_, _ = w.Write([]byte("# Hello MD!"))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/files/txt1/content":
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			savedBody = string(b)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"file": map[string]any{"id": "txt1", "name": "notes.md", "version_count": 2},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/files/zip1/aux-tickets":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"zip_list_url": "/node/api/v1/files/obj_zip/zip-list?token=z1",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/node/api/v1/files/obj_zip/zip-list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entries": []map[string]any{
					{"name": "docs/readme.txt", "is_dir": false, "uncompressed_size": 128, "compressed_size": 64},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "mc_test")

	// 1. 純文字預覽與線上編輯儲存
	p, err := c.GetFilePreview(context.Background(), FileItem{ID: "txt1", Name: "notes.md"})
	if err != nil || p.Kind != "text" || p.Text != "# Hello MD!" || !p.Editable {
		t.Fatalf("文字預覽結果異常: %+v, err=%v", p, err)
	}
	updated, err := c.SaveTextFileContent(context.Background(), "txt1", "# Updated")
	if err != nil || savedBody != "# Updated" || updated.VersionCount != 2 {
		t.Fatalf("儲存文字檔異常: saved=%q updated=%+v err=%v", savedBody, updated, err)
	}

	// 2. ZIP 免下載目錄預覽
	zp, err := c.GetFilePreview(context.Background(), FileItem{ID: "zip1", Name: "archive.zip"})
	if err != nil || zp.Kind != "zip" || len(zp.ZipEntries) != 1 || zp.ZipEntries[0].Name != "docs/readme.txt" {
		t.Fatalf("ZIP 預覽結果異常: %+v, err=%v", zp, err)
	}
}
