package replication_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/replication"
	"github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

type fakeReplicaNode struct {
	pulled []protocol.PullObjectRequest
}

func (f *fakeReplicaNode) CreateUpload(context.Context, protocol.UploadRequest) error   { return nil }
func (f *fakeReplicaNode) CreateArchive(context.Context, protocol.ArchiveRequest) error { return nil }
func (f *fakeReplicaNode) SaveInline(context.Context, protocol.SaveInlineObjectRequest) (protocol.SaveInlineObjectResult, error) {
	return protocol.SaveInlineObjectResult{}, nil
}
func (f *fakeReplicaNode) DeleteObject(context.Context, string) error               { return nil }
func (f *fakeReplicaNode) VerifyObject(context.Context, string) error               { return nil }
func (f *fakeReplicaNode) GetStats(context.Context) (protocol.NodeStats, error)     { return protocol.NodeStats{}, nil }
func (f *fakeReplicaNode) CancelJob(context.Context, string) error                  { return nil }
func (f *fakeReplicaNode) PullObject(_ context.Context, req protocol.PullObjectRequest) error {
	f.pulled = append(f.pulled, req)
	return nil
}

type fakeResolver struct{ c protocol.NodeClient }

func (r fakeResolver) ClientForNode(string) (protocol.NodeClient, error) { return r.c, nil }

func TestReplicationToggleAndPullSync(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "panel.db"), 5000)
	if err != nil {
		t.Fatalf("開啟資料庫失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-1", Name: "主節點", PublicURL: "https://n1.test", Status: domain.NodeStatusOnline, IsLocal: true, CreatedAt: now, UpdatedAt: now})
	_ = store.CreateNode(ctx, &domain.Node{ID: "node-2", Name: "備援節點", PublicURL: "https://n2.test", Status: domain.NodeStatusOnline, CreatedAt: now, UpdatedAt: now})

	featMgr := features.NewManager(store)
	targetNode := &fakeReplicaNode{}
	signer, err := security.NewTokenSigner("master-secret-at-least-16-bytes")
	if err != nil {
		t.Fatalf("建立簽章器失敗: %v", err)
	}
	svc := replication.NewService(
		store,
		featMgr,
		fakeResolver{c: targetNode},
		signer,
		func(n *domain.Node) string { return n.PublicURL },
		nil,
	)

	// 1. 預設關閉時不應排程任何副本
	if n, err := svc.ScheduleObject(ctx, "obj-1", "node-1"); err != nil || n != 0 {
		t.Fatalf("副本開關關閉時不應排程，實際 n=%d err=%v", n, err)
	}

	// 2. 開啟多節點副本同步（副本數=2）
	s := featMgr.Get(ctx)
	s.Storage.ReplicationEnabled = true
	s.Storage.ReplicationFactor = 2
	if _, err := featMgr.Save(ctx, s, false, false); err != nil {
		t.Fatalf("儲存設定失敗: %v", err)
	}

	n, err := svc.ScheduleObject(ctx, "obj-1", "node-1")
	if err != nil || n != 1 {
		t.Fatalf("應排程 1 個備援副本，實際 n=%d err=%v", n, err)
	}

	synced := svc.ProcessPending(ctx, 10)
	if synced != 1 || len(targetNode.pulled) != 1 || targetNode.pulled[0].ObjectID != "obj-1" {
		t.Fatalf("副本同步結果異常: synced=%d pulled=%+v", synced, targetNode.pulled)
	}
}
