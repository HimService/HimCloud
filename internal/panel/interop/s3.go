package interop

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// NodeClientResolver 讓 S3Handler 透過統一抽象取得本機或遠端節點客戶端，避免本機／遠端行為不一致。
type NodeClientResolver interface {
	ClientForNode(nodeID string) (protocol.NodeClient, error)
}

const (
	// maxS3InlineLocalBytes 為本機節點單次 S3 PUT 上限（64 MiB）。
	maxS3InlineLocalBytes = 64 * 1024 * 1024
	// maxS3InlineRemoteBytes 為遠端節點透過 WSS 控制通道單次 S3 PUT 上限（8 MiB，超過建議改用分片上傳 API）。
	maxS3InlineRemoteBytes = 8 * 1024 * 1024
)

// S3Handler 提供 S3 相容物件介面子集 (/s3/{driveId}/{key})，
// 讓 Pterodactyl 備份腳本與相容工具能以 API Key 直接 PUT / GET / DELETE 備份檔至 MyCloud。
type S3Handler struct {
	store        domain.FullStore
	signer       *security.TokenSigner
	nodeResolver NodeClientResolver
	featMgr      *features.Manager
	nodeBaseURL  func(node *domain.Node) string
}

// SetFeatureManager 注入管理員功能開關管理器。
func (h *S3Handler) SetFeatureManager(m *features.Manager) {
	h.featMgr = m
}

// NewS3Handler 建立 S3 相容介面處理器。
func NewS3Handler(store domain.FullStore, signer *security.TokenSigner, nodeResolver NodeClientResolver, nodeBaseURL func(node *domain.Node) string) *S3Handler {
	return &S3Handler{
		store:        store,
		signer:       signer,
		nodeResolver: nodeResolver,
		nodeBaseURL:  nodeBaseURL,
	}
}

func (h *S3Handler) authenticate(r *http.Request) (*domain.User, *domain.APIKey, bool) {
	// 僅接受 Authorization: Bearer 標頭，禁止透過 URL 查詢參數傳遞長效 API Key 以免外洩於存取日誌
	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	rawKey := ""
	if strings.HasPrefix(authHeader, "Bearer mc_") {
		rawKey = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	}
	if rawKey == "" {
		return nil, nil, false
	}
	apiKey, err := h.store.GetAPIKeyByHash(r.Context(), security.SHA256Hex(rawKey))
	if err != nil || apiKey.IsExpired(time.Now().UTC()) || !apiKey.HasScope("s3") {
		return nil, nil, false
	}
	user, err := h.store.GetUserByID(r.Context(), apiKey.UserID)
	if err != nil || !user.IsActive {
		return nil, nil, false
	}
	p, err := h.store.GetPlanByID(r.Context(), user.PlanID)
	if err != nil || p.Policy.DisableS3 {
		return nil, nil, false
	}
	_ = h.store.TouchAPIKey(r.Context(), apiKey.ID, time.Now().UTC())
	return user, apiKey, true
}

