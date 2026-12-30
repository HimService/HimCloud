package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	// maxArchiveRequestIDs 限制單次 API 請求最多傳入的頂層項目數量。
	maxArchiveRequestIDs = 500
	// maxArchiveEntriesLimit 限制遞迴展開後 ZIP 內最多包含的項目數，防止超大型目錄耗盡資源。
	maxArchiveEntriesLimit = 10000
	// maxArchiveFolderDepth 限制資料夾遞迴最大層數，防止異常資料造成無限遞迴。
	maxArchiveFolderDepth = 64
	// minArchiveTicketTTLSec 封存下載憑證的最短有效秒數（10 分鐘），確保瀏覽器有足夠時間啟動與完成打包串流。
	minArchiveTicketTTLSec = 600
)

var (
	errArchiveTooManyEntries = errors.New("選取範圍包含過多檔案或子資料夾，超過單次 ZIP 打包上限")
	errArchiveDepthExceeded  = errors.New("資料夾層級過深，無法打包下載")
)

type archiveDownloadRequest struct {
	FileIDs     []string `json:"file_ids"`
	ArchiveName string   `json:"archive_name,omitempty"`
}

type archiveCollector struct {
	store      domain.ExtendedStore
	entries    []protocol.ArchiveEntry
	usedPaths  map[string]struct{}
	visitedDir map[string]struct{}
	fileCount  int
	totalBytes int64
}

// handleDownloadArchiveTicket 解析多選檔案／資料夾並遞迴展開目錄樹，向目標 Node 註冊串流 ZIP 封存清單並簽發短效下載連結。
func (s *Server) handleDownloadArchiveTicket(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())

	var req archiveDownloadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的封存下載請求格式")
		return
	}

	// 去除空白與重複 ID，保留使用者原始選取順序
	uniqueIDs := make([]string, 0, len(req.FileIDs))
	seenID := make(map[string]struct{}, len(req.FileIDs))
	for _, rawID := range req.FileIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seenID[id]; dup {
			continue
		}
		seenID[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}

	if len(uniqueIDs) == 0 {
		writeError(w, http.StatusBadRequest, "請至少選擇一個檔案或資料夾")
		return
	}
	if len(uniqueIDs) > maxArchiveRequestIDs {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("單次最多僅能選取 %d 個頂層項目", maxArchiveRequestIDs))
		return
	}

	rootNodes := make([]*domain.FileNode, 0, len(uniqueIDs))
	driveCache := make(map[string]*domain.Drive)
	var targetNodeID string
	var primaryDriveID string

	for _, id := range uniqueIDs {
		fileNode, err := s.extStore.GetFileByID(r.Context(), id)
		if err != nil || fileNode.IsTrashed {
			writeError(w, http.StatusNotFound, "找不到指定的檔案或資料夾，可能已被移至垃圾桶或刪除")
			return
		}

		drive, cached := driveCache[fileNode.DriveID]
		if !cached {
			var member *domain.DriveMember
			drive, member, err = s.resolveDriveAccess(r.Context(), user, fileNode.DriveID)
			if err != nil || (member != nil && !member.CanDownload) {
				writeError(w, http.StatusForbidden, "您沒有下載部分所選項目的權限")
				return
			}
			driveCache[fileNode.DriveID] = drive
		}

		if targetNodeID == "" {
			targetNodeID = drive.NodeID
			primaryDriveID = drive.ID
		} else if drive.NodeID != targetNodeID {
			writeError(w, http.StatusBadRequest, "所選項目橫跨不同儲存節點，請分批下載同一節點內的檔案")
			return
		}

		rootNodes = append(rootNodes, fileNode)
	}

	node, err := s.store.GetNodeByID(r.Context(), targetNodeID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "找不到對應的儲存節點")
		return
	}
	if node.Status == domain.NodeStatusDisabled {
		writeError(w, http.StatusServiceUnavailable, "儲存節點目前已停用，無法打包下載")
		return
	}

	collector := &archiveCollector{
		store:      s.extStore,
		entries:    make([]protocol.ArchiveEntry, 0, len(rootNodes)),
		usedPaths:  make(map[string]struct{}),
		visitedDir: make(map[string]struct{}),
	}

	for _, root := range rootNodes {
		if err := collector.addNode(r.Context(), root, "", 0); err != nil {
			if errors.Is(err, errArchiveTooManyEntries) || errors.Is(err, errArchiveDepthExceeded) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "展開資料夾內容失敗")
			return
		}
	}

	if len(collector.entries) == 0 {
		writeError(w, http.StatusBadRequest, "沒有可打包下載的檔案或資料夾")
		return
	}

	plan, planErr := s.store.GetPlanByID(r.Context(), user.PlanID)
	if planErr != nil || plan == nil || !s.withinTraffic(r.Context(), user, plan.Policy, collector.totalBytes) {
		writeError(w, http.StatusForbidden, "本月流量額度不足")
		return
	}

	archiveName := buildArchiveFilename(req.ArchiveName, rootNodes)
	archiveID := uuid.NewString()

	ttlSec := s.cfg.Transfer.DownloadTicketSec
	if ttlSec < minArchiveTicketTTLSec {
		ttlSec = minArchiveTicketTTLSec
	}
	expiresAt := time.Now().UTC().Add(time.Duration(ttlSec) * time.Second)

	nodeClient, err := s.nodeMgr.ClientForNode(node.ID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "儲存節點目前離線，無法打包下載")
		return
	}
	if err := nodeClient.CreateArchive(r.Context(), protocol.ArchiveRequest{
		ArchiveID: archiveID,
		DriveID:   primaryDriveID,
		FileName:  archiveName,
		Entries:   collector.entries,
		ExpiresAt: expiresAt.Unix(),
	}); err != nil {
		writeError(w, http.StatusBadGateway, "通知儲存節點建立打包清單失敗: "+err.Error())
		return
	}

	token, err := s.signer.Sign(security.TransferClaims{
		UserID:         user.ID,
		MaxFiles:       plan.Policy.Downloads,
		MaxBytesPerSec: int64(plan.MaxDownloadMBps) << 20,
		DriveID:        primaryDriveID,
		NodeID:         node.ID,
		FileID:         archiveID,
		Scope:          security.ScopeDownload,
	}, time.Duration(ttlSec)*time.Second)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "簽發打包下載憑證失敗")
		return
	}

	nodeBaseURL := s.resolveNodeBaseURL(node)
	signedURL := fmt.Sprintf("%s/archives/%s/download?token=%s&filename=%s",
		nodeBaseURL,
		url.PathEscape(archiveID),
		url.QueryEscape(token),
		url.QueryEscape(archiveName),
	)
	statusURL := fmt.Sprintf("%s/archives/%s/status?token=%s",
		nodeBaseURL,
		url.PathEscape(archiveID),
		url.QueryEscape(token),
	)

	if collector.totalBytes > 0 {
		if err := s.fullStore.AddDailyUsage(r.Context(), user.ID, 0, collector.totalBytes); err != nil {
			writeError(w, 403, "本月流量不足或無法記錄用量")
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"url":         signedURL,
		"status_url":  statusURL,
		"archive_id":  archiveID,
		"file_name":   archiveName,
		"file_count":  collector.fileCount,
		"entry_count": len(collector.entries),
		"total_bytes": collector.totalBytes,
		"expires_in":  ttlSec,
	})
}

