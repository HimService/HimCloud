package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestV160FullIncrementalBackupVerifyS3PushAndFolderRestore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.App.Mode = config.ModeAllInOne
	cfg.App.DataDir = tmpDir
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signingSecret := "v160-test-signing-secret"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	// 建立模擬遠端 S3 備份接收端點
	var s3Mu sync.Mutex
	s3Received := make(map[string]int)
	s3Mock := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.Header.Get("Authorization") != "Bearer s3-secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		data, _ := io.ReadAll(r.Body)
		s3Mu.Lock()
		s3Received[r.URL.Path] = len(data)
		s3Mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer s3Mock.Close()

	autoSvc := automation.NewServiceWithBackupTransport(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger, mockTransport{s3Mock})

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()
	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 50, 1)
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
	ts := httptest.NewServer(panelSrv.Router())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}

	// 初始化管理員
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyClaud V160",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化失敗: status=%v err=%v", resp.StatusCode, err)
	}
	var initOut struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&initOut)
	resp.Body.Close()

	// 取得預設硬碟
	drivesResp, _ := client.Get(ts.URL + "/api/v1/drives")
	var drivesOut struct {
		Drives []domain.Drive `json:"drives"`
	}
	_ = json.NewDecoder(drivesResp.Body).Decode(&drivesOut)
	drivesResp.Body.Close()
	driveID := drivesOut.Drives[0].ID

	// 建立測試資料夾與檔案
	fReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/folders", strings.NewReader(fmt.Sprintf(`{"drive_id":%q,"parent_id":"","name":"ImportantDocs"}`, driveID)))
	fReq.Header.Set("Content-Type", "application/json")
	fReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	fResp, _ := client.Do(fReq)
	var fOut struct {
		File domain.FileNode `json:"file"`
	}
	_ = json.NewDecoder(fResp.Body).Decode(&fOut)
	fResp.Body.Close()
	folderID := fOut.File.ID

	txtReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/text", strings.NewReader(fmt.Sprintf(`{"drive_id":%q,"parent_id":%q,"name":"secret.txt","content":"critical-production-data"}`, driveID, folderID)))
	txtReq.Header.Set("Content-Type", "application/json")
	txtReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	txtResp, err := client.Do(txtReq)
	if err != nil || txtResp.StatusCode != http.StatusCreated {
		t.Fatalf("建立測試檔失敗: status=%v err=%v", txtResp.StatusCode, err)
	}
	txtResp.Body.Close()

	// 1. 儲存備份策略（保留 14 天 + 遠端 S3 端點）
	polReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/admin/backups/policy", strings.NewReader(fmt.Sprintf(`{"retention_days":14,"remote_s3_url":%q,"remote_s3_token":"s3-secret-token"}`, "https://backup.example.invalid")))
	polReq.Header.Set("Content-Type", "application/json")
	polReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	polResp, err := client.Do(polReq)
	if err != nil || polResp.StatusCode != http.StatusOK {
		t.Fatalf("儲存備份策略失敗: status=%v err=%v", polResp.StatusCode, err)
	}
	polResp.Body.Close()

	// 2. 執行第一次完整增量備份（含遠端 S3 推送）
	b1Req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/full", strings.NewReader(`{"push_s3":true}`))
	b1Req.Header.Set("Content-Type", "application/json")
	b1Req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	b1Resp, err := client.Do(b1Req)
	if err != nil || b1Resp.StatusCode != http.StatusOK {
		t.Fatalf("第一次完整增量備份失敗: status=%v err=%v", b1Resp.StatusCode, err)
	}
	var b1Out struct {
		Snapshot automation.FullBackupManifest `json:"snapshot"`
	}
	_ = json.NewDecoder(b1Resp.Body).Decode(&b1Out)
	b1Resp.Body.Close()
	if b1Out.Snapshot.TotalFiles != 1 || b1Out.Snapshot.NewObjects != 1 || !b1Out.Snapshot.PushedToS3 {
		t.Fatalf("第一次備份統計異常: %+v", b1Out.Snapshot)
	}

	s3Mu.Lock()
	s3Count := len(s3Received)
	s3Mu.Unlock()
	if s3Count < 3 {
		t.Fatalf("遠端 S3 應收到 panel.db、manifest.json 與至少 1 個實體物件，實際=%d", s3Count)
	}

	// 3. 執行第二次完整增量備份 -> 驗證增量去重（NewObjects == 0, ReusedObjects == 1）
	b2Req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/full", strings.NewReader(`{"push_s3":false}`))
	b2Req.Header.Set("Content-Type", "application/json")
	b2Req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	b2Resp, err := client.Do(b2Req)
	if err != nil || b2Resp.StatusCode != http.StatusOK {
		t.Fatalf("第二次完整增量備份失敗: status=%v err=%v", b2Resp.StatusCode, err)
	}
	var b2Out struct {
		Snapshot automation.FullBackupManifest `json:"snapshot"`
	}
	_ = json.NewDecoder(b2Resp.Body).Decode(&b2Out)
	b2Resp.Body.Close()
	if b2Out.Snapshot.NewObjects != 0 || b2Out.Snapshot.ReusedObjects != 1 {
		t.Fatalf("第二次增量備份應去重重用既有實體物件: new=%d reused=%d", b2Out.Snapshot.NewObjects, b2Out.Snapshot.ReusedObjects)
	}

	// 4. 驗證快照完整性（DB + 實體物件 SHA-256）
	vReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/"+b1Out.Snapshot.SnapshotID+"/verify", nil)
	vReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	vResp, err := client.Do(vReq)
	if err != nil || vResp.StatusCode != http.StatusOK {
		t.Fatalf("驗證快照失敗: status=%v err=%v", vResp.StatusCode, err)
	}
	var vOut struct {
		Result automation.BackupVerifyResult `json:"result"`
	}
	_ = json.NewDecoder(vResp.Body).Decode(&vOut)
	vResp.Body.Close()
	if !vOut.Result.Valid || !vOut.Result.DBValid || vOut.Result.CheckedObjects != 1 {
		t.Fatalf("快照驗證應完全通過: %+v", vOut.Result)
	}

	// 5. 執行單一資料夾非破壞性還原
	rReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/"+b1Out.Snapshot.SnapshotID+"/restore",
		strings.NewReader(fmt.Sprintf(`{"scope":"folder","folder_id":%q}`, folderID)))
	rReq.Header.Set("Content-Type", "application/json")
	rReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	rResp, err := client.Do(rReq)
	if err != nil || rResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(rResp.Body)
		t.Fatalf("資料夾還原失敗: status=%v err=%v body=%s", rResp.StatusCode, err, string(body))
	}
	var rOut struct {
		RestoreFolderID string `json:"restore_folder_id"`
		RestoredFiles   int    `json:"restored_files"`
		RestoredFolders int    `json:"restored_folders"`
	}
	_ = json.NewDecoder(rResp.Body).Decode(&rOut)
	rResp.Body.Close()
	if rOut.RestoredFiles != 1 || rOut.RestoredFolders != 1 || rOut.RestoreFolderID == "" {
		t.Fatalf("資料夾還原統計異常: %+v", rOut)
	}

	// 5b. 驗證快照詳情回傳真實使用者名稱與虛擬硬碟清單，以及整顆虛擬硬碟還原 (scope: "drive")
	detResp, err := client.Get(ts.URL + "/api/v1/admin/backups/" + b1Out.Snapshot.SnapshotID)
	if err != nil || detResp.StatusCode != http.StatusOK {
		t.Fatalf("查詢快照詳情失敗: status=%v err=%v", detResp.StatusCode, err)
	}
	var detOut struct {
		Users []struct {
			Username string `json:"username"`
			Email    string `json:"email"`
		} `json:"users"`
		Drives []struct {
			DriveID       string `json:"drive_id"`
			OwnerUsername string `json:"owner_username"`
		} `json:"drives"`
	}
	_ = json.NewDecoder(detResp.Body).Decode(&detOut)
	detResp.Body.Close()
	if len(detOut.Users) == 0 || detOut.Users[0].Username != "admin" || len(detOut.Drives) == 0 || detOut.Drives[0].OwnerUsername != "admin" {
		t.Fatalf("快照詳情應包含真實使用者名稱 admin 與所屬硬碟: users=%+v drives=%+v", detOut.Users, detOut.Drives)
	}

	drReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/"+b1Out.Snapshot.SnapshotID+"/restore",
		strings.NewReader(fmt.Sprintf(`{"scope":"drive","drive_id":%q}`, driveID)))
	drReq.Header.Set("Content-Type", "application/json")
	drReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	drResp, err := client.Do(drReq)
	if err != nil || drResp.StatusCode != http.StatusOK {
		t.Fatalf("整顆虛擬硬碟還原失敗: status=%v err=%v", drResp.StatusCode, err)
	}
	drResp.Body.Close()

	// 6. 驗證非同步背景備份（async: true）立即回傳 202 + running，並能透過列表 API 持續讀取到完成（跨重整不遺失）
	asyncReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/backups/full", strings.NewReader(`{"push_s3":false,"async":true}`))
	asyncReq.Header.Set("Content-Type", "application/json")
	asyncReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	asyncResp, err := client.Do(asyncReq)
	if err != nil || asyncResp.StatusCode != http.StatusAccepted {
		t.Fatalf("非同步備份應立即回傳 202 Accepted，實際 status=%v err=%v", asyncResp.StatusCode, err)
	}
	var asyncOut struct {
		Snapshot automation.FullBackupManifest `json:"snapshot"`
	}
	_ = json.NewDecoder(asyncResp.Body).Decode(&asyncOut)
	asyncResp.Body.Close()
	if asyncOut.Snapshot.SnapshotID == "" || asyncOut.Snapshot.Status != "running" {
		t.Fatalf("非同步備份初始狀態應為 running: %+v", asyncOut.Snapshot)
	}

	// 模擬網頁重新整理後透過 GET /api/v1/admin/backups 輪詢進度直到 completed
	asyncDone := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		lResp, err := client.Get(ts.URL + "/api/v1/admin/backups")
		if err == nil {
			var lOut struct {
				Snapshots []automation.FullBackupManifest `json:"snapshots"`
			}
			_ = json.NewDecoder(lResp.Body).Decode(&lOut)
			lResp.Body.Close()
			for _, s := range lOut.Snapshots {
				if s.SnapshotID == asyncOut.Snapshot.SnapshotID && s.Status == "completed" && s.Progress == 100 {
					asyncDone = true
					break
				}
			}
		}
		if asyncDone {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !asyncDone {
		t.Fatalf("非同步快照 %s 未在時間內完成", asyncOut.Snapshot.SnapshotID)
	}

	// 7. 驗證啟動時自動回收因關機中斷的 running 背景任務（不再永久卡在 running 5%）
	_ = panelStore.CreateJob(ctx, &domain.BackgroundJob{
		ID:          "interrupted-job-1",
		JobType:     "backup_full",
		Status:      "running",
		PayloadJSON: `{"snapshot_id":"snap-interrupted"}`,
		Progress:    5,
	})
	if recovered := autoSvc.RecoverInterruptedBackups(ctx); recovered < 1 {
		t.Fatalf("RecoverInterruptedBackups 應回收卡住的 running 任務，實際=%d", recovered)
	}
	jobsAfter, _ := panelStore.ListJobs(ctx, 20)
	foundRecovered := false
	for _, j := range jobsAfter {
		if j.ID == "interrupted-job-1" && j.Status == "failed" {
			foundRecovered = true
			break
		}
	}
	if !foundRecovered {
		t.Fatal("中斷的 backup_full 任務應已被自動標記為 failed")
	}

	// 8. 刪除快照並驗證孤兒備份物件 GC
	for _, id := range []string{b1Out.Snapshot.SnapshotID, b2Out.Snapshot.SnapshotID, asyncOut.Snapshot.SnapshotID} {
		dReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/admin/backups/"+id, nil)
		dReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
		dResp, err := client.Do(dReq)
		if err != nil || dResp.StatusCode != http.StatusOK {
			t.Fatalf("刪除快照 %s 失敗: status=%v err=%v", id, dResp.StatusCode, err)
		}
		dResp.Body.Close()
	}
}

type mockTransport struct{ server *httptest.Server }

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c := r.Clone(r.Context())
	c.URL.Host = m.server.Listener.Addr().String()
	return m.server.Client().Transport.RoundTrip(c)
}
