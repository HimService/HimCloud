package sqlite

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
)

func setupTestStoreWithDrive(t *testing.T, quotaBytes int64) (*Store, string, string, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "panel_test.db")
	store, err := Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatalf("開啟測試資料庫失敗: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Now().UTC()
	userID := uuid.NewString()
	if err := store.CreateUser(ctx, &domain.User{
		ID:             userID,
		Username:       "tester",
		Email:          "tester@example.com",
		PasswordHash:   "hash",
		Role:           domain.RoleAdmin,
		PlanID:         "plan-free",
		StorageLimitGB: 100,
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}); err != nil {
		t.Fatalf("建立測試使用者失敗: %v", err)
	}

	nodeID := uuid.NewString()
	if err := store.CreateNode(ctx, &domain.Node{
		ID:                  nodeID,
		Name:                "local-node",
		Region:              "local",
		IsLocal:             true,
		Status:              domain.NodeStatusOnline,
		StorageLimitBytes: quotaBytes * 2,
		CreatedAt:           now,
		UpdatedAt:           now,
	}); err != nil {
		t.Fatalf("建立測試節點失敗: %v", err)
	}

	driveID := uuid.NewString()
	if err := store.CreateDrive(ctx, &domain.Drive{
		ID:          driveID,
		OwnerUserID: userID,
		NodeID:      nodeID,
		Name:        "我的硬碟",
		QuotaBytes:  quotaBytes,
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		t.Fatalf("建立測試硬碟失敗: %v", err)
	}

	return store, userID, nodeID, driveID
}

func assertDriveUsage(t *testing.T, store *Store, driveID string, wantUsed, wantReserved, wantTrash, wantVersion int64) {
	t.Helper()
	d, err := store.GetDriveByID(context.Background(), driveID)
	if err != nil {
		t.Fatalf("查詢硬碟失敗: %v", err)
	}
	if d.UsedBytes != wantUsed || d.ReservedBytes != wantReserved || d.TrashBytes != wantTrash || d.VersionBytes != wantVersion {
		t.Fatalf("硬碟容量不符: got(used=%d, reserved=%d, trash=%d, version=%d), want(used=%d, reserved=%d, trash=%d, version=%d)",
			d.UsedBytes, d.ReservedBytes, d.TrashBytes, d.VersionBytes,
			wantUsed, wantReserved, wantTrash, wantVersion)
	}
}

func TestDriveUsage_UploadCopyVersionTrashAndDelete(t *testing.T) {
	ctx := context.Background()
	store, userID, nodeID, driveID := setupTestStoreWithDrive(t, 100*1024*1024)

	const (
		videoSize = int64(10573401)
		img1Size  = int64(400266)
		img2Size  = int64(304963)
	)

	// 1. 透過分片上傳完成 3 個檔案
	uploadAndComplete := func(name string, size int64) *domain.FileNode {
		upID := uuid.NewString()
		if err := store.ReserveQuotaAndCreateUpload(ctx, &domain.UploadSession{
			ID:          upID,
			DriveID:     driveID,
			NodeID:      nodeID,
			UserID:      userID,
			FileName:    name,
			MimeType:    "application/octet-stream",
			TotalBytes:  size,
			ChunkSize:   4 * 1024 * 1024,
			TotalChunks: 1,
			Status:      "pending",
			ExpiresAt:   time.Now().UTC().Add(time.Hour),
		}); err != nil {
			t.Fatalf("預留上傳配額失敗: %v", err)
		}
		f, err := store.CompleteUploadAndCreateFile(ctx, upID, uuid.NewString(), "sha-"+name, size)
		if err != nil {
			t.Fatalf("完成上傳失敗: %v", err)
		}
		return f
	}

	videoFile := uploadAndComplete("709599.mov480.mp4", videoSize)
	uploadAndComplete("magicquill (10).png", img1Size)
	uploadAndComplete("未命名設計 (2).png", img2Size)

	totalThree := videoSize + img1Size + img2Size
	assertDriveUsage(t, store, driveID, totalThree, 0, 0, 0)

	// 驗證 GetUserByID 亦正確彙總使用者已用容量
	user, err := store.GetUserByID(ctx, userID)
	if err != nil {
		t.Fatalf("查詢使用者失敗: %v", err)
	}
	if user.StorageUsedByte != totalThree {
		t.Fatalf("GetUserByID storage_used_bytes 不符: got=%d want=%d", user.StorageUsedByte, totalThree)
	}

	// 2. 複製檔案（直接呼叫 CreateFile）必須同步增加 used_bytes，刪除複本後精確恢復
	copyID := uuid.NewString()
	if err := store.CreateFile(ctx, &domain.FileNode{
		ID:        copyID,
		DriveID:   driveID,
		Name:      "複本 - 709599.mov480.mp4",
		IsDir:     false,
		MimeType:  "video/mp4",
		SizeBytes: videoSize,
		ObjectID:  videoFile.ObjectID,
		SHA256:    videoFile.SHA256,
		CreatedBy: userID,
	}); err != nil {
		t.Fatalf("建立複製檔案失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, totalThree+videoSize, 0, 0, 0)

	if _, err := store.PermanentDeleteFile(ctx, copyID); err != nil {
		t.Fatalf("永久刪除複本失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, totalThree, 0, 0, 0)

	// 3. 同名覆蓋產生歷史版本，再永久刪除時 version_bytes 必須同步扣除
	const newVideoSize = int64(2000000)
	replaced := uploadAndComplete("709599.mov480.mp4", newVideoSize)
	assertDriveUsage(t, store, driveID, newVideoSize+img1Size+img2Size, 0, 0, videoSize)

	if _, err := store.PermanentDeleteFile(ctx, replaced.ID); err != nil {
		t.Fatalf("永久刪除含版本檔案失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, img1Size+img2Size, 0, 0, 0)
}

func TestDriveUsage_FolderTrashRestoreDeleteAndReconcile(t *testing.T) {
	ctx := context.Background()
	store, userID, _, driveID := setupTestStoreWithDrive(t, 100*1024*1024)

	folderID := uuid.NewString()
	if err := store.CreateFile(ctx, &domain.FileNode{
		ID:        folderID,
		DriveID:   driveID,
		Name:      "影片資料夾",
		IsDir:     true,
		MimeType:  "inode/directory",
		CreatedBy: userID,
	}); err != nil {
		t.Fatalf("建立資料夾失敗: %v", err)
	}

	const childSize = int64(5242880)
	if err := store.CreateFile(ctx, &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   driveID,
		ParentID:  folderID,
		Name:      "clip.mp4",
		IsDir:     false,
		MimeType:  "video/mp4",
		SizeBytes: childSize,
		ObjectID:  uuid.NewString(),
		SHA256:    "sha-clip",
		CreatedBy: userID,
	}); err != nil {
		t.Fatalf("建立資料夾子檔案失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, childSize, 0, 0, 0)

	// 移至垃圾桶：資料夾內子檔案應計入 trash_bytes
	if err := store.TrashFile(ctx, folderID, true); err != nil {
		t.Fatalf("資料夾移至垃圾桶失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, 0, 0, childSize, 0)

	// 還原：資料夾內子檔案應計回 used_bytes
	if err := store.TrashFile(ctx, folderID, false); err != nil {
		t.Fatalf("還原資料夾失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, childSize, 0, 0, 0)

	// 模擬歷史資料漂移：手動將 drives.used_bytes 改成錯誤數字，驗證 ReconcileAllDriveUsage 自動修正
	if _, err := store.db.SQL.ExecContext(ctx, `UPDATE drives SET used_bytes = 123, reserved_bytes = 999 WHERE id = ?`, driveID); err != nil {
		t.Fatalf("模擬漂移失敗: %v", err)
	}
	if err := store.ReconcileAllDriveUsage(ctx); err != nil {
		t.Fatalf("校準所有硬碟容量失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, childSize, 0, 0, 0)

	// 永久刪除資料夾：底下子檔案應連帶刪除且容量歸零
	if _, err := store.PermanentDeleteFile(ctx, folderID); err != nil {
		t.Fatalf("永久刪除資料夾失敗: %v", err)
	}
	assertDriveUsage(t, store, driveID, 0, 0, 0, 0)
}