func (c *archiveCollector) addNode(ctx context.Context, node *domain.FileNode, prefix string, depth int) error {
	if len(c.entries) >= maxArchiveEntriesLimit {
		return errArchiveTooManyEntries
	}
	if depth > maxArchiveFolderDepth {
		return errArchiveDepthExceeded
	}

	safeName := sanitizeArchiveSegment(node.Name)
	if !node.IsDir {
		entryPath := c.allocateUniquePath(prefix, safeName, false)
		c.entries = append(c.entries, protocol.ArchiveEntry{
			Path:      entryPath,
			ObjectID:  node.ObjectID,
			SizeBytes: node.SizeBytes,
			IsDir:     false,
		})
		c.fileCount++
		c.totalBytes += node.SizeBytes
		return nil
	}

	// 防止資料夾循環參照造成無限遞迴
	if _, seen := c.visitedDir[node.ID]; seen {
		return nil
	}
	c.visitedDir[node.ID] = struct{}{}

	dirPath := c.allocateUniquePath(prefix, safeName, true)
	children, err := c.store.ListFiles(ctx, node.DriveID, node.ID, false)
	if err != nil {
		return err
	}

	// 若為空資料夾，寫入目錄項目以便解壓縮時保留完整目錄結構
	if len(children) == 0 {
		c.entries = append(c.entries, protocol.ArchiveEntry{
			Path:  dirPath + "/",
			IsDir: true,
		})
		return nil
	}

	for i := range children {
		child := children[i]
		if child.IsTrashed {
			continue
		}
		if err := c.addNode(ctx, &child, dirPath, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// allocateUniquePath 確保 ZIP 內不存在大小寫不敏感的同名路徑衝突，衝突時自動加上 (1), (2)... 後綴。
func (c *archiveCollector) allocateUniquePath(prefix, name string, isDir bool) string {
	join := func(seg string) string {
		if prefix == "" {
			return seg
		}
		return prefix + "/" + seg
	}

	candidate := join(name)
	key := strings.ToLower(candidate)
	if _, exists := c.usedPaths[key]; !exists {
		c.usedPaths[key] = struct{}{}
		return candidate
	}

	ext := ""
	base := name
	if !isDir {
		ext = path.Ext(name)
		base = strings.TrimSuffix(name, ext)
	}

	for i := 1; ; i++ {
		nextName := fmt.Sprintf("%s (%d)%s", base, i, ext)
		candidate = join(nextName)
		key = strings.ToLower(candidate)
		if _, exists := c.usedPaths[key]; !exists {
			c.usedPaths[key] = struct{}{}
			return candidate
		}
	}
}

// sanitizeArchiveSegment 清除單一檔名／資料夾名稱中的路徑分隔符與控制字元，防止 Zip Slip。
func sanitizeArchiveSegment(name string) string {
	cleaned := strings.TrimSpace(name)
	cleaned = strings.NewReplacer("/", "_", "\\", "_", "\x00", "", "\r", "", "\n", "").Replace(cleaned)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "unnamed"
	}
	return cleaned
}

// buildArchiveFilename 依據使用者傳入名稱或選取項目自動決定友善的 .zip 下載檔名。
func buildArchiveFilename(requested string, roots []*domain.FileNode) string {
	base := strings.TrimSpace(requested)
	if base == "" {
		if len(roots) == 1 {
			base = roots[0].Name
		} else {
			base = fmt.Sprintf("mycloud-files-%s", time.Now().Format("20060102-150405"))
		}
	}
	base = sanitizeArchiveSegment(base)
	if !strings.HasSuffix(strings.ToLower(base), ".zip") {
		base += ".zip"
	}
	return base
}
