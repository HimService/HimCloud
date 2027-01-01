package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/events"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func setupTestPanelServer(t *testing.T) (*Server, http.Handler, string, string) {
	t.Helper()
	ctx := context.Background()
	tmpDir := t.TempDir()

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Security.SigningSecret = "test-signing-secret-32-bytes-long!!"

	store, err := sqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟測試 SQLite 失敗: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authSvc := auth.NewService(store, cfg)
	broker := events.NewBroker()
	nodeMgr := nodes.NewManager(store, broker, cfg.Security.SigningSecret, logger)
	signer, err := security.NewTokenSigner(cfg.Security.SigningSecret)
	if err != nil {
		t.Fatalf("建立 TokenSigner 失敗: %v", err)
	}
	autoSvc := automation.NewService(store, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	srv := NewServer(cfg, store, authSvc, nodeMgr, broker, signer, autoSvc, nil, nil, logger)
	router := srv.Router()

	adminUser, err := authSvc.Initialize(ctx, auth.SetupRequest{
		SiteName: "MyCloud Test",
		Username: "admin",
		Email:    "admin@example.com",
		Password: "AdminPassword123!",
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("初始化管理員失敗: %v", err)
	}
	now := time.Now().UTC()
	if err := store.CreateNode(ctx, &domain.Node{
		ID:                "node-local-test",
		Name:              "Local Test Node",
		Region:            "local",
		PublicURL:         "http://127.0.0.1:8080",
		Status:            domain.NodeStatusOnline,
		IsLocal:           true,
		AllowNewDrives:    true,
		StorageLimitBytes: 500 << 30,
		CreatedAt:         now,
		UpdatedAt:         now,
	}); err != nil {
		t.Fatalf("建立測試節點失敗: %v", err)
	}
	sessToken, csrfToken, err := authSvc.IssueSession(ctx, adminUser, "127.0.0.1", "test-agent", "測試登入")
	if err != nil {
		t.Fatalf("簽發測試 Session 失敗: %v", err)
	}
	return srv, router, sessToken, csrfToken
}

func doAdminJSON(t *testing.T, h http.Handler, method, path, sessToken, csrfToken string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化 JSON 失敗: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "127.0.0.1:12345"
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: sessToken})
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, csrfToken)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func doAppAPI(t *testing.T, h http.Handler, method, path, bearer, remoteIP string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, reader)
	if remoteIP == "" {
		remoteIP = "127.0.0.1"
	}
	req.RemoteAddr = remoteIP + ":54321"
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestApplicationAPIFullLifecycle(t *testing.T) {
	_, router, sessToken, csrfToken := setupTestPanelServer(t)

	// 1. 預設狀態為關閉：所有 /api/application/v1/* 應回傳 503
	rec := doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", "mca_dummy", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("預設關閉時應回傳 503，實際 %d: %s", rec.Code, rec.Body.String())
	}

	// 2. 管理員於後台開啟 Application API 模式與公開文件（設限流 10 req/min）
	rec = doAdminJSON(t, router, http.MethodPut, "/api/v1/admin/application-api/settings", sessToken, csrfToken, map[string]any{
		"enabled":               true,
		"public_docs_enabled":   true,
		"rate_limit_per_minute": 10,
		"require_ip_whitelist":  false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("儲存 Application API 設定失敗: %d %s", rec.Code, rec.Body.String())
	}

	// 確認公開功能端點反映開關狀態
	pubRec := httptest.NewRecorder()
	router.ServeHTTP(pubRec, httptest.NewRequest(http.MethodGet, "/api/v1/public/features", nil))
	var pubWrap struct {
		Features map[string]any `json:"features"`
	}
	_ = json.Unmarshal(pubRec.Body.Bytes(), &pubWrap)
	if pubWrap.Features["application_api_enabled"] != true || pubWrap.Features["application_api_public_docs"] != true {
		t.Fatalf("公開功能開關未正確反映 Application API 狀態: %+v", pubWrap.Features)
	}

	// 3. 建立一組應用程式金鑰（僅開放 users:read, plans:read, plans:write）
	rec = doAdminJSON(t, router, http.MethodPost, "/api/v1/admin/application-api/keys", sessToken, csrfToken, map[string]any{
		"name":            "WHMCS Billing",
		"description":     "測試計費系統串接",
		"scopes":          []string{"users:read", "plans:read", "plans:write"},
		"expires_in_days": 30,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("建立應用程式金鑰失敗: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		Key struct {
			ID     string `json:"id"`
			Prefix string `json:"prefix"`
		} `json:"key"`
		RawKey string `json:"raw_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)
	if !strings.HasPrefix(createResp.RawKey, "mca_") {
		t.Fatalf("金鑰前綴應為 mca_，實際: %q", createResp.RawKey)
	}

	// 4. 驗證錯誤前綴（例如個人 mc_ 金鑰）會被拒絕
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", "mc_personal_key", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("非 mca_ 金鑰應回傳 401，實際 %d", rec.Code)
	}

	// 5. 呼叫 /meta 驗證金鑰成功
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("/meta 驗證失敗: %d %s", rec.Code, rec.Body.String())
	}

	// 6. 權限隔離測試：未授權 nodes:read 應回傳 403
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/nodes", createResp.RawKey, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("缺少 nodes:read 應回傳 403，實際 %d: %s", rec.Code, rec.Body.String())
	}

	// 7. 查詢使用者清單與單筆使用者，並透過 Application API 建立新方案
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/users", createResp.RawKey, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("透過 Application API 查詢使用者清單失敗: %d %s", rec.Code, rec.Body.String())
	}
	var usersListResp struct {
		Users []struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"users"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &usersListResp)
	if len(usersListResp.Users) == 0 {
		t.Fatalf("預期至少有一位管理員使用者")
	}

	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/users/"+usersListResp.Users[0].ID, createResp.RawKey, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("查詢單筆使用者失敗: %d %s", rec.Code, rec.Body.String())
	}

	rec = doAppAPI(t, router, http.MethodPost, "/api/application/v1/plans", createResp.RawKey, "", map[string]any{
		"name":             "API 測試方案 200GB",
		"storage_limit_gb": 200,
		"max_file_size_mb": 4096,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("透過 Application API 建立方案失敗: %d %s", rec.Code, rec.Body.String())
	}

	// 8. 暫停金鑰後應立即回傳 403
	rec = doAdminJSON(t, router, http.MethodPatch, "/api/v1/admin/application-api/keys/"+createResp.Key.ID, sessToken, csrfToken, map[string]any{
		"is_active": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("暫停金鑰失敗: %d %s", rec.Code, rec.Body.String())
	}
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("已暫停金鑰應回傳 403，實際 %d", rec.Code)
	}

	// 9. 刪除金鑰後應回傳 401
	rec = doAdminJSON(t, router, http.MethodDelete, "/api/v1/admin/application-api/keys/"+createResp.Key.ID, sessToken, csrfToken, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("撤銷金鑰失敗: %d %s", rec.Code, rec.Body.String())
	}
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("已撤銷金鑰應回傳 401，實際 %d", rec.Code)
	}
}

func TestApplicationAPIIPWhitelistAndRateLimit(t *testing.T) {
	_, router, sessToken, csrfToken := setupTestPanelServer(t)

	// 啟用 API 模式並設定極低限流（2 req/min）與強制 IP 白名單
	rec := doAdminJSON(t, router, http.MethodPut, "/api/v1/admin/application-api/settings", sessToken, csrfToken, map[string]any{
		"enabled":               true,
		"public_docs_enabled":   false,
		"rate_limit_per_minute": 2,
		"require_ip_whitelist":  true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("更新設定失敗: %d %s", rec.Code, rec.Body.String())
	}

	// 未填 IP 白名單建立應被拒絕（400）
	rec = doAdminJSON(t, router, http.MethodPost, "/api/v1/admin/application-api/keys", sessToken, csrfToken, map[string]any{
		"name":   "NoIP",
		"scopes": []string{"overview:read"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("強制白名單時未填 IP 應回傳 400，實際 %d", rec.Code)
	}

	// 建立限定 10.20.0.0/16 的金鑰
	rec = doAdminJSON(t, router, http.MethodPost, "/api/v1/admin/application-api/keys", sessToken, csrfToken, map[string]any{
		"name":        "InternalOps",
		"scopes":      []string{"overview:read"},
		"allowed_ips": []string{"10.20.0.0/16"},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("建立白名單金鑰失敗: %d %s", rec.Code, rec.Body.String())
	}
	var createResp struct {
		RawKey string `json:"raw_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createResp)

	// 非白名單 IP 應回傳 403
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "192.168.1.50", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("非白名單 IP 應回傳 403，實際 %d", rec.Code)
	}

	// 白名單 IP 前兩次應通過，第三次觸發 429 限流
	for i := 1; i <= 2; i++ {
		rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "10.20.5.8", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次白名單請求應成功，實際 %d: %s", i, rec.Code, rec.Body.String())
		}
	}
	rec = doAppAPI(t, router, http.MethodGet, "/api/application/v1/meta", createResp.RawKey, "10.20.5.8", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超過每分鐘 2 次限流應回傳 429，實際 %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("429 回應應包含 Retry-After 標頭")
	}
}
