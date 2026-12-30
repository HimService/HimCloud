package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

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

func TestSharedDriveMetadataAndRenameAPI(t *testing.T) {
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

	storageMgr, _ := storage.NewManager(cfg.Node.StoragePath, 10, 1)
	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localSvc := nodesvc.New("", "local-node", "Taiwan", nodeStore, storageMgr, logger)
	localSvc.SetSigner(signer)
	localNode, _ := nodeMgr.RegisterLocalNode(ctx, "local-node", "Taiwan", "http://localhost:8080", 10, localSvc)
	localSvc.SetNodeID(localNode.ID)

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	doJSON := func(c *http.Client, method, path, csrf string, body any) *http.Response {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		res, err := c.Do(req)
		if err != nil {
			t.Fatalf("%s %s 失敗: %v", method, path, err)
		}
		return res
	}

	// 1. 初始化系統並登入 admin
	adminJar, _ := cookiejar.New(nil)
	adminClient := &http.Client{Jar: adminJar}
	initRes := doJSON(adminClient, http.MethodPost, "/api/v1/setup/initialize", "", map[string]string{
		"site_name": "MyCloud UX Test",
		"username":  "alice",
		"email":     "alice@example.com",
		"password":  "StrongPass123!",
	})
	var initPayload struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(initRes.Body).Decode(&initPayload)
	initRes.Body.Close()
	if initRes.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗，狀態碼: %d", initRes.StatusCode)
	}

	// 取得 alice 的預設硬碟
	meRes := doJSON(adminClient, http.MethodGet, "/api/v1/me", "", nil)
	var mePayload struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(meRes.Body).Decode(&mePayload)
	meRes.Body.Close()
	if len(mePayload.Drives) == 0 {
		t.Fatalf("預期 alice 至少有一個預設硬碟")
	}
	aliceDrive := mePayload.Drives[0]
	if aliceDrive.OwnerUsername != "alice" || aliceDrive.AccessRole != "owner" {
		t.Fatalf("預期 owner_username=alice, access_role=owner，實際為 %q / %q", aliceDrive.OwnerUsername, aliceDrive.AccessRole)
	}

	// 2. 建立第二位使用者 bob
	createUserRes := doJSON(adminClient, http.MethodPost, "/api/v1/admin/users", initPayload.CSRFToken, map[string]any{
		"username":         "bob",
		"email":            "bob@example.com",
		"password":         "BobStrongPass123!",
		"role":             "user",
		"storage_limit_gb": 5,
	})
	createUserRes.Body.Close()
	if createUserRes.StatusCode != http.StatusCreated {
		t.Fatalf("建立使用者 bob 失敗，狀態碼: %d", createUserRes.StatusCode)
	}

	// 3. 嘗試將擁有者自己加入共用成員應被拒絕（400）
	selfShareRes := doJSON(adminClient, http.MethodPost, "/api/v1/drives/"+aliceDrive.ID+"/members", initPayload.CSRFToken, map[string]any{
		"identifier": "alice",
		"role":       "editor",
	})
	selfShareRes.Body.Close()
	if selfShareRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("預期將擁有者自己加為共用成員回傳 400，實際為 %d", selfShareRes.StatusCode)
	}

	// 4. 將 alice 的硬碟分享給 bob（editor）
	shareRes := doJSON(adminClient, http.MethodPost, "/api/v1/drives/"+aliceDrive.ID+"/members", initPayload.CSRFToken, map[string]any{
		"identifier":   "bob",
		"role":         "editor",
		"can_download": true,
		"can_delete":   true,
		"can_share":    false,
	})
	shareRes.Body.Close()
	if shareRes.StatusCode != http.StatusCreated {
		t.Fatalf("分享硬碟給 bob 失敗，狀態碼: %d", shareRes.StatusCode)
	}

	// 驗證 alice 查詢自己硬碟時 member_count == 1
	aliceDrivesRes := doJSON(adminClient, http.MethodGet, "/api/v1/drives", "", nil)
	var aliceDrivesPayload struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(aliceDrivesRes.Body).Decode(&aliceDrivesPayload)
	aliceDrivesRes.Body.Close()
	if len(aliceDrivesPayload.Drives) == 0 || aliceDrivesPayload.Drives[0].MemberCount != 1 {
		t.Fatalf("預期 alice 硬碟 member_count=1，實際為 %+v", aliceDrivesPayload.Drives)
	}

	// 5. 以 bob 登入並檢查 /api/v1/drives/shared
	bobJar, _ := cookiejar.New(nil)
	bobClient := &http.Client{Jar: bobJar}
	bobLoginRes := doJSON(bobClient, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"identifier": "bob",
		"password":   "BobStrongPass123!",
	})
	var bobLoginPayload struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(bobLoginRes.Body).Decode(&bobLoginPayload)
	bobLoginRes.Body.Close()
	if bobLoginRes.StatusCode != http.StatusOK {
		t.Fatalf("bob 登入失敗，狀態碼: %d", bobLoginRes.StatusCode)
	}

	bobSharedRes := doJSON(bobClient, http.MethodGet, "/api/v1/drives/shared", "", nil)
	var bobSharedPayload struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(bobSharedRes.Body).Decode(&bobSharedPayload)
	bobSharedRes.Body.Close()
	if len(bobSharedPayload.Drives) != 1 {
		t.Fatalf("預期 bob 看到 1 個共用硬碟，實際為 %d", len(bobSharedPayload.Drives))
	}
	sharedDrive := bobSharedPayload.Drives[0]
	if sharedDrive.OwnerUsername != "alice" || sharedDrive.AccessRole != "editor" || sharedDrive.MemberCount != 1 {
		t.Fatalf("共用硬碟中繼資料不正確: owner=%q role=%q member_count=%d",
			sharedDrive.OwnerUsername, sharedDrive.AccessRole, sharedDrive.MemberCount)
	}

	// 6. bob（非擁有者）嘗試幫 alice 的硬碟更名應回傳 403
	bobRenameRes := doJSON(bobClient, http.MethodPatch, "/api/v1/drives/"+aliceDrive.ID, bobLoginPayload.CSRFToken, map[string]string{
		"name": "被竄改名稱",
	})
	bobRenameRes.Body.Close()
	if bobRenameRes.StatusCode != http.StatusForbidden {
		t.Fatalf("預期非擁有者更名硬碟回傳 403，實際為 %d", bobRenameRes.StatusCode)
	}

	// 7. 空白名稱或過長名稱應回傳 400
	emptyRenameRes := doJSON(adminClient, http.MethodPatch, "/api/v1/drives/"+aliceDrive.ID, initPayload.CSRFToken, map[string]string{
		"name": "   ",
	})
	emptyRenameRes.Body.Close()
	if emptyRenameRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("預期空白硬碟名稱回傳 400，實際為 %d", emptyRenameRes.StatusCode)
	}

	longRenameRes := doJSON(adminClient, http.MethodPatch, "/api/v1/drives/"+aliceDrive.ID, initPayload.CSRFToken, map[string]string{
		"name": strings.Repeat("長", 65),
	})
	longRenameRes.Body.Close()
	if longRenameRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("預期超過 64 字元硬碟名稱回傳 400，實際為 %d", longRenameRes.StatusCode)
	}

	// 8. alice 成功更名為「專案素材庫」，且 bob 端即時看到新名稱
	okRenameRes := doJSON(adminClient, http.MethodPatch, "/api/v1/drives/"+aliceDrive.ID, initPayload.CSRFToken, map[string]string{
		"name": "專案素材庫",
	})
	var renamePayload struct {
		Drive domain.Drive `json:"drive"`
	}
	_ = json.NewDecoder(okRenameRes.Body).Decode(&renamePayload)
	okRenameRes.Body.Close()
	if okRenameRes.StatusCode != http.StatusOK || renamePayload.Drive.Name != "專案素材庫" {
		t.Fatalf("alice 更名硬碟失敗: status=%d name=%q", okRenameRes.StatusCode, renamePayload.Drive.Name)
	}

	bobSharedAfterRes := doJSON(bobClient, http.MethodGet, "/api/v1/drives/shared", "", nil)
	var bobSharedAfter struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(bobSharedAfterRes.Body).Decode(&bobSharedAfter)
	bobSharedAfterRes.Body.Close()
	if len(bobSharedAfter.Drives) != 1 || bobSharedAfter.Drives[0].Name != "專案素材庫" {
		t.Fatalf("預期 bob 看到更名後的「專案素材庫」，實際為 %+v", bobSharedAfter.Drives)
	}
}
