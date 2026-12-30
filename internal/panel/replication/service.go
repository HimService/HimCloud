package replication

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// NodeResolver 抽象取得指定節點的 NodeClient。
type NodeResolver interface {
	ClientForNode(nodeID string) (protocol.NodeClient, error)
}

// Service 負責多節點非同步副本同步（Node-to-Node 直接串流拉取，Panel 不經手大檔）。
// 完整受管理員後台 storage.replication_enabled 與 storage.replication_factor 開關與參數控管。
type Service struct {
	store       domain.FullStore
	featMgr     *features.Manager
	nodeRes     NodeResolver
	signer      *security.TokenSigner
	nodeBaseURL func(node *domain.Node) string
	logger      *slog.Logger
}

// NewService 建立多節點副本同步服務。
func NewService(
	store domain.FullStore,
	featMgr *features.Manager,
	nodeRes NodeResolver,
	signer *security.TokenSigner,
	nodeBaseURL func(node *domain.Node) string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       store,
		featMgr:     featMgr,
		nodeRes:     nodeRes,
		signer:      signer,
		nodeBaseURL: nodeBaseURL,
		logger:      logger,
	}
}

// ScheduleObject 依設定的副本數量為新寫入物件排程異地節點副本任務。
func (s *Service) ScheduleObject(ctx context.Context, objectID, sourceNodeID string) (int, error) {
	cfg := s.featMgr.Get(ctx).Storage
	if !cfg.ReplicationEnabled {
		return 0, nil
	}
	needed := cfg.ReplicationFactor - 1
	if needed <= 0 {
		return 0, nil
	}
	nodes, err := s.store.ListNodes(ctx)
	if err != nil {
		return 0, err
	}
	scheduled := 0
	for _, n := range nodes {
		if scheduled >= needed {
			break
		}
		if n.ID == sourceNodeID || n.Status != domain.NodeStatusOnline || n.MaintenanceMode {
			continue
		}
		if err := s.store.UpsertReplica(ctx, &domain.ReplicaRecord{
			ID:           uuid.NewString(),
			ObjectID:     objectID,
			SourceNodeID: sourceNodeID,
			TargetNodeID: n.ID,
			Status:       "pending",
			UpdatedAt:    time.Now().UTC(),
		}); err == nil {
			scheduled++
		}
	}
	return scheduled, nil
}

// ProcessPending 執行佇列中的待同步副本任務（透過 Node-to-Node PullObject 串流複製）。
func (s *Service) ProcessPending(ctx context.Context, batchSize int) int {
	if !s.featMgr.Get(ctx).Storage.ReplicationEnabled {
		return 0
	}
	pending, err := s.store.ListPendingReplicas(ctx, batchSize)
	if err != nil || len(pending) == 0 {
		return 0
	}
	synced := 0
	for _, rec := range pending {
		if err := s.syncSingle(ctx, rec); err != nil {
			rec.Status = "failed"
			rec.LastError = err.Error()
		} else {
			rec.Status = "synced"
			rec.LastError = ""
			synced++
		}
		rec.UpdatedAt = time.Now().UTC()
		_ = s.store.UpsertReplica(ctx, &rec)
	}
	return synced
}

func (s *Service) syncSingle(ctx context.Context, rec domain.ReplicaRecord) error {
	srcNode, err := s.store.GetNodeByID(ctx, rec.SourceNodeID)
	if err != nil {
		return fmt.Errorf("找不到來源節點: %w", err)
	}
	targetClient, err := s.nodeRes.ClientForNode(rec.TargetNodeID)
	if err != nil {
		return fmt.Errorf("目標副本節點離線: %w", err)
	}
	srcBase := strings.TrimRight(s.nodeBaseURL(srcNode), "/")
	tok, err := s.signer.Sign(security.TransferClaims{
		Scope:  security.ScopeDownload,
		FileID: rec.ObjectID,
		NodeID: srcNode.ID,
	}, 15*time.Minute)
	if err != nil {
		return err
	}
	srcURL := fmt.Sprintf("%s/node/api/v1/objects/%s/download?token=%s", srcBase, url.PathEscape(rec.ObjectID), url.QueryEscape(tok))
	return targetClient.PullObject(ctx, protocol.PullObjectRequest{
		ObjectID:  rec.ObjectID,
		SourceURL: srcURL,
	})
}
