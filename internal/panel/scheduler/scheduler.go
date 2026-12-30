package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// Runner 負責執行背景定期維護任務：過期上傳暫存清理、過期垃圾桶清理、定時資料庫備份與跨節點硬碟遷移。
type Runner struct {
	store   domain.FullStore
	nodeMgr *nodes.Manager
	signer  *security.TokenSigner
	autoSvc *automation.Service
	logger  *slog.Logger
}

// NewRunner 建立背景排程執行器。
func NewRunner(store domain.FullStore, nodeMgr *nodes.Manager, signer *security.TokenSigner, autoSvc *automation.Service, logger *slog.Logger) *Runner {
	return &Runner{
		store:   store,
		nodeMgr: nodeMgr,
		signer:  signer,
		autoSvc: autoSvc,
		logger:  logger,
	}
}

// Start 啟動背景排程迴圈，直到 ctx 被取消時安全結束。
func (r *Runner) Start(ctx context.Context) {
	cleanupTicker := time.NewTicker(5 * time.Minute)
	migrateTicker := time.NewTicker(10 * time.Second)
	backupTicker := time.NewTicker(24 * time.Hour)
	defer cleanupTicker.Stop()
	defer migrateTicker.Stop()
	defer backupTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-cleanupTicker.C:
			r.CleanupExpiredUploads(ctx)
			r.CleanupExpiredTrash(ctx, 30*24*time.Hour)
			if err := r.store.ReconcileAllDriveUsage(ctx); err != nil {
				r.logger.Warn("定期校準硬碟容量統計失敗", "error", err)
			}
		case <-migrateTicker.C:
			r.ProcessPendingMigrations(ctx)
		case <-backupTicker.C:
			if r.autoSvc != nil {
				if _, err := r.autoSvc.RunDatabaseBackup(ctx); err != nil {
					r.logger.Warn("定期自動備份失敗", "error", err)
				}
			}
		}
	}
}

// CleanupExpiredUploads 回收所有過期未完成的上傳工作、清理 Node 暫存檔並釋放預留容量。
func (r *Runner) CleanupExpiredUploads(ctx context.Context) int {
	list, err := r.store.ListExpiredUploads(ctx, time.Now().UTC())
	if err != nil {
		r.logger.Warn("查詢過期上傳工作失敗", "error", err)
		return 0
	}
	cleaned := 0
	for _, u := range list {
		if nc, err := r.nodeMgr.ClientForNode(u.NodeID); err == nil {
			_ = nc.CancelJob(ctx, u.ID)
		}
		if err := r.store.FailOrCancelUpload(ctx, u.ID, "expired", "上傳工作已過期並自動釋放預留空間"); err == nil {
			cleaned++
		}
	}
	if cleaned > 0 {
		r.logger.Info("已自動回收過期上傳暫存檔", "count", cleaned)
	}
	return cleaned
}

// CleanupExpiredTrash 依據各使用者所屬方案的 trash_retention_days 自動清理過期垃圾桶檔案；若節點離線則跳過，確保資料安全。
func (r *Runner) CleanupExpiredTrash(ctx context.Context, retention time.Duration) int {
	fallbackDays := int(retention / (24 * time.Hour))
	if fallbackDays <= 0 {
		fallbackDays = 30
	}
	list, err := r.store.ListExpiredTrashByPlan(ctx, time.Now().UTC(), fallbackDays)
	if err != nil {
		return 0
	}
	cleaned := 0
	for _, f := range list {
		drive, err := r.store.GetDriveByID(ctx, f.DriveID)
		if err != nil {
			continue
		}
		if !f.IsDir && f.ObjectID != "" {
			// 先確認資料庫內無其他檔案或歷史版本引用相同實體物件，避免誤刪共用物件導致資料損毀
			referenced, refErr := r.store.OtherReferences(ctx, f.ID, f.ObjectID)
			if refErr != nil {
				continue
			}
			if !referenced {
				nc, err := r.nodeMgr.ClientForNode(drive.NodeID)
				if err != nil {
					// 資料安全原則：Node 離線時絕不貿然刪除資料庫紀錄
					continue
				}
				if err := nc.DeleteObject(ctx, f.ObjectID); err != nil {
					continue
				}
			}
		}
		if _, err := r.store.PermanentDeleteFile(ctx, f.ID); err == nil {
			cleaned++
		}
	}
	return cleaned
}

// ProcessPendingMigrations 執行佇列中的跨節點硬碟遷移任務（Node-to-Node 串流拉取，Panel 不經手大檔）。
func (r *Runner) ProcessPendingMigrations(ctx context.Context) {
	jobs, err := r.store.ListPendingJobsByType(ctx, "migrate_drive")
	if err != nil || len(jobs) == 0 {
		return
	}

	for _, job := range jobs {
		var payload struct {
			DriveID      string `json:"drive_id"`
			TargetNodeID string `json:"target_node_id"`
		}
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			_ = r.store.UpdateJob(ctx, job.ID, "failed", 0, "無效的遷移參數")
			continue
		}
		r.runSingleMigration(ctx, job.ID, payload.DriveID, payload.TargetNodeID)
	}
}

func (r *Runner) runSingleMigration(ctx context.Context, jobID, driveID, targetNodeID string) {
	_ = r.store.UpdateJob(ctx, jobID, "running", 5, "")

	drive, err := r.store.GetDriveByID(ctx, driveID)
	if err != nil {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 0, "找不到來源硬碟")
		return
	}
	if drive.NodeID == targetNodeID {
		_ = r.store.UpdateJob(ctx, jobID, "completed", 100, "")
		return
	}

	srcNode, err := r.store.GetNodeByID(ctx, drive.NodeID)
	if err != nil {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 0, "找不到來源節點")
		return
	}
	dstClient, err := r.nodeMgr.ClientForNode(targetNodeID)
	if err != nil {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 0, "目標節點目前離線")
		return
	}

	files, err := r.store.ListAllFilesInDrive(ctx, driveID)
	if err != nil {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 0, err.Error())
		return
	}

	srcBase := strings.TrimRight(srcNode.PublicURL, "/")
	if srcBase == "" {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 0, "來源節點未設定 PublicURL，無法進行跨節點拉取")
		return
	}

	for i, f := range files {
		if f.ObjectID == "" {
			continue
		}
		token, err := r.signer.Sign(security.TransferClaims{
			DriveID: driveID,
			NodeID:  srcNode.ID,
			FileID:  f.ObjectID,
			Scope:   security.ScopeDownload,
		}, 30*time.Minute)
		if err != nil {
			_ = r.store.UpdateJob(ctx, jobID, "failed", 0, err.Error())
			return
		}
		srcURL := fmt.Sprintf("%s/node/api/v1/files/%s/content?token=%s", srcBase, url.PathEscape(f.ObjectID), url.QueryEscape(token))
		if err := dstClient.PullObject(ctx, protocol.PullObjectRequest{
			ObjectID:       f.ObjectID,
			DriveID:        driveID,
			SourceURL:      srcURL,
			ExpectedSHA256: f.SHA256,
		}); err != nil {
			_ = r.store.UpdateJob(ctx, jobID, "failed", float64(i)*100/float64(maxInt(1, len(files))), err.Error())
			return
		}
		_ = r.store.UpdateJob(ctx, jobID, "running", float64(i+1)*90/float64(maxInt(1, len(files))), "")
	}

	if err := r.store.UpdateDriveNode(ctx, driveID, targetNodeID); err != nil {
		_ = r.store.UpdateJob(ctx, jobID, "failed", 95, err.Error())
		return
	}
	_ = r.store.UpdateJob(ctx, jobID, "completed", 100, "")
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
