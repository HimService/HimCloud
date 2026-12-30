package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestArchiveDownload_MultiFilesAndRecursiveFolderZip(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Node.DBPath = filepath.Join(tmpDir, "node.db")
	cfg.Node.StoragePath = filepath.Join(tmpDir, "storage")
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	nodeStore, err := nodedb.Open(ctx, cfg.Node.DBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer nodeStore.Close()

	storageMgr, err := storage.NewManager(cfg.Node.StoragePath, 10, 1)
	if err != nil {
		t.Fatalf("建立儲存管理失敗: %v", err)
	}
	defer storageMgr.Close()

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localSvc := nodesvc.New("", "TW-01", "Taiwan", nodeStore, storageMgr, logger)
	localSvc.SetSigner(signer)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "TW-01", "Taiwan", "", 10, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// 1. 初始化管理員並取得預設硬碟與 CSRF Token
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud Archive Test",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass12345!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: err=%v status=%v", err, resp)
	}
	_ = resp.Body.Close()

	var csrfToken string
	for _, c := range resp.Cookies() {
		if c.Name == "mycloud_csrf" {
			csrfToken = c.Value
		}
	}

	meResp, err := client.Get(ts.URL + "/api/v1/me")
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("讀取 /api/v1/me 失敗: err=%v", err)
	}
	var meData struct {
		User   domain.User    `json:"user"`
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&meData)
	_ = meResp.Body.Close()
	if len(meData.Drives) == 0 {
		t.Fatalf("管理員缺少預設硬碟")
	}
	driveID := meData.Drives[0].ID
	userID := meData.User.ID

	// 輔助函式：建立實體物件與 FileNode
	createFile := func(parentID, name, content string, trashed bool) *domain.FileNode {
		objID, sha, err := localSvc.SaveInlineObject(ctx, driveID, []byte(content))
		if err != nil {
			t.Fatalf("建立實體物件失敗: %v", err)
		}
		now := time.Now().UTC()
		fn := &domain.FileNode{
			ID:        uuid.NewString(),
			DriveID:   driveID,
			ParentID:  parentID,
			Name:      name,
			IsDir:     false,
			MimeType:  "text/plain",
			SizeBytes: int64(len(content)),
			ObjectID:  objID,
			SHA256:    sha,
			IsTrashed: trashed,
			CreatedBy: userID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := panelStore.CreateFile(ctx, fn); err != nil {
			t.Fatalf("建立檔案紀錄失敗: %v", err)
		}
		if trashed {
			_ = panelStore.TrashFile(ctx, fn.ID, true)
		}
		return fn
	}
	createFolder := func(parentID, name string) *domain.FileNode {
		now := time.Now().UTC()
		fn := &domain.FileNode{
			ID:        uuid.NewString(),
			DriveID:   driveID,
			ParentID:  parentID,
			Name:      name,
			IsDir:     true,
			MimeType:  "inode/directory",
			CreatedBy: userID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := panelStore.CreateFile(ctx, fn); err != nil {
			t.Fatalf("建立資料夾紀錄失敗: %v", err)
		}
		return fn
	}

	// 2. 建立測試目錄結構：
	// - 根檔案A.txt
	// - 專案資料夾/
	//     - 說明.md
	//     - 子目錄/
	//         - 程式碼.go
	//     - 空子目錄/
	//     - 垃圾檔.txt (已在垃圾桶，不應被打包)
	rootFile := createFile("", "根檔案A.txt", "hello root", false)
	projDir := createFolder("", "專案資料夾")
	_ = createFile(projDir.ID, "說明.md", "# 專案說明", false)
	subDir := createFolder(projDir.ID, "子目錄")
	_ = createFile(subDir.ID, "程式碼.go", "package main", false)
	_ = createFolder(projDir.ID, "空子目錄")
	_ = createFile(projDir.ID, "垃圾檔.txt", "should not be included", true)

	requestAndUnzip := func(fileIDs []string, archiveName string) (map[string]string, string) {
		body, _ := json.Marshal(map[string]any{
			"file_ids":     fileIDs,
			"archive_name": archiveName,
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/download-archive-ticket", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrfToken)
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("呼叫 download-archive-ticket 失敗: %v", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(res.Body)
			t.Fatalf("download-archive-ticket 預期 200，實際 %d: %s", res.StatusCode, string(raw))
		}
		var ticket struct {
			URL      string `json:"url"`
			FileName string `json:"file_name"`
		}
		if err := json.NewDecoder(res.Body).Decode(&ticket); err != nil {
			t.Fatalf("解析 ticket 回應失敗: %v", err)
		}

		dlResp, err := client.Get(ts.URL + ticket.URL)
		if err != nil {
			t.Fatalf("下載 ZIP 串流失敗: %v", err)
		}
		defer dlResp.Body.Close()
		if dlResp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(dlResp.Body)
			t.Fatalf("下載 ZIP 預期 200，實際 %d: %s", dlResp.StatusCode, string(raw))
		}
		zipBytes, err := io.ReadAll(dlResp.Body)
		if err != nil {
			t.Fatalf("讀取 ZIP 串流失敗: %v", err)
		}

		zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
		if err != nil {
			t.Fatalf("解壓縮 ZIP 失敗: %v", err)
		}
		out := make(map[string]string, len(zr.File))
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("開啟 ZIP 項目 %s 失敗: %v", f.Name, err)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			out[f.Name] = string(b)
		}
		return out, ticket.FileName
	}

	// 3. 測試情境一：下載單一資料夾（應遞迴包含子目錄、空子目錄，並排除垃圾桶檔案）
	folderEntries, folderZipName := requestAndUnzip([]string{projDir.ID}, "")
	if folderZipName != "專案資料夾.zip" {
		t.Fatalf("單一資料夾預設檔名預期 專案資料夾.zip，實際=%q", folderZipName)
	}
	if folderEntries["專案資料夾/說明.md"] != "# 專案說明" {
		t.Fatalf("缺少或內容不符: 專案資料夾/說明.md")
	}
	if folderEntries["專案資料夾/子目錄/程式碼.go"] != "package main" {
		t.Fatalf("缺少或內容不符: 專案資料夾/子目錄/程式碼.go")
	}
	if _, ok := folderEntries["專案資料夾/空子目錄/"]; !ok {
		t.Fatalf("ZIP 應保留空子目錄 專案資料夾/空子目錄/")
	}
	if _, leaked := folderEntries["專案資料夾/垃圾檔.txt"]; leaked {
		t.Fatalf("已在垃圾桶的檔案不應出現在 ZIP 內")
	}

	// 4. 測試情境二：同時多選檔案與資料夾打包下載
	multiEntries, multiZipName := requestAndUnzip([]string{rootFile.ID, projDir.ID}, "批次下載測試")
	if multiZipName != "批次下載測試.zip" {
		t.Fatalf("自訂檔名預期 批次下載測試.zip，實際=%q", multiZipName)
	}
	if multiEntries["根檔案A.txt"] != "hello root" {
		t.Fatalf("多選 ZIP 缺少 根檔案A.txt")
	}
	if multiEntries["專案資料夾/子目錄/程式碼.go"] != "package main" {
		t.Fatalf("多選 ZIP 缺少遞迴資料夾內容")
	}
}
