package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
	"github.com/mycloud/mycloud/internal/shared/version"
)

func TestV130ConflictCheckKeepBothReplaceVersionRestoreAndFolderMerge(t *testing.T) {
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

	signingSecret := "v130-test-signing-secret"
	signer, _ := security.NewTokenSigner(signingSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(tmpDir, "backups"), logger)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()

	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立儲存失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	panelSrv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localSvc.Router(), logger)
	localSvc.SetCallbacks(panelSrv.HandleNodeUploadCompleted, nil)

	ts := httptest.NewServer(panelSrv.Router())
	defer ts.Close()

	// 1. 驗證 /api/v1/setup/status 回傳 1.3.0
	statusResp, err := http.Get(ts.URL + "/api/v1/setup/status")
	if err != nil {
		t.Fatalf("查詢 setup status 失敗: %v", err)
	}
	var setupStatus struct {
		Version string `json:"version"`
	}
	_ = json.NewDecoder(statusResp.Body).Decode(&setupStatus)
	statusResp.Body.Close()
	if setupStatus.Version != version.Version {
		t.Fatalf("setup/status 版本應為 %s，實際=%s", version.Version, setupStatus.Version)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}

	// 初始化管理員
	initBody, _ := json.Marshal(map[string]string{
		"site_name": "MyCloud V130",
		"username":  "admin",
		"email":     "admin@example.com",
		"password":  "AdminPass1234!",
	})
	resp, err := client.Post(ts.URL+"/api/v1/setup/initialize", "application/json", bytes.NewReader(initBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("初始化管理員失敗: status=%v err=%v", resp.StatusCode, err)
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

	// 上傳小工具
	uploadOnce := func(parentID, fileName, content, conflictAction string) (string, string) {
		t.Helper()
		payload := []byte(content)
		body, _ := json.Marshal(map[string]any{
			"drive_id":        driveID,
			"parent_id":       parentID,
			"file_name":       fileName,
			"mime_type":       "text/plain",
			"total_bytes":     len(payload),
			"chunk_size":      1024 * 1024,
			"conflict_action": conflictAction,
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/uploads", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
		r, err := client.Do(req)
		if err != nil || r.StatusCode != http.StatusCreated {
			t.Fatalf("建立上傳失敗: status=%v err=%v", r.StatusCode, err)
		}
		var up struct {
			Upload struct {
				ID       string `json:"id"`
				FileName string `json:"file_name"`
			} `json:"upload"`
			NodeBaseURL string `json:"node_base_url"`
			UploadToken string `json:"upload_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&up)
		r.Body.Close()

		sum := sha256.Sum256(payload)
		cReq, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s%s/uploads/%s/chunks/0", ts.URL, up.NodeBaseURL, up.Upload.ID), bytes.NewReader(payload))
		cReq.Header.Set("Authorization", "Bearer "+up.UploadToken)
		cReq.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
		cResp, err := client.Do(cReq)
		if err != nil || cResp.StatusCode != http.StatusOK {
			t.Fatalf("上傳分片失敗: status=%v err=%v", cResp.StatusCode, err)
		}
		cResp.Body.Close()

		compReq, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s%s/uploads/%s/complete", ts.URL, up.NodeBaseURL, up.Upload.ID), nil)
		compReq.Header.Set("Authorization", "Bearer "+up.UploadToken)
		compResp, err := client.Do(compReq)
		if err != nil {
			t.Fatalf("完成上傳失敗: %v", err)
		}
		compResp.Body.Close()

		// 輪詢等待背景整檔校驗完成
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			stResp, _ := client.Get(ts.URL + "/api/v1/uploads/" + up.Upload.ID)
			var st struct {
				Upload struct {
					Status string `json:"status"`
					FileID string `json:"file_id"`
				} `json:"upload"`
			}
			_ = json.NewDecoder(stResp.Body).Decode(&st)
			stResp.Body.Close()
			if st.Upload.Status == "completed" {
				return st.Upload.FileID, up.Upload.FileName
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("等待上傳 %s 完成逾時", fileName)
		return "", ""
	}

	// 2. 驗證資料夾合併（reuse_existing: true）
	createFolder := func(name string, reuse bool) string {
		body, _ := json.Marshal(map[string]any{
			"drive_id":       driveID,
			"parent_id":      "",
			"name":           name,
			"reuse_existing": reuse,
		})
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/folders", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
		r, err := client.Do(req)
		if err != nil || (r.StatusCode != http.StatusCreated && r.StatusCode != http.StatusOK) {
			t.Fatalf("建立資料夾失敗: status=%v err=%v", r.StatusCode, err)
		}
		var out struct {
			File domain.FileNode `json:"file"`
		}
		_ = json.NewDecoder(r.Body).Decode(&out)
		r.Body.Close()
		return out.File.ID
	}
	folderID1 := createFolder("Project", true)
	folderID2 := createFolder("Project", true)
	if folderID1 != folderID2 {
		t.Fatalf("reuse_existing=true 應合併既有資料夾並回傳相同 ID: id1=%s id2=%s", folderID1, folderID2)
	}

	// 3. 上傳 1.txt 第一次，接著呼叫衝突預檢 API
	file1ID, actualName1 := uploadOnce(folderID1, "1.txt", "version-one-content", "replace")
	if actualName1 != "1.txt" {
		t.Fatalf("首次上傳檔名應為 1.txt，實際=%s", actualName1)
	}

	checkBody, _ := json.Marshal(map[string]any{
		"parent_id": folderID1,
		"names":     []string{"1.txt", "brand-new.txt"},
	})
	chkReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/drives/"+driveID+"/files/check-conflicts", bytes.NewReader(checkBody))
	chkReq.Header.Set("Content-Type", "application/json")
	chkReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	chkResp, err := client.Do(chkReq)
	if err != nil || chkResp.StatusCode != http.StatusOK {
		t.Fatalf("衝突預檢失敗: status=%v err=%v", chkResp.StatusCode, err)
	}
	var chkOut struct {
		Conflicts []struct {
			Name          string `json:"name"`
			SuggestedName string `json:"suggested_name"`
		} `json:"conflicts"`
	}
	_ = json.NewDecoder(chkResp.Body).Decode(&chkOut)
	chkResp.Body.Close()
	if len(chkOut.Conflicts) != 1 || chkOut.Conflicts[0].Name != "1.txt" || chkOut.Conflicts[0].SuggestedName != "1 (1).txt" {
		t.Fatalf("衝突預檢結果不符預期: %+v", chkOut.Conflicts)
	}

	// 4. 選擇「另存（keep_both）」上傳同名檔案 1.txt -> 應產生 1 (1).txt，原檔 1.txt 保留
	fileKeepID, actualKeepName := uploadOnce(folderID1, "1.txt", "keep-both-copy", "keep_both")
	if actualKeepName != "1 (1).txt" || fileKeepID == file1ID {
		t.Fatalf("keep_both 應另存為 1 (1).txt 且為獨立檔案: name=%s id=%s", actualKeepName, fileKeepID)
	}

	// 5. 選擇「取代（replace）」上傳同名檔案 1.txt -> 舊檔自動存為歷史版本 v1，現行檔案升為 v2
	fileReplacedID, _ := uploadOnce(folderID1, "1.txt", "version-two-content", "replace")
	if fileReplacedID != file1ID {
		t.Fatalf("replace 應保留原檔案 ID: orig=%s replaced=%s", file1ID, fileReplacedID)
	}

	// 查詢歷史版本，應有 v1
	verResp, err := client.Get(ts.URL + "/api/v1/files/" + file1ID + "/versions")
	if err != nil || verResp.StatusCode != http.StatusOK {
		t.Fatalf("查詢歷史版本失敗: status=%v err=%v", verResp.StatusCode, err)
	}
	var verOut struct {
		Versions []domain.FileVersion `json:"versions"`
	}
	_ = json.NewDecoder(verResp.Body).Decode(&verOut)
	verResp.Body.Close()
	if len(verOut.Versions) != 1 || verOut.Versions[0].VersionNum != 1 {
		t.Fatalf("取代後應保留 1 筆 v1 歷史版本，實際=%+v", verOut.Versions)
	}
	v1ID := verOut.Versions[0].ID

	// 6. 執行「無損回滾至此版（v1）」
	restoreReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/"+file1ID+"/versions/"+v1ID+"/restore", nil)
	restoreReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	restoreResp, err := client.Do(restoreReq)
	if err != nil || restoreResp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(restoreResp.Body)
		t.Fatalf("回滾歷史版本失敗: status=%v err=%v body=%s", restoreResp.StatusCode, err, string(b))
	}
	var restoreOut struct {
		File domain.FileNode `json:"file"`
	}
	_ = json.NewDecoder(restoreResp.Body).Decode(&restoreOut)
	restoreResp.Body.Close()
	if restoreOut.File.VersionCount != 3 || restoreOut.File.SHA256 != verOut.Versions[0].SHA256 {
		t.Fatalf("回滾後版本計數應為 3 且內容應還原為 v1: file=%+v", restoreOut.File)
	}

	// 確認回滾前的 v2 也已自動保存進歷史版本（現在共 2 筆歷史紀錄：v1 與 v2）
	verResp2, _ := client.Get(ts.URL + "/api/v1/files/" + file1ID + "/versions")
	var verOut2 struct {
		Versions []domain.FileVersion `json:"versions"`
	}
	_ = json.NewDecoder(verResp2.Body).Decode(&verOut2)
	verResp2.Body.Close()
	if len(verOut2.Versions) != 2 {
		t.Fatalf("無損回滾後歷史版本清單應包含 v1 與 v2 共 2 筆，實際=%d", len(verOut2.Versions))
	}

	// 6b. 驗證防重複回滾：目前內容已是 v1，再對同一份 v1 執行回滾應回傳 409 Conflict，不新增多餘版本
	dupRestoreReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/"+file1ID+"/versions/"+v1ID+"/restore", nil)
	dupRestoreReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	dupRestoreResp, err := client.Do(dupRestoreReq)
	if err != nil {
		t.Fatalf("重複回滾請求失敗: %v", err)
	}
	dupRestoreResp.Body.Close()
	if dupRestoreResp.StatusCode != http.StatusConflict {
		t.Fatalf("重複回滾與現行內容相同的版本應回傳 409 Conflict，實際=%d", dupRestoreResp.StatusCode)
	}

	// 6c. 驗證刪除歷史版本：刪除 v1（仍被現行檔案引用 -> freed_object 應為 false）與刪除 v2（無人引用 -> freed_object 應為 true）
	var v2ID string
	for _, v := range verOut2.Versions {
		if v.ID != v1ID {
			v2ID = v.ID
		}
	}
	delV1Req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/files/"+file1ID+"/versions/"+v1ID, nil)
	delV1Req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	delV1Resp, err := client.Do(delV1Req)
	if err != nil || delV1Resp.StatusCode != http.StatusOK {
		t.Fatalf("刪除歷史版本 v1 失敗: status=%v err=%v", delV1Resp.StatusCode, err)
	}
	var delV1Out struct {
		Deleted     bool `json:"deleted"`
		FreedObject bool `json:"freed_object"`
	}
	_ = json.NewDecoder(delV1Resp.Body).Decode(&delV1Out)
	delV1Resp.Body.Close()
	if !delV1Out.Deleted || delV1Out.FreedObject {
		t.Fatalf("刪除與現行檔案共享物件的 v1 時不應刪除實體檔: %+v", delV1Out)
	}

	delV2Req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/files/"+file1ID+"/versions/"+v2ID, nil)
	delV2Req.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	delV2Resp, err := client.Do(delV2Req)
	if err != nil || delV2Resp.StatusCode != http.StatusOK {
		t.Fatalf("刪除歷史版本 v2 失敗: status=%v err=%v", delV2Resp.StatusCode, err)
	}
	var delV2Out struct {
		Deleted     bool `json:"deleted"`
		FreedObject bool `json:"freed_object"`
	}
	_ = json.NewDecoder(delV2Resp.Body).Decode(&delV2Out)
	delV2Resp.Body.Close()
	if !delV2Out.Deleted || !delV2Out.FreedObject {
		t.Fatalf("刪除無人引用的歷史版本 v2 時應釋放實體物件: %+v", delV2Out)
	}

	// 7. 驗證空白處右鍵「新增文字檔案」端點
	txtReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/text", strings.NewReader(fmt.Sprintf(`{"drive_id":%q,"parent_id":%q,"name":"notes.txt","content":"hello v1.3.0"}`, driveID, folderID1)))
	txtReq.Header.Set("Content-Type", "application/json")
	txtReq.Header.Set(auth.CSRFHeaderName, initOut.CSRFToken)
	txtResp, err := client.Do(txtReq)
	if err != nil || txtResp.StatusCode != http.StatusCreated {
		t.Fatalf("新增文字檔案失敗: status=%v err=%v", txtResp.StatusCode, err)
	}
	txtResp.Body.Close()
}
