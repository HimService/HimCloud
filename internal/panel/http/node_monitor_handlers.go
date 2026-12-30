package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

// handleAdminGetNodeMetrics 回傳指定節點的即時資源指標、連線延遲、60 筆歷史時序資料、承載硬碟與排空任務狀態。
func (s *Server) handleAdminGetNodeMetrics(w http.ResponseWriter, r *http.Request) {
	nodeID := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定的儲存節點")
		return
	}

	var stats protocol.NodeStats
	var latencyMs int64 = -1
	if liveStats, lat, err := s.nodeMgr.MeasureNodeLatency(r.Context(), node.ID); err == nil {
		stats = liveStats
		latencyMs = lat
		s.nodeMgr.RecordMetrics(r.Context(), node.ID, node.Name, node.StorageLimitBytes, liveStats, lat)
	} else if cached, ok := s.nodeMgr.GetLatestStats(node.ID); ok {
		stats = cached
	}

	history := s.nodeMgr.GetMetricsHistory(node.ID)

	// 查詢該節點上承載的硬碟
	allDrives, _ := s.extStore.ListAllDrives(r.Context())
	nodeDrives := make([]domain.Drive, 0)
	driveIDSet := make(map[string]bool)
	for _, d := range allDrives {
		if d.NodeID == node.ID {
			nodeDrives = append(nodeDrives, d)
			driveIDSet[d.ID] = true
		}
	}

	// 查詢近期與此節點硬碟相關的跨節點遷移排空任務
	recentJobs, _ := s.extStore.ListJobs(r.Context(), 50)
	drainJobs := make([]domain.BackgroundJob, 0)
	for _, j := range recentJobs {
		if j.JobType != "migrate_drive" {
			continue
		}
		var payload struct {
			DriveID      string `json:"drive_id"`
			SourceNodeID string `json:"source_node_id"`
			TargetNodeID string `json:"target_node_id"`
		}
		if json.Unmarshal([]byte(j.PayloadJSON), &payload) == nil {
			if payload.SourceNodeID == node.ID || driveIDSet[payload.DriveID] {
				drainJobs = append(drainJobs, j)
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"node":       node,
		"stats":      stats,
		"latency_ms": latencyMs,
		"history":    history,
		"drives":     nodeDrives,
		"drain_jobs": drainJobs,
	})
}

// handleAdminToggleNodeMaintenance 一鍵開啟或關閉節點維護模式（開啟後禁止新上傳與建立新硬碟，現有檔案仍可下載）。
func (s *Server) handleAdminToggleNodeMaintenance(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	nodeID := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定的儲存節點")
		return
	}

	var req struct {
		MaintenanceMode bool `json:"maintenance_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	node.MaintenanceMode = req.MaintenanceMode
	if req.MaintenanceMode {
		node.AllowNewDrives = false
	} else {
		node.AllowNewDrives = true
	}
	node.UpdatedAt = time.Now().UTC()

	if err := s.store.UpdateNode(r.Context(), node); err != nil {
		writeError(w, http.StatusInternalServerError, "更新節點維護狀態失敗")
		return
	}

	stateLabel := "關閉維護模式（恢復寫入服務）"
	if req.MaintenanceMode {
		stateLabel = "開啟維護模式（禁止新檔案寫入，允許現有檔案下載）"
	}

	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Action:     "node.maintenance",
		TargetType: "node",
		TargetID:   node.ID,
		Detail:     fmt.Sprintf("節點 %s：%s", node.Name, stateLabel),
		CreatedAt:  time.Now().UTC(),
	})

	if s.broker != nil {
		s.broker.Publish("node.maintenance", map[string]any{
			"node_id":          node.ID,
			"name":             node.Name,
			"maintenance_mode": node.MaintenanceMode,
		})
	}
	if s.autoSvc != nil {
		_ = s.autoSvc.NotifyDiscord(r.Context(), "MyCloud 節點維護狀態變更", fmt.Sprintf("節點 **%s** 已%s。", node.Name, stateLabel))
	}

	writeJSON(w, http.StatusOK, map[string]any{"node": node})
}

// handleAdminDrainNode 自動開啟節點維護模式，並將該節點上所有硬碟排入跨節點遷移至目標節點。
func (s *Server) handleAdminDrainNode(w http.ResponseWriter, r *http.Request) {
	admin := auth.UserFromContext(r.Context())
	sourceNodeID := chi.URLParam(r, "id")
	sourceNode, err := s.store.GetNodeByID(r.Context(), sourceNodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到來源儲存節點")
		return
	}

	var req struct {
		TargetNodeID string `json:"target_node_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.TargetNodeID) == "" {
		writeError(w, http.StatusBadRequest, "請指定有效的目標節點 ID (target_node_id)")
		return
	}
	req.TargetNodeID = strings.TrimSpace(req.TargetNodeID)
	if req.TargetNodeID == sourceNode.ID {
		writeError(w, http.StatusBadRequest, "目標節點不可與來源節點相同")
		return
	}

	targetNode, err := s.store.GetNodeByID(r.Context(), req.TargetNodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到目標儲存節點")
		return
	}
	if targetNode.MaintenanceMode || targetNode.Status == domain.NodeStatusDisabled {
		writeError(w, http.StatusBadRequest, "目標節點目前處於維護或停用狀態，無法接收遷移硬碟")
		return
	}

	// 1. 先將來源節點切入維護模式，防止排空期間又有新檔案寫入
	if !sourceNode.MaintenanceMode {
		sourceNode.MaintenanceMode = true
		sourceNode.AllowNewDrives = false
		sourceNode.UpdatedAt = time.Now().UTC()
		_ = s.store.UpdateNode(r.Context(), sourceNode)
	}

	// 2. 找出該節點承載的所有硬碟，逐一排入 migrate_drive 背景任務
	allDrives, err := s.extStore.ListAllDrives(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取節點硬碟清單失敗")
		return
	}

	queuedJobs := make([]*domain.BackgroundJob, 0)
	for _, d := range allDrives {
		if d.NodeID != sourceNode.ID {
			continue
		}
		payloadRaw, _ := json.Marshal(map[string]string{
			"drive_id":       d.ID,
			"drive_name":     d.Name,
			"source_node_id": sourceNode.ID,
			"target_node_id": targetNode.ID,
		})
		job := &domain.BackgroundJob{
			ID:          uuid.NewString(),
			JobType:     "migrate_drive",
			Status:      "pending",
			PayloadJSON: string(payloadRaw),
			Progress:    0,
		}
		if err := s.extStore.CreateJob(r.Context(), job); err == nil {
			queuedJobs = append(queuedJobs, job)
		}
	}

	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     admin.ID,
		Action:     "node.drain",
		TargetType: "node",
		TargetID:   sourceNode.ID,
		Detail:     fmt.Sprintf("啟動節點 %s 排空遷移至 %s（共排入 %d 顆硬碟）", sourceNode.Name, targetNode.Name, len(queuedJobs)),
		CreatedAt:  time.Now().UTC(),
	})

	if s.autoSvc != nil {
		_ = s.autoSvc.NotifyDiscord(
			r.Context(),
			"MyCloud 節點排空遷移已啟動",
			fmt.Sprintf("來源節點 **%s** 已進入維護模式，並將 **%d 顆硬碟** 排入遷移至 **%s**。", sourceNode.Name, len(queuedJobs), targetNode.Name),
		)
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"source_node":  sourceNode,
		"target_node":  targetNode,
		"queued_count": len(queuedJobs),
		"jobs":         queuedJobs,
	})
}
