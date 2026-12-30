package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestV170FeaturesEndToEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dir := t.TempDir()
	logger := logging.New("error", "text")
	cfg := config.Default()
	cfg.App.Mode = config.ModeAllInOne
	cfg.App.DataDir = dir
	cfg.Database.PanelDBPath = filepath.Join(dir, "panel.db")
	cfg.Security.CookieSecure = false

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signingSecret := "test-signing-secret-v170-1234567890"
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
		t.Fatalf("建立儲存失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local-TW", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local-TW", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	srv := httptest.NewServer(panelSrv.Router())
	defer srv.Close()

	client := srv.Client()

	// 1. 初始化首位管理員
	initResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/setup/initialize", "", "", map[string]any{
		"site_name": "MyCloud Test",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass123!",
	})
	if initResp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: %d", initResp.StatusCode)
	}
	adminCookie, adminCSRF := extractAuthCookies(initResp)
	initResp.Body.Close()

	// 2. 預設未開放自助註冊 → /api/v1/auth/register 應回傳 403
	regBlocked := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/register", "", "", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "Password123!",
	})
	if regBlocked.StatusCode != http.StatusForbidden {
		t.Fatalf("預設未開放註冊應回傳 403，實際 %d", regBlocked.StatusCode)
	}
	regBlocked.Body.Close()

	// 3. 管理員於功能開關中心開啟自助註冊（強制邀請碼）、離線下載、秒傳與 Prometheus /metrics
	saveResp := mustJSONReq(t, client, http.MethodPut, srv.URL+"/api/v1/admin/features", adminCookie, adminCSRF, map[string]any{
		"features": map[string]any{
			"registration": map[string]any{
				"enabled":           true,
				"require_invite":    true,
				"default_plan_id":   "plan-free",
				"auto_create_drive": true,
			},
			"remote_download": map[string]any{
				"enabled":                 true,
				"max_file_size_mb":        100,
				"max_concurrent_per_user": 2,
				"timeout_seconds":         120,
				"block_private_ip":        true,
			},
			"security": map[string]any{
				"instant_upload_enabled": true,
				"webdav_enabled":         true,
				"s3_enabled":             true,
			},
			"metrics": map[string]any{
				"enabled":      true,
				"bearer_token": "prom-secret-123",
			},
		},
	})
	if saveResp.StatusCode != http.StatusOK {
		t.Fatalf("儲存功能開關失敗: %d", saveResp.StatusCode)
	}
	saveResp.Body.Close()

	// 4. 管理員簽發邀請碼
	invResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/admin/invites", adminCookie, adminCSRF, map[string]any{
		"code":     "VIP2026",
		"max_uses": 1,
	})
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("簽發邀請碼失敗: %d", invResp.StatusCode)
	}
	invResp.Body.Close()

	// 5. 訪客使用邀請碼自助註冊成功
	regOK := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/register", "", "", map[string]any{
		"username":    "alice",
		"email":       "alice@example.com",
		"password":    "Password123!",
		"invite_code": "VIP2026",
	})
	if regOK.StatusCode != http.StatusCreated {
		t.Fatalf("邀請碼註冊應成功，實際 %d", regOK.StatusCode)
	}
	aliceCookie, aliceCSRF := extractAuthCookies(regOK)
	regOK.Body.Close()

	// 取得 alice 的硬碟 ID
	drivesResp := mustJSONReq(t, client, http.MethodGet, srv.URL+"/api/v1/drives", aliceCookie, aliceCSRF, nil)
	var drivesBody struct {
		Drives []struct {
			ID string `json:"id"`
		} `json:"drives"`
	}
	_ = json.NewDecoder(drivesResp.Body).Decode(&drivesBody)
	drivesResp.Body.Close()
	if len(drivesBody.Drives) == 0 {
		t.Fatal("自助註冊後應自動建立預設硬碟")
	}
	driveID := drivesBody.Drives[0].ID

	// 6. 建立僅具備 webdav 權限的 API Key，驗證其可執行 WebDAV PUT/MOVE/COPY 但無法寫入一般 REST API
	keyResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/api-keys", aliceCookie, aliceCSRF, map[string]any{
		"name":   "webdav-only",
		"scopes": []string{"webdav"},
	})
	if keyResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立 API Key 失敗: %d", keyResp.StatusCode)
	}
	var keyBody struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.NewDecoder(keyResp.Body).Decode(&keyBody)
	keyResp.Body.Close()

	// 驗證此 webdav-only 金鑰不能呼叫 POST /api/v1/folders
	forbidReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/folders", strings.NewReader(`{"drive_id":"`+driveID+`","name":"nope"}`))
	forbidReq.Header.Set("Authorization", "Bearer "+keyBody.RawKey)
	forbidReq.Header.Set("Content-Type", "application/json")
	forbidResp, err := client.Do(forbidReq)
	if err != nil {
		t.Fatalf("請求失敗: %v", err)
	}
	forbidResp.Body.Close()
	if forbidResp.StatusCode != http.StatusForbidden {
		t.Fatalf("僅限 webdav 的 API Key 不應允許呼叫 REST 寫入 API，預期 403 實際 %d", forbidResp.StatusCode)
	}

	// 7. WebDAV PUT 上傳檔案 → MOVE 更名 → COPY 複製
	payload := []byte("hello mycloud v1.7 webdav & dedup!")
	putReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/webdav/"+driveID+"/hello.txt", bytes.NewReader(payload))
	putReq.SetBasicAuth("alice", keyBody.RawKey)
	putResp, err := client.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusCreated {
		t.Fatalf("WebDAV PUT 應回傳 201，實際 err=%v status=%v", err, putResp)
	}
	putResp.Body.Close()

	moveReq, _ := http.NewRequest("MOVE", srv.URL+"/webdav/"+driveID+"/hello.txt", nil)
	moveReq.SetBasicAuth("alice", keyBody.RawKey)
	moveReq.Header.Set("Destination", srv.URL+"/webdav/"+driveID+"/renamed.txt")
	moveResp, err := client.Do(moveReq)
	if err != nil || (moveResp.StatusCode != http.StatusCreated && moveResp.StatusCode != http.StatusNoContent) {
		t.Fatalf("WebDAV MOVE 失敗: err=%v status=%v", err, moveResp)
	}
	moveResp.Body.Close()

	copyReq, _ := http.NewRequest("COPY", srv.URL+"/webdav/"+driveID+"/renamed.txt", nil)
	copyReq.SetBasicAuth("alice", keyBody.RawKey)
	copyReq.Header.Set("Destination", srv.URL+"/webdav/"+driveID+"/copied.txt")
	copyResp, err := client.Do(copyReq)
	if err != nil || copyResp.StatusCode != http.StatusCreated {
		t.Fatalf("WebDAV COPY 失敗: err=%v status=%v", err, copyResp)
	}
	copyResp.Body.Close()

	// 8. 同節點 SHA-256 秒傳去重測試
	sum := sha256.Sum256(payload)
	instantResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/uploads", aliceCookie, aliceCSRF, map[string]any{
		"drive_id":    driveID,
		"file_name":   "instant-copy.txt",
		"total_bytes": len(payload),
		"sha256":      hex.EncodeToString(sum[:]),
	})
	if instantResp.StatusCode != http.StatusCreated {
		t.Fatalf("秒傳應回傳 201，實際 %d", instantResp.StatusCode)
	}
	var instantBody struct {
		Instant bool `json:"instant"`
	}
	_ = json.NewDecoder(instantResp.Body).Decode(&instantBody)
	instantResp.Body.Close()
	if !instantBody.Instant {
		t.Fatal("預期觸發 instant=true 秒傳去重")
	}

	// 9. 驗證 Prometheus /metrics 端點輸出與 Token 認證
	mReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/metrics", nil)
	mReq.Header.Set("Authorization", "Bearer prom-secret-123")
	mResp, err := client.Do(mReq)
	if err != nil || mResp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics 驗證失敗: err=%v status=%v", err, mResp)
	}
	var mBuf bytes.Buffer
	_, _ = mBuf.ReadFrom(mResp.Body)
	mResp.Body.Close()
	if !strings.Contains(mBuf.String(), "mycloud_instant_uploads_total 1") {
		t.Fatalf("/metrics 應包含秒傳計數，實際:\n%s", mBuf.String())
	}
}

func mustJSONReq(t *testing.T, client *http.Client, method, url, cookie, csrf string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("編碼 JSON 失敗: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("建立請求失敗: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("執行請求 %s %s 失敗: %v", method, url, err)
	}
	return resp
}

func extractAuthCookies(resp *http.Response) (cookieHeader, csrf string) {
	var parts []string
	for _, c := range resp.Cookies() {
		parts = append(parts, c.Name+"="+c.Value)
		if c.Name == "mycloud_csrf" {
			csrf = c.Value
		}
	}
	return strings.Join(parts, "; "), csrf
}
