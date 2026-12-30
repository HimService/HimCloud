package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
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
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestSecurityAuditV2Remediations(t *testing.T) {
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

	signingSecret := "security-audit-v2-remediation-secret-987654"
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
	localSvc := nodesvc.New("", "Local-SecV2", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local-SecV2", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	srv := httptest.NewServer(panelSrv.Router())
	defer srv.Close()

	// 不自動跟隨重導向的 HTTP Client，便於驗證 OIDC Redirect 與 Cookie
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 初始化管理員
	initResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/setup/initialize", "", "", map[string]any{
		"site_name": "MyCloud SecV2",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass123!",
	})
	if initResp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: %d", initResp.StatusCode)
	}
	adminCookie, adminCSRF := extractAuthCookies(initResp)
	initResp.Body.Close()

	// 建立兩名一般使用者 alice 與 bob
	createUser := func(username, email string) (string, string, string) {
		resp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/admin/users", adminCookie, adminCSRF, map[string]any{
			"username":         username,
			"email":            email,
			"password":         "UserPass123!",
			"plan_id":          "plan-free",
			"storage_limit_gb": 1,
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("建立使用者 %s 失敗: %d", username, resp.StatusCode)
		}
		var out struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()

		loginResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/login", "", "", map[string]any{
			"identifier": username,
			"password":   "UserPass123!",
		})
		if loginResp.StatusCode != http.StatusOK {
			t.Fatalf("登入 %s 失敗: %d", username, loginResp.StatusCode)
		}
		c, csrf := extractAuthCookies(loginResp)
		loginResp.Body.Close()
		return out.User.ID, c, csrf
	}

	aliceID, aliceCookie, aliceCSRF := createUser("alice", "alice@example.com")
	bobID, bobCookie, bobCSRF := createUser("bob", "bob@example.com")

	// 為 alice 建立兩顆硬碟（driveA 配額 1 MiB、driveB 配額 100 bytes 測試 S3 Multipart 配額阻擋）
	now := time.Now().UTC()
	aliceDriveA := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: aliceID,
		NodeID:      localNode.ID,
		Name:        "Alice-A",
		QuotaBytes:  1 << 20,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	aliceDriveB := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: aliceID,
		NodeID:      localNode.ID,
		Name:        "Alice-B-Tiny",
		QuotaBytes:  32,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	bobDrive := &domain.Drive{
		ID:          uuid.NewString(),
		OwnerUserID: bobID,
		NodeID:      localNode.ID,
		Name:        "Bob-Drive",
		QuotaBytes:  1 << 20,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	for _, d := range []*domain.Drive{aliceDriveA, aliceDriveB, bobDrive} {
		if err := panelStore.CreateDrive(ctx, d); err != nil {
			t.Fatalf("建立硬碟失敗: %v", err)
		}
	}

	// 建立 alice 的私人檔案並寫入 FTS 索引
	aliceFile := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   aliceDriveA.ID,
		Name:      "secret-notes.txt",
		MimeType:  "text/plain",
		SizeBytes: 12,
		ObjectID:  uuid.NewString(),
		CreatedBy: aliceID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := panelStore.CreateFile(ctx, aliceFile); err != nil {
		t.Fatalf("建立測試檔案失敗: %v", err)
	}
	aliceFileB := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   aliceDriveB.ID,
		Name:      "other-drive-secret.txt",
		MimeType:  "text/plain",
		SizeBytes: 12,
		ObjectID:  uuid.NewString(),
		CreatedBy: aliceID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := panelStore.CreateFile(ctx, aliceFileB); err != nil {
		t.Fatalf("建立測試檔案 B 失敗: %v", err)
	}
	_ = panelStore.IndexFileText(ctx, aliceFile.ID, aliceDriveA.ID, aliceFile.Name, "topsecretkeyword alpha")
	_ = panelStore.IndexFileText(ctx, aliceFileB.ID, aliceDriveB.ID, aliceFileB.Name, "topsecretkeyword beta")

	// 1. 驗證檔案標籤 IDOR 修復：bob 不得讀取或新增 alice 檔案的標籤
	t.Run("FileTags_IDOR_Blocked", func(t *testing.T) {
		// alice 自己可以新增標籤
		addSelf := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/files/"+aliceFile.ID+"/tags", aliceCookie, aliceCSRF, map[string]any{
			"tag": "confidential",
		})
		addSelf.Body.Close()
		if addSelf.StatusCode != http.StatusCreated {
			t.Fatalf("擁有者應可新增標籤，實際: %d", addSelf.StatusCode)
		}

		// bob 嘗試讀取 alice 檔案標籤 -> 403
		bobList := mustJSONReq(t, client, http.MethodGet, srv.URL+"/api/v1/files/"+aliceFile.ID+"/tags", bobCookie, bobCSRF, nil)
		bobList.Body.Close()
		if bobList.StatusCode != http.StatusForbidden {
			t.Fatalf("非授權使用者讀取他人檔案標籤應回傳 403，實際: %d", bobList.StatusCode)
		}

		// bob 嘗試對 alice 檔案新增標籤 -> 403
		bobAdd := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/files/"+aliceFile.ID+"/tags", bobCookie, bobCSRF, map[string]any{
			"tag": "pwned",
		})
		bobAdd.Body.Close()
		if bobAdd.StatusCode != http.StatusForbidden {
			t.Fatalf("非授權使用者對他人檔案新增標籤應回傳 403，實際: %d", bobAdd.StatusCode)
		}
	})

	// 2. 驗證硬碟受限 API Key 不得透過批次離線下載或 FTS 越權存取其他硬碟
	t.Run("DriveScopedAPIKey_BatchRemoteDL_And_FTS_Blocked", func(t *testing.T) {
		rawKey := "mc_test_scoped_key_" + uuid.NewString()
		if err := panelStore.CreateAPIKey(ctx, &domain.APIKey{
			ID:        uuid.NewString(),
			UserID:    aliceID,
			Name:      "scoped-drive-a",
			Prefix:    rawKey[:10],
			KeyHash:   security.SHA256Hex(rawKey),
			Scopes:    []string{"read", "write", "sync", "s3"},
			DriveID:   aliceDriveA.ID,
			CreatedAt: now,
		}); err != nil {
			t.Fatalf("建立 API Key 失敗: %v", err)
		}

		// 嘗試以僅限 driveA 的 API Key 提交批次離線下載至 driveB -> 403
		body, _ := json.Marshal(map[string]any{
			"drive_id": aliceDriveB.ID,
			"urls":     []string{"https://example.com/file.bin"},
		})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/remote-downloads/batch", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+rawKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("批次離線下載請求失敗: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("硬碟受限 API Key 寫入非授權硬碟應回傳 403，實際: %d", resp.StatusCode)
		}

		// 嘗試以僅限 driveA 的 API Key 執行 FTS 檢索 -> 不可洩漏 driveB 的結果
		ftsReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/files/fts?q=topsecretkeyword", nil)
		ftsReq.Header.Set("Authorization", "Bearer "+rawKey)
		ftsResp, err := client.Do(ftsReq)
		if err != nil {
			t.Fatalf("FTS 檢索失敗: %v", err)
		}
		var ftsOut struct {
			Hits []domain.FTSSearchHit `json:"hits"`
		}
		_ = json.NewDecoder(ftsResp.Body).Decode(&ftsOut)
		ftsResp.Body.Close()
		for _, h := range ftsOut.Hits {
			if h.DriveID != aliceDriveA.ID {
				t.Fatalf("硬碟受限 API Key 的 FTS 搜尋結果不應洩漏其他硬碟 (%s)", h.DriveID)
			}
		}
	})

	// 3. 驗證 S3 Multipart Upload 配額檢查與跨帳號中止阻擋
	t.Run("S3Multipart_Quota_And_CrossUserAbort_Blocked", func(t *testing.T) {
		featMgr := features.NewManager(panelStore)
		fCfg := featMgr.Get(ctx)
		fCfg.Security.S3Enabled = true
		fCfg.Security.S3SigV4Enabled = true
		if _, err := featMgr.Save(ctx, fCfg, false, false); err != nil {
			t.Fatalf("啟用 S3 SigV4 失敗: %v", err)
		}
		// 透過管理員 API 同步更新 Server 內部 featMgr 快取
		saveResp := mustJSONReq(t, client, http.MethodPut, srv.URL+"/api/v1/admin/features", adminCookie, adminCSRF, map[string]any{
			"features": fCfg,
		})
		saveResp.Body.Close()

		aliceKey := "mc_s3_alice_" + uuid.NewString()
		bobKey := "mc_s3_bob_" + uuid.NewString()
		_ = panelStore.CreateAPIKey(ctx, &domain.APIKey{
			ID: uuid.NewString(), UserID: aliceID, Name: "s3-alice", Prefix: aliceKey[:10],
			KeyHash: security.SHA256Hex(aliceKey), Scopes: []string{"s3"}, CreatedAt: now,
		})
		_ = panelStore.CreateAPIKey(ctx, &domain.APIKey{
			ID: uuid.NewString(), UserID: bobID, Name: "s3-bob", Prefix: bobKey[:10],
			KeyHash: security.SHA256Hex(bobKey), Scopes: []string{"s3"}, CreatedAt: now,
		})

		// Alice 在容量僅 32 bytes 的 driveB 發起 Multipart Upload
		initReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/s3/"+aliceDriveB.ID+"/big.bin?uploads", nil)
		initReq.Header.Set("Authorization", "Bearer "+aliceKey)
		initRes, err := client.Do(initReq)
		if err != nil || initRes.StatusCode != http.StatusOK {
			t.Fatalf("發起 Multipart 失敗: err=%v status=%d", err, initRes.StatusCode)
		}
		rawInit, _ := io.ReadAll(initRes.Body)
		initRes.Body.Close()
		startIdx := strings.Index(string(rawInit), "<UploadId>") + len("<UploadId>")
		endIdx := strings.Index(string(rawInit), "</UploadId>")
		uploadID := string(rawInit)[startIdx:endIdx]

		// Bob 嘗試中止 Alice 的 Multipart Upload -> 應回傳 404（不得刪除他人工作）
		bobAbort, _ := http.NewRequest(http.MethodDelete, srv.URL+"/s3/"+bobDrive.ID+"/big.bin?uploadId="+url.QueryEscape(uploadID), nil)
		bobAbort.Header.Set("Authorization", "Bearer "+bobKey)
		bobAbortRes, err := client.Do(bobAbort)
		if err != nil {
			t.Fatalf("Bob Abort 請求失敗: %v", err)
		}
		bobAbortRes.Body.Close()
		if bobAbortRes.StatusCode != http.StatusNotFound {
			t.Fatalf("跨帳號中止 Multipart Upload 應回傳 404，實際: %d", bobAbortRes.StatusCode)
		}

		// Alice 上傳 64 bytes（超過 driveB 32 bytes 配額）並嘗試合併 -> 應被配額攔截 (507)
		partReq, _ := http.NewRequest(http.MethodPut, srv.URL+"/s3/"+aliceDriveB.ID+"/big.bin?partNumber=1&uploadId="+url.QueryEscape(uploadID), bytes.NewReader(bytes.Repeat([]byte("A"), 64)))
		partReq.Header.Set("Authorization", "Bearer "+aliceKey)
		partRes, err := client.Do(partReq)
		if err != nil || partRes.StatusCode != http.StatusOK {
			t.Fatalf("上傳分段失敗: err=%v status=%d", err, partRes.StatusCode)
		}
		partRes.Body.Close()

		compReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/s3/"+aliceDriveB.ID+"/big.bin?uploadId="+url.QueryEscape(uploadID), nil)
		compReq.Header.Set("Authorization", "Bearer "+aliceKey)
		compRes, err := client.Do(compReq)
		if err != nil {
			t.Fatalf("合併請求失敗: %v", err)
		}
		compRes.Body.Close()
		if compRes.StatusCode != http.StatusInsufficientStorage {
			t.Fatalf("超過硬碟配額的 Multipart Complete 應回傳 507，實際: %d", compRes.StatusCode)
		}
	})

	// 4. 驗證 OIDC Host Header 注入防護與 Login CSRF Cookie 防護
	t.Run("OIDC_HostInjection_And_LoginCSRF_Blocked", func(t *testing.T) {
		var oidcSrv *httptest.Server
		oidcSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/.well-known/openid-configuration" {
				_ = json.NewEncoder(w).Encode(auth.OIDCDiscovery{
					Issuer:                oidcSrv.URL,
					AuthorizationEndpoint: oidcSrv.URL + "/authorize",
					TokenEndpoint:         oidcSrv.URL + "/token",
					UserinfoEndpoint:      oidcSrv.URL + "/userinfo",
				})
				return
			}
			http.NotFound(w, r)
		}))
		defer oidcSrv.Close()

		fCfg := features.DefaultSettings()
		fCfg.Auth.OIDCEnabled = true
		fCfg.Auth.OIDCIssuerURL = oidcSrv.URL
		fCfg.Auth.OIDCClientID = "mycloud-test"
		saveResp := mustJSONReq(t, client, http.MethodPut, srv.URL+"/api/v1/admin/features", adminCookie, adminCSRF, map[string]any{
			"features": fCfg,
		})
		saveResp.Body.Close()

		// 帶入惡意 Host 與 X-Forwarded-Proto，驗證 redirect_uri 仍鎖定在 cfg.App.PublicURL
		oidcReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/auth/oidc/login", nil)
		oidcReq.Host = "evil.attacker.test"
		oidcReq.Header.Set("X-Forwarded-Proto", "http")
		oidcResp, err := client.Do(oidcReq)
		if err != nil {
			t.Fatalf("OIDC Login 失敗: %v", err)
		}
		oidcResp.Body.Close()
		if oidcResp.StatusCode != http.StatusFound {
			t.Fatalf("OIDC Login 應回傳 302，實際: %d", oidcResp.StatusCode)
		}
		loc := oidcResp.Header.Get("Location")
		parsedLoc, _ := url.Parse(loc)
		gotRedirectURI := parsedLoc.Query().Get("redirect_uri")
		if gotRedirectURI != "https://panel.example.com/api/v1/auth/oidc/callback" {
			t.Fatalf("OIDC redirect_uri 不可信任請求 Host，預期 https://panel.example.com/api/v1/auth/oidc/callback，實際: %q", gotRedirectURI)
		}
		gotState := parsedLoc.Query().Get("state")

		// 缺少 mycloud_oidc_state Cookie 直接存取 Callback（模擬 Login CSRF）-> 401
		cbResp, err := client.Get(srv.URL + "/api/v1/auth/oidc/callback?state=" + url.QueryEscape(gotState) + "&code=fake-code")
		if err != nil {
			t.Fatalf("OIDC Callback 失敗: %v", err)
		}
		cbResp.Body.Close()
		if cbResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("缺少 State Cookie 的 OIDC Callback 應回傳 401，實際: %d", cbResp.StatusCode)
		}
	})

	// 5. 驗證 Passkey 註冊挑戰強制要求登入且驗證 clientDataJSON
	t.Run("Passkey_Auth_And_ClientDataJSON_Verified", func(t *testing.T) {
		fCfg := features.DefaultSettings()
		fCfg.Auth.PasskeyEnabled = true
		fCfg.Auth.PasskeyRPID = "panel.example.com"
		fCfg.Auth.PasskeyRPOrigin = "https://panel.example.com"
		saveResp := mustJSONReq(t, client, http.MethodPut, srv.URL+"/api/v1/admin/features", adminCookie, adminCSRF, map[string]any{
			"features": fCfg,
		})
		saveResp.Body.Close()

		// 未登入請求 register 挑戰 -> 401
		anonCh := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/passkey/challenge?purpose=register", "", "", nil)
		anonCh.Body.Close()
		if anonCh.StatusCode != http.StatusUnauthorized {
			t.Fatalf("未登入要求 Passkey 註冊挑戰應回傳 401，實際: %d", anonCh.StatusCode)
		}

		// 已登入請求 register 挑戰
		chResp := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/passkey/challenge?purpose=register", aliceCookie, aliceCSRF, nil)
		var chOut struct {
			Challenge string `json:"challenge"`
		}
		_ = json.NewDecoder(chResp.Body).Decode(&chOut)
		chResp.Body.Close()
		if chResp.StatusCode != http.StatusOK || chOut.Challenge == "" {
			t.Fatalf("已登入取得 Passkey 註冊挑戰失敗: %d", chResp.StatusCode)
		}

		// 錯誤 Origin 的 clientDataJSON -> 400
		badCD, _ := json.Marshal(map[string]any{
			"type":      "webauthn.create",
			"challenge": chOut.Challenge,
			"origin":    "https://evil.example.com",
		})
		regBad := mustJSONReq(t, client, http.MethodPost, srv.URL+"/api/v1/auth/passkey/register", aliceCookie, aliceCSRF, map[string]any{
			"challenge":        chOut.Challenge,
			"credential_id":    "cred-1",
			"public_key_b64":   "cHVibGljLWtleQ==",
			"client_data_json": base64.RawURLEncoding.EncodeToString(badCD),
		})
		regBad.Body.Close()
		if regBad.StatusCode != http.StatusBadRequest {
			t.Fatalf("Origin 不符的 Passkey 註冊應回傳 400，實際: %d", regBad.StatusCode)
		}
	})

	// 6. 驗證管理設定變更外部端點 URL 時自動清除舊密鑰 & 拒絕非法 FFmpegPath
	t.Run("Features_SecretClearedOnHostChange_And_FFmpegAllowlist", func(t *testing.T) {
		mgr := features.NewManager(panelStore)
		s1 := features.DefaultSettings()
		s1.SMTP.Enabled = true
		s1.SMTP.Host = "smtp.legit.example"
		s1.SMTP.From = "noreply@legit.example"
		s1.SMTP.Password = "super-secret-smtp-pass"
		if _, err := mgr.Save(ctx, s1, false, false); err != nil {
			t.Fatalf("儲存初始 SMTP 設定失敗: %v", err)
		}

		// 變更 SMTP Host 且不提供新密碼 -> 舊密碼應被清空，不得外洩至新主機
		s2 := mgr.Get(ctx).Masked()
		s2.SMTP.Host = "smtp.attacker.example"
		saved2, err := mgr.Save(ctx, s2, false, false)
		if err != nil {
			t.Fatalf("更新 SMTP Host 失敗: %v", err)
		}
		if saved2.SMTP.Password != "" {
			t.Fatal("變更 SMTP Host 且未提供新密碼時，必須清除舊密碼以防憑證外洩")
		}

		// 非法 FFmpegPath -> 應拒絕
		s3 := features.DefaultSettings()
		s3.Media.FFmpegPath = "/bin/sh"
		if _, err := mgr.Save(ctx, s3, false, false); err == nil {
			t.Fatal("非法 FFmpeg 路徑（/bin/sh）應被拒絕")
		}
	})
}

