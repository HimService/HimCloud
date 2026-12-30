package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func TestRouter_FixedChunkEndpointAndCORS(t *testing.T) {
	dir := t.TempDir()
	store, err := nodedb.Open(context.Background(), filepath.Join(dir, "node.db"), 5000)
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
	svc := New("node-1", "test-node", "tw", store, storageMgr, logger)
	signer, err := security.NewTokenSigner("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("建立 signer 失敗: %v", err)
	}
	svc.SetSigner(signer)

	const uploadID = "upload-fixed-route-1"
	payload := []byte("hello cloudflare tunnel chunk")
	sum := sha256.Sum256(payload)
	sumHex := hex.EncodeToString(sum[:])

	if err := svc.CreateUpload(context.Background(), protocol.UploadRequest{
		UploadID:   uploadID,
		DriveID:    "drive-1",
		FileName:   "test.txt",
		TotalBytes: int64(len(payload)),
		ChunkSize:  1024,
	}); err != nil {
		t.Fatalf("CreateUpload 失敗: %v", err)
	}

	token, err := signer.Sign(security.TransferClaims{
		UserID:   "u1",
		DriveID:  "drive-1",
		NodeID:   "node-1",
		UploadID: uploadID,
		Scope:    security.ScopeUpload,
		MaxBytes: int64(len(payload)),
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發 token 失敗: %v", err)
	}

	router := svc.Router()

	// 1. 驗證 OPTIONS Preflight 回傳 204 與 Access-Control-Max-Age
	optReq := httptest.NewRequest(http.MethodOptions, "/uploads/chunk", nil)
	optReq.Header.Set("Origin", "https://panel.example.com")
	optRec := httptest.NewRecorder()
	router.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS 預期 204，實際 %d", optRec.Code)
	}
	if optRec.Header().Get("Access-Control-Max-Age") != "86400" {
		t.Fatalf("預期 Access-Control-Max-Age=86400，實際=%q", optRec.Header().Get("Access-Control-Max-Age"))
	}

	// 2. 驗證 PUT /uploads/chunk 不會與 DELETE /uploads/{id} 衝突回 405
	putReq := httptest.NewRequest(http.MethodPut, "/uploads/chunk", bytes.NewReader(payload))
	putReq.Header.Set("Authorization", "Bearer "+token)
	putReq.Header.Set("X-Upload-ID", uploadID)
	putReq.Header.Set("X-Chunk-Index", "0")
	putReq.Header.Set("X-Chunk-SHA256", sumHex)
	putRec := httptest.NewRecorder()
	router.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /uploads/chunk 預期 200，實際 %d body=%s", putRec.Code, putRec.Body.String())
	}
}
