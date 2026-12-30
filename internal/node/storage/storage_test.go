package storage

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
)

func TestWriteChunkStreamAt_ConcurrentAndPromote(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), 10, 1)
	if err != nil {
		t.Fatalf("建立儲存管理器失敗: %v", err)
	}

	const (
		uploadID   = "test-stream-upload"
		objectID   = "obj-stream-001"
		chunkSize  = 1500 * 1024 // 超過 1 MiB 緩衝，驗證多分段 Read/WriteAt 迴圈
		chunkCount = 4
	)
	totalBytes := int64(chunkSize * chunkCount)

	if err := mgr.PrepareUploadFile(uploadID, totalBytes); err != nil {
		t.Fatalf("PrepareUploadFile 失敗: %v", err)
	}

	chunks := make([][]byte, chunkCount)
	wholeData := make([]byte, 0, totalBytes)
	for i := 0; i < chunkCount; i++ {
		b := make([]byte, chunkSize)
		if _, err := rand.Read(b); err != nil {
			t.Fatalf("產生隨機測試資料失敗: %v", err)
		}
		chunks[i] = b
		wholeData = append(wholeData, b...)
	}

	expectedWhole := sha256.Sum256(wholeData)
	expectedWholeHex := hex.EncodeToString(expectedWhole[:])

	expectedChunks := make([]struct {
		Index  int
		Size   int64
		SHA256 string
	}, chunkCount)

	var wg sync.WaitGroup
	errCh := make(chan error, chunkCount)
	for i := chunkCount - 1; i >= 0; i-- { // 故意反序併發寫入，測試亂序 WriteAt 與鎖定安全
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			written, hashHex, wErr := mgr.WriteChunkStreamAt(uploadID, int64(idx)*chunkSize, bytes.NewReader(chunks[idx]), 64*1024*1024)
			if wErr != nil {
				errCh <- wErr
				return
			}
			if written != chunkSize {
				errCh <- errors.New("寫入大小不符")
				return
			}
			expectedChunks[idx].Index = idx
			expectedChunks[idx].Size = written
			expectedChunks[idx].SHA256 = hashHex
		}(i)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("併發串流寫入失敗: %v", e)
	}

	// 驗證 Windows 下快取 handle 會在轉正前正確關閉，os.Rename 不會發生鎖檔錯誤
	actualWholeHex, err := mgr.VerifyTempFileAndPromote(uploadID, objectID, chunkSize, expectedChunks, nil)
	if err != nil {
		t.Fatalf("VerifyTempFileAndPromote 失敗: %v", err)
	}
	if actualWholeHex != expectedWholeHex {
		t.Fatalf("整檔 SHA-256 不符: 預期=%s 實際=%s", expectedWholeHex, actualWholeHex)
	}
}

func TestWriteChunkStreamAt_ExceedsLimit(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), 10, 1)
	if err != nil {
		t.Fatalf("建立儲存管理器失敗: %v", err)
	}

	const uploadID = "test-limit-upload"
	if err := mgr.PrepareUploadFile(uploadID, 2048); err != nil {
		t.Fatalf("PrepareUploadFile 失敗: %v", err)
	}

	payload := bytes.Repeat([]byte("A"), 2048)
	_, _, err = mgr.WriteChunkStreamAt(uploadID, 0, bytes.NewReader(payload), 1024)
	if !errors.Is(err, ErrChunkTooLarge) {
		t.Fatalf("預期回傳 ErrChunkTooLarge，實際=%v", err)
	}
	if err := mgr.RemoveUploadTemp(uploadID); err != nil {
		t.Fatalf("RemoveUploadTemp 失敗: %v", err)
	}
}

func TestUpdateLimits_ConcurrentSafe(t *testing.T) {
	mgr, err := NewManager(t.TempDir(), 100, 5)
	if err != nil {
		t.Fatalf("建立儲存管理器失敗: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(idx int64) {
			defer wg.Done()
			mgr.UpdateLimits((200+idx)*bytesPerGiB, (10+idx)*bytesPerGiB)
		}(int64(i))
		go func() {
			defer wg.Done()
			_ = mgr.BuildStats("n1", "1.0.0", 0, 0, 0, 0, 0, 0)
		}()
	}
	wg.Wait()

	mgr.UpdateLimits(500*bytesPerGiB, 20*bytesPerGiB)
	limit, reserved := mgr.Limits()
	if limit != 500*bytesPerGiB || reserved != 20*bytesPerGiB {
		t.Fatalf("熱更新上限不符: limit=%d reserved=%d", limit, reserved)
	}
}