func TestAtRestEncryptorV2PreventsReorderAndTruncation(t *testing.T) {
	enc := storage.NewAtRestEncryptor("node-master-secret-for-test-1234", true)
	// 建立大於 2 個分塊（150 KiB）的明文
	plain := bytes.Repeat([]byte("MyCloud-AtRest-Security-Test-"), 5500)

	var cipherBuf bytes.Buffer
	if _, err := enc.EncryptStream(&cipherBuf, bytes.NewReader(plain)); err != nil {
		t.Fatalf("加密失敗: %v", err)
	}
	cipherBytes := cipherBuf.Bytes()
	if !bytes.HasPrefix(cipherBytes, []byte("MYC2")) {
		t.Fatalf("新版靜態加密應輸出 MYC2 標頭，實際前 4 bytes: %q", cipherBytes[:4])
	}

	// 正常解密應還原完全一致的明文
	var decrypted bytes.Buffer
	if _, err := enc.DecryptStream(&decrypted, bytes.NewReader(cipherBytes)); err != nil {
		t.Fatalf("正常解密失敗: %v", err)
	}
	if !bytes.Equal(decrypted.Bytes(), plain) {
		t.Fatal("解密結果與原始明文不符")
	}

	// 解析前兩個加密分塊以便測試「截斷」與「重排」攻擊
	offset := 4
	readChunkSlice := func() []byte {
		start := offset
		offset += 12 // nonce
		ctLen := int(binary.BigEndian.Uint32(cipherBytes[offset : offset+4]))
		offset += 4 + ctLen
		return cipherBytes[start:offset]
	}
	chunk0 := readChunkSlice()
	chunk1 := readChunkSlice()
	rest := cipherBytes[offset:]

	// 測試 1：截斷最後一塊（僅保留 header + chunk0）-> 應失敗（缺少 isFinal 結尾驗證）
	truncated := append(append([]byte{}, cipherBytes[:4]...), chunk0...)
	var outTrunc bytes.Buffer
	if _, err := enc.DecryptStream(&outTrunc, bytes.NewReader(truncated)); err == nil {
		t.Fatal("截斷的 MYC2 密文應驗證失敗，不可靜默通過")
	}

	// 測試 2：交換 chunk0 與 chunk1 順序 -> 應失敗（AAD 分塊序號不符）
	reordered := make([]byte, 0, len(cipherBytes))
	reordered = append(reordered, cipherBytes[:4]...)
	reordered = append(reordered, chunk1...)
	reordered = append(reordered, chunk0...)
	reordered = append(reordered, rest...)
	var outReorder bytes.Buffer
	if _, err := enc.DecryptStream(&outReorder, bytes.NewReader(reordered)); err == nil {
		t.Fatal("重排分塊順序的 MYC2 密文應驗證失敗，不可通過 GCM 驗證")
	}
}
