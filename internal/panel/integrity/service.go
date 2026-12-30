package integrity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/notifier"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

// NodeResolver 抽象取得指定節點的 NodeClient。
type NodeResolver interface {
	ClientForNode(nodeID string) (protocol.NodeClient, error)
}

// Service 負責執行 Bit-Rot SHA-256 巡檢與孤兒實體物件垃圾回收（Orphan GC）。
type Service struct {
	store    domain.FullStore
	featMgr  *features.Manager
	nodeRes  NodeResolver
	notifier *notifier.Service
	logger   *slog.Logger
}

// NewService 建立物件完整性巡檢服務。
func NewService(store domain.FullStore, featMgr *features.Manager, nodeRes NodeResolver, notifySvc *notifier.Service, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:    store,
		featMgr:  featMgr,
		nodeRes:  nodeRes,
		notifier: notifySvc,
		logger:   logger,
	}
}

// RunScrub 對指定節點（若為空則掃描所有在線節點）執行 SHA-256 Bit-Rot 校驗。
// manual=false 表示由背景排程觸發，會檢查 scrub_enabled 開關；manual=true 允許管理員主動測試執行。
func (s *Service) RunScrub(ctx context.Context, nodeID string, manual bool) ([]domain.IntegrityRun, error) {
	cfg := s.featMgr.Get(ctx)
	if !manual && !cfg.Integrity.ScrubEnabled {
		return nil, nil
	}
	targets, err := s.resolveNodes(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	runs := make([]domain.IntegrityRun, 0, len(targets))
	for _, n := range targets {
		nc, err := s.nodeRes.ClientForNode(n.ID)
		if err != nil {
			continue
		}
		ic, ok := nc.(protocol.NodeIntegrityClient)
		if !ok {
			continue
		}
		started := time.Now().UTC()
		refs, err := s.store.ListNodeObjectRefs(ctx, n.ID, 5000)
		if err != nil {
			return runs, err
		}
		checked := 0
		corrupted := 0
		var broken []string
		seen := make(map[string]struct{}, len(refs))
		for _, ref := range refs {
			if _, dup := seen[ref.ObjectID]; dup {
				continue
			}
			seen[ref.ObjectID] = struct{}{}
			checked++
			actualHash, _, hErr := ic.HashObject(ctx, ref.ObjectID)
			if hErr != nil {
				corrupted++
				broken = append(broken, fmt.Sprintf("%s(遺失/無法讀取:%v)", ref.FileName, hErr))
				continue
			}
			if !strings.EqualFold(actualHash, ref.SHA256) {
				corrupted++
				broken = append(broken, fmt.Sprintf("%s(雜湊不符)", ref.FileName))
			}
		}
		detail := fmt.Sprintf("已校驗 %d 個唯一物件，異常 %d 筆", checked, corrupted)
		if len(broken) > 0 {
			limit := len(broken)
			if limit > 10 {
				limit = 10
			}
			detail += "：" + strings.Join(broken[:limit], "、")
		}
		run := domain.IntegrityRun{
			ID:             uuid.NewString(),
			NodeID:         n.ID,
			Kind:           "scrub",
			CheckedCount:   checked,
			CorruptedCount: corrupted,
			Detail:         detail,
			StartedAt:      started,
			FinishedAt:     time.Now().UTC(),
		}
		_ = s.store.CreateIntegrityRun(ctx, &run)
		runs = append(runs, run)

		if corrupted > 0 && s.notifier != nil && cfg.Notifications.NotifyOnIntegrityError {
			_ = s.notifier.Notify(ctx, notifier.Event{
				Type:    "integrity_error",
				Title:   fmt.Sprintf("節點 %s Bit-Rot 巡檢發現 %d 個異常物件", n.Name, corrupted),
				Message: detail,
			})
		}
	}
	return runs, nil
}

// RunOrphanGC 掃描指定節點磁碟上的孤兒物件（資料庫檔案與歷史版本皆無引用），超過保護期者安全刪除。
func (s *Service) RunOrphanGC(ctx context.Context, nodeID string, dryRun, manual bool) ([]domain.IntegrityRun, error) {
	cfg := s.featMgr.Get(ctx)
	if !manual && !cfg.Integrity.OrphanGCEnabled {
		return nil, nil
	}
	targets, err := s.resolveNodes(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	graceCutoff := time.Now().UTC().Add(-time.Duration(cfg.Integrity.OrphanGCGraceHours) * time.Hour)

	runs := make([]domain.IntegrityRun, 0, len(targets))
	for _, n := range targets {
		nc, err := s.nodeRes.ClientForNode(n.ID)
		if err != nil {
			continue
		}
		ic, ok := nc.(protocol.NodeIntegrityClient)
		if !ok {
			continue
		}
		started := time.Now().UTC()
		diskObjs, err := ic.ListObjects(ctx)
		if err != nil {
			return runs, err
		}
		refs, err := s.store.ListAllReferencedObjectIDsByNode(ctx, n.ID)
		if err != nil {
			return runs, err
		}

		orphansFound := 0
		orphansDeleted := 0
		var freed int64
		for _, obj := range diskObjs {
			if _, referenced := refs[obj.ObjectID]; referenced {
				continue
			}
			// 保護期內的新物件跳過，避免與正在轉正的上傳流程產生競爭條件
			if cfg.Integrity.OrphanGCGraceHours > 0 && obj.ModTime.After(graceCutoff) {
				continue
			}
			orphansFound++
			if dryRun {
				freed += obj.SizeBytes
				continue
			}
			if err := nc.DeleteObject(ctx, obj.ObjectID); err == nil {
				orphansDeleted++
				freed += obj.SizeBytes
			}
		}

		detail := fmt.Sprintf("掃描磁碟 %d 個物件，發現孤兒 %d 個，已清理 %d 個（釋放 %d bytes，dry_run=%v）",
			len(diskObjs), orphansFound, orphansDeleted, freed, dryRun)
		run := domain.IntegrityRun{
			ID:             uuid.NewString(),
			NodeID:         n.ID,
			Kind:           "orphan_gc",
			DryRun:         dryRun,
			CheckedCount:   len(diskObjs),
			OrphansFound:   orphansFound,
			OrphansDeleted: orphansDeleted,
			FreedBytes:     freed,
			Detail:         detail,
			StartedAt:      started,
			FinishedAt:     time.Now().UTC(),
		}
		_ = s.store.CreateIntegrityRun(ctx, &run)
		runs = append(runs, run)
	}
	return runs, nil
}

func (s *Service) resolveNodes(ctx context.Context, nodeID string) ([]domain.Node, error) {
	if strings.TrimSpace(nodeID) != "" {
		n, err := s.store.GetNodeByID(ctx, nodeID)
		if err != nil {
			return nil, errors.New("找不到指定節點")
		}
		return []domain.Node{*n}, nil
	}
	return s.store.ListNodes(ctx)
}
