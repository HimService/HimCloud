package tests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	"github.com/mycloud/mycloud/internal/panel/features"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	"github.com/mycloud/mycloud/internal/panel/remotedl"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/panel/scheduler"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestSecurityAuditRemediations(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	logger := logging.New("error", "text")
	cfg := config.Default()
	cfg.App.Mode = config.ModeAllInOne
	cfg.App.DataDir = dir
	cfg.App.PublicURL = "https://panel.example.com"
	cfg.Database.PanelDBPath = filepath.Join(dir, "panel.db")
	cfg.Security.CookieSecure = false

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signingSecret := "security-audit-remediation-secret-123456"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(dir, "backups"), logger)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(dir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()
	localStorage, err := storage.NewManager(filepath.Join(dir, "storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立儲存空間失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local-Sec", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local-Sec", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))
	localSvc.SetAllowedOrigins([]string{"https://panel.example.com"})

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	srv := httptest.NewServer(panelSrv.Router())
	defer srv.Close()
	client := srv.Client()

	// 初始化管理員
	initResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/setup/initialize", "", "", map[string]any{
		"site_name": "MyCloud SecTest",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass123!",
	})
	if initResp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: %d", initResp.StatusCode)
	}
	// 驗證 CSP 安全標頭已存在
	if csp := initResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("回應缺少預期的 Content-Security-Policy 標頭，實際: %q", csp)
	}
	adminCookie, adminCSRF := extractAuthCookies(initResp)
	initResp.Body.Close()

	// 驗證 Node CORS 白名單阻擋未授權來源，放行白名單來源
	corsBad, _ := http.NewRequest(http.MethodOptions, srv.URL+"/node/api/v1/health", nil)
	corsBad.Header.Set("Origin", "https://evil.example.net")
	corsBadResp, err := client.Do(corsBad)
	if err != nil {
		t.Fatalf("CORS 測試請求失敗: %v", err)
	}
	corsBadResp.Body.Close()
	if got := corsBadResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("未在白名單的 HTTPS 來源不應被允許 CORS，實際: %q", got)
	}

	corsGood, _ := http.NewRequest(http.MethodOptions, srv.URL+"/node/api/v1/health", nil)
	corsGood.Header.Set("Origin", "https://panel.example.com")
	corsGoodResp, err := client.Do(corsGood)
	if err != nil {
		t.Fatalf("CORS 白名單請求失敗: %v", err)
	}
	corsGoodResp.Body.Close()
	if got := corsGoodResp.Header.Get("Access-Control-Allow-Origin"); got != "https://panel.example.com" {
		t.Fatalf("白名單來源應被允許 CORS，實際: %q", got)
	}

	// 取得管理員預設硬碟並為管理員建立第二顆硬碟，以測試 API Key drive_id 限制
	drivesResp := mustJSONReq(t, client, http.MethodGet, srv.URL+"/api/v1/drives", adminCookie, adminCSRF, nil)
	var drivesBody struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(drivesResp.Body).Decode(&drivesBody)
	drivesResp.Body.Close()
	drive1 := drivesBody.Drives[0]

	drive2 := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: drive1.OwnerUserID,
		NodeID:      localNode.ID,
		Name:        "機密硬碟二",
		QuotaBytes:  5 << 30,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}
	if err := panelStore.CreateDrive(ctx, drive2); err != nil {
		t.Fatalf("建立第二顆硬碟失敗: %v", err)
	}

	// 1. 測試 API Key 綁定 drive1 時不可存取 drive2，且 /api/v1/drives 僅列出 drive1
	keyResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/api-keys", adminCookie, adminCSRF, map[string]any{
		"name":     "drive1-only",
		"scopes":   []string{"read", "write", "sync"},
		"drive_id": drive1.ID,
	})
	if keyResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立限定硬碟 API Key 失敗: %d", keyResp.StatusCode)
	}
	var keyBody struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.NewDecoder(keyResp.Body).Decode(&keyBody)
	keyResp.Body.Close()

	reqAllowed, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/drives/"+drive1.ID+"/files", nil)
	reqAllowed.Header.Set("Authorization", "Bearer "+keyBody.RawKey)
	respAllowed, _ := client.Do(reqAllowed)
	respAllowed.Body.Close()
	if respAllowed.StatusCode != http.StatusOK {
		t.Fatalf("限定硬碟 API Key 存取授權硬碟應成功，實際: %d", respAllowed.StatusCode)
	}

	reqDenied, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/drives/"+drive2.ID+"/files", nil)
	reqDenied.Header.Set("Authorization", "Bearer "+keyBody.RawKey)
	respDenied, _ := client.Do(reqDenied)
	respDenied.Body.Close()
	if respDenied.StatusCode != http.StatusForbidden {
		t.Fatalf("限定硬碟 API Key 存取未授權硬碟應回傳 403，實際: %d", respDenied.StatusCode)
	}

	reqList, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/drives", nil)
	reqList.Header.Set("Authorization", "Bearer "+keyBody.RawKey)
	respList, _ := client.Do(reqList)
	var scopedDrives struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(respList.Body).Decode(&scopedDrives)
	respList.Body.Close()
	if len(scopedDrives.Drives) != 1 || scopedDrives.Drives[0].ID != drive1.ID {
		t.Fatalf("限定硬碟 API Key 查詢硬碟清單應僅回傳授權硬碟，實際: %+v", scopedDrives.Drives)
	}

	// 2. 測試跨使用者 SHA-256 秒傳隔離（Bob 不可秒傳 Admin 的私密檔案）
	secretData := []byte("top-secret-admin-document-2026")
	savedObj, err := localSvc.SaveInline(ctx, protocol.SaveInlineObjectRequest{
		DriveID: drive1.ID,
		Data:    secretData,
	})
	if err != nil {
		t.Fatalf("寫入測試物件失敗: %v", err)
	}
	now := time.Now().UTC()
	adminFile := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   drive1.ID,
		Name:      "secret.txt",
		MimeType:  "text/plain",
		SizeBytes: int64(len(secretData)),
		ObjectID:  savedObj.ObjectID,
		SHA256:    savedObj.SHA256,
		CreatedBy: drive1.OwnerUserID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := panelStore.CreateFile(ctx, adminFile); err != nil {
		t.Fatalf("建立管理員檔案紀錄失敗: %v", err)
	}

	// 建立一般使用者 bob 與其硬碟（位於同一節點）
	bobHash, _ := security.HashPassword("BobPass123!")
	bobUser := &domain.User{
		ID: uuid.NewString(), Username: "bob", Email: "bob@example.com",
		PasswordHash: bobHash, Role: domain.RoleUser, PlanID: "plan-free",
		StorageLimitGB: 5, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	bobDrive := &domain.Drive{
		ID: uuid.NewString(), OwnerUserID: bobUser.ID, NodeID: localNode.ID,
		Name: "Bob 硬碟", QuotaBytes: 5 << 30, CreatedAt: now, UpdatedAt: now,
	}
	if err := panelStore.Provision(ctx, bobUser, bobDrive); err != nil {
		t.Fatalf("建立 Bob 帳號失敗: %v", err)
	}
	bobLogin := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/login", "", "", map[string]any{
		"identifier": "bob", "password": "BobPass123!",
	})
	bobCookie, bobCSRF := extractAuthCookies(bobLogin)
	bobLogin.Body.Close()

	sum := sha256.Sum256(secretData)
	bobInstant := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/uploads", bobCookie, bobCSRF, map[string]any{
		"drive_id":    bobDrive.ID,
		"file_name":   "stolen.txt",
		"total_bytes": len(secretData),
		"sha256":      hex.EncodeToString(sum[:]),
	})
	var bobInstantBody struct {
		Instant bool `json:"instant"`
	}
	_ = json.NewDecoder(bobInstant.Body).Decode(&bobInstantBody)
	bobInstant.Body.Close()
	if bobInstantBody.Instant {
		t.Fatal("安全漏洞：跨使用者不應透過 SHA-256 秒傳取得其他使用者的檔案")
	}

	// 3. 測試垃圾桶背景過期清理檢查 OtherReferences（保留仍被其他檔案引用的實體物件）
	copyFile := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   drive1.ID,
		Name:      "secret-copy.txt",
		MimeType:  "text/plain",
		SizeBytes: int64(len(secretData)),
		ObjectID:  savedObj.ObjectID,
		SHA256:    savedObj.SHA256,
		CreatedBy: drive1.OwnerUserID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := panelStore.CreateFile(ctx, copyFile); err != nil {
		t.Fatalf("建立複本檔案失敗: %v", err)
	}
	if err := panelStore.TrashFile(ctx, copyFile.ID, true); err != nil {
		t.Fatalf("移至垃圾桶失敗: %v", err)
	}
	// 讓 trash_retention_days 判斷過期（使用未來的清理時間）
	sched := scheduler.NewRunner(panelStore, nodeMgr, signer, autoSvc, logger)
	// 直接透過 VerifyObject 確認實體檔案存在
	if err := localSvc.VerifyObject(ctx, savedObj.ObjectID); err != nil {
		t.Fatalf("清理前實體物件應存在: %v", err)
	}
	_ = sched.CleanupExpiredTrash(ctx, time.Second)
	// 確認即使 copyFile 被清理，因 adminFile 仍引用同一 ObjectID，實體檔案不得被刪除
	if err := localSvc.VerifyObject(ctx, savedObj.ObjectID); err != nil {
		t.Fatalf("仍有其他檔案引用時，實體物件不得被刪除: %v", err)
	}

	// 4. 測試 2FA 備用救援碼重新產生必須驗證密碼與 TOTP
	totpSetup := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/totp/setup", bobCookie, bobCSRF, nil)
	var totpData struct {
		Secret string `json:"secret"`
	}
	_ = json.NewDecoder(totpSetup.Body).Decode(&totpData)
	totpSetup.Body.Close()
	code, _ := security.GenerateTOTPAt(totpData.Secret, time.Now())
	totpEnable := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/totp/enable", bobCookie, bobCSRF, map[string]any{"code": code})
	if totpEnable.StatusCode != http.StatusOK {
		t.Fatalf("啟用 2FA 失敗: %d", totpEnable.StatusCode)
	}
	totpEnable.Body.Close()

	// 未提供密碼與驗證碼應拒絕（400）
	regenNoAuth := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/totp/recovery-codes/regenerate", bobCookie, bobCSRF, map[string]any{})
	regenNoAuth.Body.Close()
	if regenNoAuth.StatusCode != http.StatusBadRequest {
		t.Fatalf("未提供密碼與 TOTP 重產救援碼應回傳 400，實際: %d", regenNoAuth.StatusCode)
	}
	// 提供正確密碼與 TOTP 應成功（200）
	code2, _ := security.GenerateTOTPAt(totpData.Secret, time.Now())
	regenOK := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/totp/recovery-codes/regenerate", bobCookie, bobCSRF, map[string]any{
		"password": "BobPass123!",
		"code":     code2,
	})
	regenOK.Body.Close()
	if regenOK.StatusCode != http.StatusOK {
		t.Fatalf("驗證密碼與 TOTP 後重產救援碼應回傳 200，實際: %d", regenOK.StatusCode)
	}

	// 5. 測試邀請碼併發註冊（max_uses=1，5 併發僅能成功 1 次）
	saveFeat := mustJSONReq(t, client, http.MethodPut, srv.URL+"/api/v1/admin/features", adminCookie, adminCSRF, map[string]any{
		"features": map[string]any{
			"registration": map[string]any{
				"enabled":           true,
				"require_invite":    true,
				"default_plan_id":   "plan-free",
				"auto_create_drive": true,
			},
		},
	})
	saveFeat.Body.Close()
	invCreate := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/admin/invites", adminCookie, adminCSRF, map[string]any{
		"code":     "RACE-ONE",
		"max_uses": 1,
	})
	invCreate.Body.Close()

	var wg sync.WaitGroup
	var successCount atomic.Int32
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			resp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/register", "", "", map[string]any{
				"username":    "raceuser" + string(rune('a'+idx)),
				"email":       "race" + string(rune('a'+idx)) + "@example.com",
				"password":    "RacePass123!",
				"invite_code": "RACE-ONE",
			})
			resp.Body.Close()
			if resp.StatusCode == http.StatusCreated {
				successCount.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if successCount.Load() != 1 {
		t.Fatalf("單次邀請碼併發註冊應僅成功 1 次，實際成功 %d 次", successCount.Load())
	}

	// 6. 測試停權帳號登入：密碼錯誤時不得洩漏停權狀態（回傳 401），密碼正確時回傳 403
	bobUser.IsActive = false
	if err := panelStore.UpdateUserFull(ctx, bobUser); err != nil {
		t.Fatalf("停權使用者失敗: %v", err)
	}
	wrongPw := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/login", "", "", map[string]any{
		"identifier": "bob", "password": "WrongPassword!",
	})
	wrongPw.Body.Close()
	if wrongPw.StatusCode != http.StatusUnauthorized {
		t.Fatalf("停權帳號密碼錯誤應回傳 401 避免枚舉，實際: %d", wrongPw.StatusCode)
	}
	rightPw := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/login", "", "", map[string]any{
		"identifier": "bob", "password": "BobPass123!",
	})
	rightPw.Body.Close()
	if rightPw.StatusCode != http.StatusForbidden {
		t.Fatalf("停權帳號密碼正確應回傳 403，實際: %d", rightPw.StatusCode)
	}

	// 7. 測試 SSRF 強化檢查（CGNAT / 0.0.0.0/8 / 保留網段 / userinfo URL）
	for _, blocked := range []string{"100.64.0.1", "0.0.0.1", "198.18.0.1", "240.0.0.1"} {
		if !security.IsPrivateOrReservedIP(net.ParseIP(blocked)) {
			t.Fatalf("IP %s 應被 SSRF 防護封鎖", blocked)
		}
	}
	if _, err := remotedl.ValidateTargetURL("https://user:pass@example.com/file.bin", features.RemoteDownloadSettings{BlockPrivateIP: true}); err == nil {
		t.Fatal("含嵌入式帳密的 URL 應被離線下載拒絕")
	}
}
