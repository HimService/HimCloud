package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestArchiveDownload_StreamingZipAndSecurity(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	store, err := nodedb.Open(ctx, filepath.Join(dir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 node.db 失敗: %v", err)
	}
	defer store.Close()

	storageMgr, err := storage.NewManager(filepath.Join(dir, "storage"), 10, 1)
	if err != nil {
		t.Fatalf("初始化 storage 失敗: %v", err)
	}
	defer storageMgr.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New("node-zip-1", "zip-node", "tw", store, storageMgr, logger)
	signer, err := security.NewTokenSigner("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("建立 signer 失敗: %v", err)
	}
	svc.SetSigner(signer)

	// 準備兩份實體測試物件：純文字（應使用 Deflate）與 JPG（應使用 Store）
	txtData := []byte("這是一份繁體中文測試文件，用於驗證即時串流 ZIP 壓縮。")
	txtObjID, _, err := svc.SaveInlineObject(ctx, "drive-1", txtData)
	if err != nil {
		t.Fatalf("寫入文字物件失敗: %v", err)
	}
	jpgData := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	jpgObjID, _, err := svc.SaveInlineObject(ctx, "drive-1", jpgData)
	if err != nil {
		t.Fatalf("寫入圖片物件失敗: %v", err)
	}

	// 驗證路徑穿越防護
	if err := svc.CreateArchive(ctx, protocol.ArchiveRequest{
		ArchiveID: "bad-zip",
		DriveID:   "drive-1",
		FileName:  "bad.zip",
		Entries: []protocol.ArchiveEntry{
			{Path: "../../etc/passwd", ObjectID: txtObjID, SizeBytes: int64(len(txtData))},
		},
	}); err == nil {
		t.Fatalf("預期路徑穿越項目應被拒絕，但成功通過")
	}

	const archiveID = "arch-test-1"
	if err := svc.CreateArchive(ctx, protocol.ArchiveRequest{
		ArchiveID: archiveID,
		DriveID:   "drive-1",
		FileName:  "專案檔案",
		Entries: []protocol.ArchiveEntry{
			{Path: "文件/說明.txt", ObjectID: txtObjID, SizeBytes: int64(len(txtData))},
			{Path: "圖片/photo.jpg", ObjectID: jpgObjID, SizeBytes: int64(len(jpgData))},
			{Path: "空資料夾/", IsDir: true},
		},
		ExpiresAt: time.Now().UTC().Add(10 * time.Minute).Unix(),
	}); err != nil {
		t.Fatalf("CreateArchive 失敗: %v", err)
	}

	token, err := signer.Sign(security.TransferClaims{
		UserID:  "user-1",
		DriveID: "drive-1",
		NodeID:  "node-zip-1",
		FileID:  archiveID,
		Scope:   security.ScopeDownload,
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發憑證失敗: %v", err)
	}

	router := svc.Router()

	// 1. 驗證未帶憑證應回傳 401（下載與狀態查詢皆受保護）
	unauthRec := httptest.NewRecorder()
	router.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/archives/"+archiveID+"/download", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("未授權請求預期 401，實際 %d", unauthRec.Code)
	}
	unauthStatusRec := httptest.NewRecorder()
	router.ServeHTTP(unauthStatusRec, httptest.NewRequest(http.MethodGet, "/archives/"+archiveID+"/status", nil))
	if unauthStatusRec.Code != http.StatusUnauthorized {
		t.Fatalf("未授權狀態查詢預期 401，實際 %d", unauthStatusRec.Code)
	}

	// 1.5 驗證開始下載前，狀態端點回傳 pending 與正確總項目數
	beforeRec := httptest.NewRecorder()
	router.ServeHTTP(beforeRec, httptest.NewRequest(http.MethodGet, "/archives/"+archiveID+"/status?token="+token, nil))
	if beforeRec.Code != http.StatusOK {
		t.Fatalf("狀態查詢預期 200，實際 %d", beforeRec.Code)
	}
	var beforeSnap ArchiveProgressSnapshot
	if err := json.NewDecoder(beforeRec.Body).Decode(&beforeSnap); err != nil {
		t.Fatalf("解析狀態快照失敗: %v", err)
	}
	if beforeSnap.Status != "pending" || beforeSnap.TotalEntries != 3 {
		t.Fatalf("預期下載前 status=pending, total_entries=3，實際 %+v", beforeSnap)
	}

	// 2. 驗證正常串流 ZIP 下載並完整解壓縮核對內容與壓縮演算法
	req := httptest.NewRequest(http.MethodGet, "/archives/"+archiveID+"/download?token="+token, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("封存下載預期 200，實際 %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("預期 Content-Type=application/zip，實際=%q", ct)
	}

	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("解析回傳的 ZIP 失敗: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("預期 ZIP 包含 3 個項目，實際 %d", len(zr.File))
	}

	got := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		got[f.Name] = f
	}

	txtEntry, ok := got["文件/說明.txt"]
	if !ok {
		t.Fatalf("ZIP 缺少 文件/說明.txt")
	}
	if txtEntry.Method != zip.Deflate {
		t.Fatalf("文字檔預期採用 zip.Deflate，實際=%d", txtEntry.Method)
	}
	rc, err := txtEntry.Open()
	if err != nil {
		t.Fatalf("讀取 ZIP 文字項目失敗: %v", err)
	}
	rawTxt, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(rawTxt, txtData) {
		t.Fatalf("文字檔內容不符: 預期=%q 實際=%q", string(txtData), string(rawTxt))
	}

	jpgEntry, ok := got["圖片/photo.jpg"]
	if !ok {
		t.Fatalf("ZIP 缺少 圖片/photo.jpg")
	}
	if jpgEntry.Method != zip.Store {
		t.Fatalf("JPG 圖片預期採用 zip.Store，實際=%d", jpgEntry.Method)
	}
	rc2, err := jpgEntry.Open()
	if err != nil {
		t.Fatalf("讀取 ZIP 圖片項目失敗: %v", err)
	}
	rawJpg, _ := io.ReadAll(rc2)
	_ = rc2.Close()
	if !bytes.Equal(rawJpg, jpgData) {
		t.Fatalf("圖片內容不符")
	}

	// 3. 驗證下載完成後，狀態端點回傳 completed 且已處理項目與位元組數完全吻合
	afterRec := httptest.NewRecorder()
	router.ServeHTTP(afterRec, httptest.NewRequest(http.MethodGet, "/archives/"+archiveID+"/status?token="+token, nil))
	if afterRec.Code != http.StatusOK {
		t.Fatalf("下載後狀態查詢預期 200，實際 %d", afterRec.Code)
	}
	var afterSnap ArchiveProgressSnapshot
	if err := json.NewDecoder(afterRec.Body).Decode(&afterSnap); err != nil {
		t.Fatalf("解析完成狀態快照失敗: %v", err)
	}
	expectedBytes := int64(len(txtData) + len(jpgData))
	if afterSnap.Status != "completed" || afterSnap.ProcessedEntries != 3 || afterSnap.ProcessedBytes != expectedBytes {
		t.Fatalf("預期 completed / entries=3 / bytes=%d，實際 %+v", expectedBytes, afterSnap)
	}

	if _, ok := got["空資料夾/"]; !ok {
		t.Fatalf("ZIP 缺少空資料夾項目 空資料夾/")
	}
}
