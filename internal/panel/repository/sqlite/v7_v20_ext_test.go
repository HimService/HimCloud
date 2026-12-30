package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
)

func TestV20TagsFTS5OIDCPasskeyReplicas(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	_ = store.CreateUser(ctx, &domain.User{
		ID: "u-1", Username: "dave", Email: "dave@example.com", PasswordHash: "x", Role: domain.RoleUser, PlanID: "plan-free", IsActive: true, CreatedAt: now, UpdatedAt: now,
	})
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-1", Name: "local", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateDrive(ctx, &domain.Drive{ID: "drv-1", OwnerUserID: "u-1", NodeID: "node-1", Name: "主硬碟", QuotaBytes: 1 << 30, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateFile(ctx, &domain.FileNode{
		ID: "f-1", DriveID: "drv-1", Name: "architecture.md", SizeBytes: 100, CreatedBy: "u-1", CreatedAt: now, UpdatedAt: now,
	})

	// 1. 標籤
	if err := store.AddFileTag(ctx, &domain.FileTag{FileID: "f-1", UserID: "u-1", Tag: "重要", Color: "#ef4444"}); err != nil {
		t.Fatalf("新增標籤失敗: %v", err)
	}
	tags, err := store.ListUserTags(ctx, "u-1")
	if err != nil || len(tags) != 1 || tags[0] != "重要" {
		t.Fatalf("查詢標籤異常: %v %v", tags, err)
	}

	// 2. FTS5 全文檢索
	if err := store.IndexFileText(ctx, "f-1", "drv-1", "architecture.md", "MyCloud distributed storage zero CGO"); err != nil {
		t.Fatalf("建立 FTS5 索引失敗: %v", err)
	}
	hits, err := store.SearchFilesFTS(ctx, "u-1", "distributed", 10)
	if err != nil || len(hits) != 1 || hits[0].FileID != "f-1" {
		t.Fatalf("FTS5 搜尋結果異常: %v %v", hits, err)
	}
	// 其他使用者不應搜到 u-1 的私密檔案
	otherHits, err := store.SearchFilesFTS(ctx, "u-other", "distributed", 10)
	if err != nil || len(otherHits) != 0 {
		t.Fatalf("不應洩漏其他使用者的 FTS5 結果: %v", otherHits)
	}

	// 3. OIDC & Passkey
	if err := store.BindOIDCIdentity(ctx, &domain.OIDCIdentity{UserID: "u-1", Issuer: "https://idp.test", Subject: "sub-123", Email: "dave@example.com"}); err != nil {
		t.Fatalf("綁定 OIDC 失敗: %v", err)
	}
	uid, err := store.FindUserIDByOIDC(ctx, "https://idp.test", "sub-123")
	if err != nil || uid != "u-1" {
		t.Fatalf("查詢 OIDC 失敗: uid=%s err=%v", uid, err)
	}
	if err := store.SavePasskey(ctx, &domain.PasskeyCredential{UserID: "u-1", Name: "MacBook TouchID", CredentialID: "cred-abc", PublicKeyB64: "pk-xyz"}); err != nil {
		t.Fatalf("儲存 Passkey 失敗: %v", err)
	}
	pks, err := store.ListPasskeysByUser(ctx, "u-1")
	if err != nil || len(pks) != 1 {
		t.Fatalf("查詢 Passkey 失敗: %v %v", pks, err)
	}

	// 4. Multi-Node Replicas
	if err := store.UpsertReplica(ctx, &domain.ReplicaRecord{ObjectID: "obj-1", SourceNodeID: "node-1", TargetNodeID: "node-2", Status: "pending"}); err != nil {
		t.Fatalf("建立副本紀錄失敗: %v", err)
	}
	pending, err := store.ListPendingReplicas(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("查詢待同步副本失敗: %v %v", pending, err)
	}
}
