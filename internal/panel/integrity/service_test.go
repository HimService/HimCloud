package integrity_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/integrity"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

type fakeIntegrityNode struct {
	mgr     *storage.Manager
	deleted []string
}

func (f *fakeIntegrityNode) CreateUpload(context.Context, protocol.UploadRequest) error { return nil }
func (f *fakeIntegrityNode) CreateArchive(context.Context, protocol.ArchiveRequest) error {
	return nil
}
func (f *fakeIntegrityNode) SaveInline(context.Context, protocol.SaveInlineObjectRequest) (protocol.SaveInlineObjectResult, error) {
	return protocol.SaveInlineObjectResult{}, nil
}
func (f *fakeIntegrityNode) DeleteObject(_ context.Context, objectID string) error {
	f.deleted = append(f.deleted, objectID)
	return f.mgr.DeleteObjectFile(objectID)
}
func (f *fakeIntegrityNode) VerifyObject(context.Context, string) error              { return nil }
func (f *fakeIntegrityNode) GetStats(context.Context) (protocol.NodeStats, error)    { return protocol.NodeStats{}, nil }
func (f *fakeIntegrityNode) CancelJob(context.Context, string) error                 { return nil }
func (f *fakeIntegrityNode) PullObject(context.Context, protocol.PullObjectRequest) error {
	return nil
}
func (f *fakeIntegrityNode) ListObjects(context.Context) ([]protocol.DiskObject, error) {
	items, err := f.mgr.ListDiskObjects()
	if err != nil {
		return nil, err
	}
	out := make([]protocol.DiskObject, 0, len(items))
	for _, it := range items {
		out = append(out, protocol.DiskObject{ObjectID: it.ObjectID, SizeBytes: it.SizeBytes, ModTime: it.ModTime})
	}
	return out, nil
}
func (f *fakeIntegrityNode) HashObject(_ context.Context, objectID string) (string, int64, error) {
	return f.mgr.ComputeObjectSHA256(objectID)
}

type fakeResolver struct{ client protocol.NodeClient }

func (r fakeResolver) ClientForNode(string) (protocol.NodeClient, error) { return r.client, nil }

func TestScrubAndOrphanGC(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	store, err := sqlite.Open(ctx, filepath.Join(tmp, "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	mgr, err := storage.NewManager(filepath.Join(tmp, "storage"), 10, 0)
	if err != nil {
		t.Fatalf("建立儲存管理器失敗: %v", err)
	}

	now := time.Now().UTC()
	_ = store.CreateUser(ctx, &domain.User{
		ID: "u-1", Username: "bob", Email: "bob@example.com", PasswordHash: "x", Role: domain.RoleUser, PlanID: "plan-free", IsActive: true, CreatedAt: now, UpdatedAt: now,
	})
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-1", Name: "local", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{ID: "drv-1", OwnerUserID: "u-1", NodeID: "node-1", Name: "主硬碟", QuotaBytes: 1 << 30, CreatedAt: now, UpdatedAt: now})

	// 建立一個正常物件、一個被篡改（模擬 Bit-Rot）的物件、一個無引用的孤兒物件
	writeObj := func(id string, data []byte) string {
		p := mgr.ObjectPath(id)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, data, 0o644)
		return p
	}
	goodData := []byte("healthy payload")
	goodSum := sha256.Sum256(goodData)
	writeObj("obj-good", goodData)
	writeObj("obj-corrupt", []byte("corrupted bytes"))
	orphanPath := writeObj("obj-orphan", []byte("orphan data"))
	oldTime := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(orphanPath, oldTime, oldTime)

	_ = store.CreateFile(ctx, &domain.FileNode{
		ID: "f-good", DriveID: "drv-1", Name: "good.txt", SizeBytes: int64(len(goodData)),
		ObjectID: "obj-good", SHA256: hex.EncodeToString(goodSum[:]), CreatedBy: "u-1", CreatedAt: now, UpdatedAt: now,
	})
	_ = store.CreateFile(ctx, &domain.FileNode{
		ID: "f-bad", DriveID: "drv-1", Name: "bad.txt", SizeBytes: 15,
		ObjectID: "obj-corrupt", SHA256: hex.EncodeToString(goodSum[:]), CreatedBy: "u-1", CreatedAt: now, UpdatedAt: now,
	})

	featMgr := features.NewManager(store)
	nodeClient := &fakeIntegrityNode{mgr: mgr}
	svc := integrity.NewService(store, featMgr, fakeResolver{client: nodeClient}, nil, nil)

	// 1. 執行 Bit-Rot 巡檢
	runs, err := svc.RunScrub(ctx, "node-1", true)
	if err != nil || len(runs) != 1 {
		t.Fatalf("Bit-Rot 巡檢失敗: err=%v runs=%d", err, len(runs))
	}
	if runs[0].CheckedCount != 2 || runs[0].CorruptedCount != 1 {
		t.Fatalf("巡檢結果異常: checked=%d corrupted=%d", runs[0].CheckedCount, runs[0].CorruptedCount)
	}

	// 2. 執行 Orphan GC（先 dryRun 再實際清理）
	gcRuns, err := svc.RunOrphanGC(ctx, "node-1", false, true)
	if err != nil || len(gcRuns) != 1 {
		t.Fatalf("孤兒 GC 失敗: err=%v", err)
	}
	if gcRuns[0].OrphansFound != 1 || gcRuns[0].OrphansDeleted != 1 {
		t.Fatalf("應清理 1 個孤兒物件，實際 found=%d deleted=%d", gcRuns[0].OrphansFound, gcRuns[0].OrphansDeleted)
	}
	if _, err := os.Stat(orphanPath); !os.IsNotExist(err) {
		t.Fatal("孤兒物件檔案應已被刪除")
	}
}