// ServeHTTP 處理 /s3/{bucket}/* 請求（bucket 對應 driveId）。
func (h *S3Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.featMgr != nil && !h.featMgr.Get(r.Context()).Security.S3Enabled {
		http.Error(w, "管理員目前已停用 S3 相容介面", http.StatusForbidden)
		return
	}
	user, apiKey, ok := h.authenticate(r)
	if !ok {
		http.Error(w, "Unauthorized: 請提供有效且具備 s3 權限的 API Key (Authorization: Bearer mc_...)", http.StatusUnauthorized)
		return
	}

	driveID := chi.URLParam(r, "bucket")
	key := strings.Trim(chi.URLParam(r, "*"), "/")
	if driveID == "" {
		http.Error(w, "缺少 bucket (driveId)", http.StatusBadRequest)
		return
	}
	if !apiKey.AllowsDrive(driveID) {
		http.Error(w, "Forbidden: 此 API Key 無權存取指定硬碟", http.StatusForbidden)
		return
	}

	drive, err := h.store.GetDriveByID(r.Context(), driveID)
	if err != nil || (drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	// 標準 S3 擴充（ListObjectsV2 與 Multipart Upload），受管理後台 s3_sigv4_enabled 開關控管
	sigV4Enabled := h.featMgr != nil && h.featMgr.Get(r.Context()).Security.S3SigV4Enabled
	if key == "" {
		if r.Method == http.MethodGet && sigV4Enabled {
			h.handleListObjectsV2(w, r, drive)
			return
		}
		http.Error(w, "缺少 object key（或請於管理後台啟用標準 S3 ListObjectsV2）", http.StatusBadRequest)
		return
	}
	if sigV4Enabled && h.handleMultipart(w, r, user, drive, key) {
		return
	}

	switch r.Method {
	case http.MethodPut:
		if h.nodeResolver == nil {
			http.Error(w, "節點服務未就緒", http.StatusServiceUnavailable)
			return
		}
		node, err := h.store.GetNodeByID(r.Context(), drive.NodeID)
		if err != nil {
			http.Error(w, "找不到硬碟對應的儲存節點", http.StatusServiceUnavailable)
			return
		}
		if node.MaintenanceMode || node.Status == domain.NodeStatusDisabled {
			http.Error(w, "儲存節點目前處於維護或停用狀態", http.StatusServiceUnavailable)
			return
		}
		nodeClient, err := h.nodeResolver.ClientForNode(drive.NodeID)
		if err != nil {
			http.Error(w, "目標儲存節點目前離線或無法連線", http.StatusServiceUnavailable)
			return
		}
		plan, e := h.store.GetPlanByID(r.Context(), user.PlanID)
		if e != nil {
			http.Error(w, "方案讀取失敗", 503)
			return
		}
		maxBytes := int64(maxS3InlineRemoteBytes)
		if node.IsLocal {
			maxBytes = int64(maxS3InlineLocalBytes)
		}
		if plan.MaxFileSizeGB > 0 {
			maxBytes = min(maxBytes, plan.MaxFileSizeGB<<30)
		}
		if plan.Policy.MonthlyGB > 0 {
			up, down, e := h.store.GetMonthlyUsage(r.Context(), user.ID, time.Now().UTC().Format("2006-01"))
			if e != nil || up+down >= plan.Policy.MonthlyGB<<30 {
				http.Error(w, "月流量不足", 403)
				return
			}
			maxBytes = min(maxBytes, (plan.Policy.MonthlyGB<<30)-up-down)
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
		if err != nil || int64(len(data)) > maxBytes {
			http.Error(w, fmt.Sprintf("檔案過大或讀取失敗（單次 S3 PUT 上限 %d MiB，大檔請使用分片上傳 API）", maxBytes/(1024*1024)), http.StatusRequestEntityTooLarge)
			return
		}
		if drive.UsedBytes+drive.ReservedBytes+drive.TrashBytes+drive.VersionBytes+int64(len(data)) > drive.QuotaBytes {
			http.Error(w, "硬碟剩餘容量不足", http.StatusInsufficientStorage)
			return
		}
		saved, err := nodeClient.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
			DriveID: drive.ID,
			Data:    data,
		})
		if err != nil {
			http.Error(w, "寫入物件失敗", http.StatusInternalServerError)
			return
		}
		now := time.Now().UTC()
		if err := h.store.CreateFile(r.Context(), &domain.FileNode{
			ID:        uuid.NewString(),
			DriveID:   drive.ID,
			ParentID:  "",
			Name:      strings.ReplaceAll(key, "/", "_"),
			IsDir:     false,
			MimeType:  "application/octet-stream",
			SizeBytes: int64(len(data)),
			ObjectID:  saved.ObjectID,
			SHA256:    saved.SHA256,
			CreatedBy: user.ID,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			_ = nodeClient.DeleteObject(r.Context(), saved.ObjectID)
			http.Error(w, "建立檔案紀錄失敗", http.StatusInternalServerError)
			return
		}
		if err := h.store.AddDailyUsage(r.Context(), user.ID, int64(len(data)), 0); err != nil {
			http.Error(w, "記錄流量用量失敗", http.StatusForbidden)
			return
		}
		w.Header().Set("ETag", `"`+saved.SHA256+`"`)
		w.WriteHeader(http.StatusOK)

	case http.MethodGet, http.MethodHead:
		files, err := h.store.ListFiles(r.Context(), drive.ID, "", false)
		if err != nil {
			http.Error(w, "查詢失敗", http.StatusInternalServerError)
			return
		}
		targetName := strings.ReplaceAll(key, "/", "_")
		var found *domain.FileNode
		for i := range files {
			if files[i].Name == targetName {
				found = &files[i]
				break
			}
		}
		if found == nil {
			http.Error(w, "NoSuchKey", http.StatusNotFound)
			return
		}
		node, err := h.store.GetNodeByID(r.Context(), drive.NodeID)
		if err != nil {
			http.Error(w, "節點無法連線", http.StatusServiceUnavailable)
			return
		}
		plan, e := h.store.GetPlanByID(r.Context(), user.PlanID)
		if e != nil {
			http.Error(w, "方案讀取失敗", 503)
			return
		}
		if r.Method != http.MethodHead && h.store.AddDailyUsage(r.Context(), user.ID, 0, found.SizeBytes) != nil {
			http.Error(w, "本月流量不足或無法記錄用量", 403)
			return
		}
		token, signErr := h.signer.Sign(security.TransferClaims{UserID: user.ID, MaxFiles: plan.Policy.Downloads, MaxBytesPerSec: int64(plan.MaxDownloadMBps) << 20,
			DriveID: drive.ID,
			NodeID:  node.ID,
			FileID:  found.ObjectID,
			Scope:   security.ScopeDownload,
		}, 10*time.Minute)
		if signErr != nil {
			http.Error(w, "簽發下載憑證失敗", http.StatusInternalServerError)
			return
		}
		redirectURL := fmt.Sprintf("%s/files/%s/content?token=%s&filename=%s",
			h.nodeBaseURL(node), url.PathEscape(found.ObjectID), url.QueryEscape(token), url.QueryEscape(found.Name))
		http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)

	case http.MethodDelete:
		files, _ := h.store.ListFiles(r.Context(), drive.ID, "", false)
		targetName := strings.ReplaceAll(key, "/", "_")
		for _, f := range files {
			if f.Name == targetName {
				_ = h.store.TrashFile(r.Context(), f.ID, true)
				break
			}
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "MethodNotAllowed", http.StatusMethodNotAllowed)
	}
}
