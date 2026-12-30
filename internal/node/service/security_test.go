package service_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nodedb "github.com/mycloud/mycloud/internal/node/db"
	"github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestNodeSecurityRemediations(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	masterSecret := "0123456789abcdef0123456789abcdef"
	nodeID := "node-sec-test"
	nodeSigner, err := security.NewNodeTokenSigner(security.DeriveNodeSecret(masterSecret, nodeID))
	if err != nil {
		t.Fatalf("建立 NodeTokenSigner 失敗: %v", err)
	}

	store, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 node.db 失敗: %v", err)
	}
	defer store.Close()

	storageMgr, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 10, 1)
	if err != nil {
		t.Fatalf("初始化 storage 失敗: %v", err)
	}
	defer storageMgr.Close()

	svc := service.New(nodeID, "SecNode", "tw", store, storageMgr, logger)
	svc.SetSigner(nodeSigner)

	ts := httptest.NewServer(svc.Router())
	defer ts.Close()

	// 準備一個測試物件
	objID, _, err := svc.SaveInlineObject(ctx, "drive-1", []byte("<html><script>alert(1)</script></html>"))
	if err != nil {
		t.Fatalf("寫入測試物件失敗: %v", err)
	}

	// [C-1] 驗證未簽章的危險 MIME（text/html、image/svg+xml）不可 inline 執行，並強制 nosniff + sandbox CSP
	previewTok, err := nodeSigner.Sign(security.TransferClaims{
		UserID:  "u1",
		DriveID: "drive-1",
		NodeID:  nodeID,
		FileID:  objID,
		Scope:   security.ScopePreviewImage,
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發預覽憑證失敗: %v", err)
	}

	for _, dangerousMIME := range []string{"text/html", "image/svg+xml", "application/xhtml+xml"} {
		resp, err := http.Get(ts.URL + "/files/" + objID + "/content?token=" + previewTok + "&mime=" + dangerousMIME)
		if err != nil {
			t.Fatalf("請求失敗: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("預期 200，實際=%d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); ct != "application/octet-stream" {
			t.Errorf("危險 MIME (%s) 應被降級為 application/octet-stream，實際=%q", dangerousMIME, ct)
		}
		if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
			t.Errorf("危險 MIME (%s) 應強制 attachment，實際=%q", dangerousMIME, cd)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Error("缺少 X-Content-Type-Options: nosniff")
		}
		if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("缺少 sandbox CSP，實際=%q", resp.Header.Get("Content-Security-Policy"))
		}
	}

	// [H-1] 驗證空白 FileID 的上傳憑證無法跨租戶存取 /thumbnail 與 /zip-list
	uploadTok, err := nodeSigner.Sign(security.TransferClaims{
		UserID:   "attacker",
		DriveID:  "drive-other",
		NodeID:   nodeID,
		UploadID: "up-1",
		Scope:    security.ScopeUpload,
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發上傳憑證失敗: %v", err)
	}
	for _, ep := range []string{"/files/" + objID + "/thumbnail?token=" + uploadTok, "/files/" + objID + "/zip-list?token=" + uploadTok} {
		resp, err := http.Get(ts.URL + ep)
		if err != nil {
			t.Fatalf("請求失敗: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("上傳憑證不應通過 %s 驗證，實際 status=%d", ep, resp.StatusCode)
		}
	}

	// [C-2] 驗證宣告 total_bytes=1 卻上傳超出大小的資料會被立即拒絕
	if err := svc.CreateUpload(ctx, protocol.UploadRequest{
		UploadID:   "up-quota-bypass",
		DriveID:    "drive-1",
		FileName:   "fake.bin",
		TotalBytes: 1,
		ChunkSize:  1024,
		ExpiresAt:  time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		t.Fatalf("建立上傳工作失敗: %v", err)
	}
	upBypassTok, _ := nodeSigner.Sign(security.TransferClaims{
		UserID:   "u1",
		DriveID:  "drive-1",
		NodeID:   nodeID,
		UploadID: "up-quota-bypass",
		Scope:    security.ScopeUpload,
	}, 5*time.Minute)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/uploads/up-quota-bypass/chunks/0", bytes.NewReader(bytes.Repeat([]byte("A"), 512)))
	req.Header.Set("Authorization", "Bearer "+upBypassTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("分片請求失敗: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("超出宣告大小的分片應被拒絕 (413/400)，實際=%d", resp.StatusCode)
	}
}
