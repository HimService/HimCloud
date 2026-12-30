package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	"github.com/mycloud/mycloud/internal/node/preview"
	"github.com/mycloud/mycloud/internal/node/ratelimit"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
	"github.com/mycloud/mycloud/internal/shared/version"
)

// AppVersion 記錄 Node 服務版本號（與 Panel 共用單一版本來源）。
var AppVersion = version.Version

// maxSingleChunkBytes 限制單次分片最大 64 MiB，符合 Cloudflare 100 MB 免費上限並保留安全餘量。
const maxSingleChunkBytes int64 = 64 * 1024 * 1024

// UploadCompleteCallback 當 Node 背景整檔校驗完成或失敗時，回報給 Panel（All-in-One 直接呼叫；遠端可經 WSS）。
type UploadCompleteCallback func(uploadID, objectID, sha256Hex string, sizeBytes int64, verifyErr error)

// UploadProgressCallback 推播背景校驗進度給 SSE。
type UploadProgressCallback func(uploadID string, bytesVerified, totalBytes int64, status string)

// Service 為 MyCloud Node 核心業務層，同時實作 protocol.NodeClient 與 Node 傳輸 HTTP API。
type Service struct {
	vaultMu         sync.Mutex
	downloadLimits  ratelimit.AccountLimits
	uploadLimits    ratelimit.AccountLimits
	mu              sync.RWMutex
	nodeID          string
	nodeName        string
	region          string
	store           *nodedb.Store
	storage         *storage.Manager
	signer          *security.TokenSigner
	logger          *slog.Logger
	activeUploads   atomic.Int64
	activeDownloads atomic.Int64
	maxChunkBytes   int64         // 單次分片上限；>0 表示硬性限制（如 Cloudflare 64 MiB），<=0 表示依該工作 ChunkSize 授權上限（允許整檔直傳）
	verifySem       chan struct{} // 限制同時進行整檔校驗的工作數，保護磁碟 I/O
	onComplete      UploadCompleteCallback
	onProgress      UploadProgressCallback
	archives        *archiveRegistry
	allowedOrigins  map[string]struct{}
	ffmpegPlugin    preview.FFmpegPlugin
}

// New 建立 Node 核心服務。
func New(nodeID, nodeName, region string, store *nodedb.Store, storageMgr *storage.Manager, logger *slog.Logger) *Service {
	return &Service{
		nodeID:        nodeID,
		nodeName:      nodeName,
		region:        region,
		store:         store,
		storage:       storageMgr,
		logger:        logger,
		maxChunkBytes: maxSingleChunkBytes,
		verifySem:     make(chan struct{}, 2), // 預設同時最多 2 個大檔背景校驗
		archives:      newArchiveRegistry(),
	}
}

// SetMaxChunkBytes 設定單次分片接收上限（<=0 表示解除 64 MiB 限制，改依該上傳工作被授權的 ChunkSize 作為上限，適用於 direct/custom 模式）。
func (s *Service) SetMaxChunkBytes(limit int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxChunkBytes = limit
}

// SetFFmpegPlugin 設定節點的 FFmpeg 影片縮圖外掛組態，支援執行期間即時套用。
func (s *Service) SetFFmpegPlugin(plugin preview.FFmpegPlugin) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ffmpegPlugin = plugin
}

func (s *Service) ffmpegConfig() preview.FFmpegPlugin {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ffmpegPlugin
}

// SetAllowedOrigins 設定 Node CORS 允許的來源白名單（例如 Panel 的 PublicURL 與 ALLOWED_ORIGINS）。
// 設定後將嚴格比對白名單（並保留本機開發用 localhost/127.0.0.1），不再盲目反射任意 https:// 來源。
func (s *Service) SetAllowedOrigins(origins []string) {
	m := make(map[string]struct{}, len(origins))
	for _, raw := range origins {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || u.Scheme == "" || u.Host == "" {
			continue
		}
		m[strings.ToLower(u.Scheme+"://"+u.Host)] = struct{}{}
	}
	s.mu.Lock()
	s.allowedOrigins = m
	s.mu.Unlock()
}

// SetSigner 設定用於驗證 Upload Bearer Token 與 Download Signed URL 的簽章器。
func (s *Service) SetSigner(signer *security.TokenSigner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signer = signer
}

// HasSigner 回傳是否已完成簽章器初始化（用於健康檢查判斷節點是否已就緒）。
func (s *Service) HasSigner() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.signer != nil
}

// ApplyConfig 熱套用由 Panel 下發的節點設定快照至記憶體服務與儲存管理器。
// localMinReservedBytes 為本機硬體保護底線，實際保留空間取 max(panel, local)，避免誤設 0 導致系統碟爆滿。
func (s *Service) ApplyConfig(snap *protocol.NodeConfigSnapshot, localMinReservedBytes int64) {
	if snap == nil {
		return
	}
	s.mu.Lock()
	if snap.Name != "" {
		s.nodeName = snap.Name
	}
	if snap.Region != "" {
		s.region = snap.Region
	}
	s.maxChunkBytes = snap.MaxChunkBytes
	s.mu.Unlock()

	if s.storage != nil {
		effectiveReserved := snap.StorageReservedBytes
		if localMinReservedBytes > effectiveReserved {
			effectiveReserved = localMinReservedBytes
		}
		s.storage.UpdateLimits(snap.StorageLimitBytes, effectiveReserved)
	}
	if s.logger != nil {
		s.logger.Info("已熱套用 Panel 節點設定快照",
			"name", snap.Name,
			"region", snap.Region,
			"transfer_mode", snap.TransferMode,
			"max_chunk_bytes", snap.MaxChunkBytes,
			"storage_limit_bytes", snap.StorageLimitBytes,
			"config_version", snap.ConfigVersion,
		)
	}
}

// LoadCachedConfig 於獨立 Node 啟動時優先從 node.db 載入上次同步的節點身分、專屬簽章金鑰與設定快照，
// 讓節點即使在 Panel 短暫維護期間也能先完成初始化（Offline-First）。
func (s *Service) LoadCachedConfig(ctx context.Context, localMinReservedBytes int64) (nodeID string, configVersion int) {
	if s.store == nil {
		return "", 0
	}
	if savedID, ok, err := s.store.GetMeta(ctx, "node_id"); err == nil && ok && savedID != "" {
		s.SetNodeID(savedID)
		nodeID = savedID
	}
	if savedSigning, ok, err := s.store.GetMeta(ctx, "node_signing_secret"); err == nil && ok && savedSigning != "" {
		if signer, err := security.NewNodeTokenSigner(savedSigning); err == nil {
			s.SetSigner(signer)
		}
	}
	if rawSnap, ok, err := s.store.GetMeta(ctx, "node_config_snapshot"); err == nil && ok && rawSnap != "" {
		var snap protocol.NodeConfigSnapshot
		if err := json.Unmarshal([]byte(rawSnap), &snap); err == nil {
			s.ApplyConfig(&snap, localMinReservedBytes)
			configVersion = snap.ConfigVersion
		}
	}
	return nodeID, configVersion
}

// SetCallbacks 註冊上傳完成與校驗進度回呼。
func (s *Service) SetCallbacks(onComplete UploadCompleteCallback, onProgress UploadProgressCallback) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onComplete = onComplete
	s.onProgress = onProgress
}

// RecoverPendingVerifications 於 Node 啟動時自動恢復重啟前尚未完成的背景校驗工作。
func (s *Service) RecoverPendingVerifications(ctx context.Context) {
	list, err := s.store.ListPendingVerifications(ctx)
	if err != nil {
		s.logger.Warn("查詢待恢復校驗工作失敗", "error", err)
		return
	}
	for _, u := range list {
		s.logger.Info("恢復中斷的整檔完整性校驗", "upload_id", u.UploadID)
		go s.runBackgroundVerify(u.UploadID)
	}
}

// SetNodeID 更新本機 Node ID。
func (s *Service) SetNodeID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodeID = id
}

// NodeID 回傳目前節點 ID。
func (s *Service) NodeID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.nodeID
}

// Store 回傳 Node 本機資料庫實例。
func (s *Service) Store() *nodedb.Store {
	return s.store
}

// CreateUpload 在 Node 建立暫存檔並持久化上傳工作（支援斷點續傳與重啟恢復）。
func (s *Service) CreateUpload(ctx context.Context, req protocol.UploadRequest) error {
	if req.ChunkSize <= 0 {
		req.ChunkSize = 16 * 1024 * 1024
	}
	totalChunks := int((req.TotalBytes + req.ChunkSize - 1) / req.ChunkSize)
	if req.TotalBytes == 0 {
		totalChunks = 1
	}

	if err := s.storage.PrepareUploadFile(req.UploadID, req.TotalBytes); err != nil {
		return err
	}

	exp := time.Unix(req.ExpiresAt, 0).UTC()
	if req.ExpiresAt == 0 {
		exp = time.Now().UTC().Add(48 * time.Hour)
	}

	return s.store.CreateUpload(ctx, &nodedb.UploadRecord{
		MirrorURL:   req.MirrorURL,
		UploadID:    req.UploadID,
		DriveID:     req.DriveID,
		FileName:    req.FileName,
		TotalBytes:  req.TotalBytes,
		ChunkSize:   req.ChunkSize,
		TotalChunks: totalChunks,
		Status:      "pending",
		ExpiresAt:   exp,
	})
}

// DeleteObject 刪除實體物件與 Node 紀錄。
func (s *Service) DeleteObject(ctx context.Context, objectID string) error {
	if err := s.storage.DeleteObjectFile(objectID); err != nil {
		return err
	}
	return s.store.DeleteObjectRecord(ctx, objectID)
}

// VerifyObject 串流重算物件 SHA-256 並與紀錄比對，確保實體檔案未損壞。
func (s *Service) VerifyObject(ctx context.Context, objectID string) error {
	obj, err := s.store.GetObject(ctx, objectID)
	if err != nil {
		return fmt.Errorf("找不到物件紀錄: %w", err)
	}
	actual, err := s.storage.VerifyObjectSHA256(objectID)
	if err != nil {
		return err
	}
	if obj.SHA256 != "" && actual != obj.SHA256 {
		return fmt.Errorf("物件完整性校驗失敗: 預期=%s 實際=%s", obj.SHA256, actual)
	}
	return nil
}

// ListObjects 實作 protocol.NodeIntegrityClient，列舉本節點磁碟上的所有實體物件供孤兒 GC 使用。
func (s *Service) ListObjects(_ context.Context) ([]protocol.DiskObject, error) {
	items, err := s.storage.ListDiskObjects()
	if err != nil {
		return nil, err
	}
	out := make([]protocol.DiskObject, 0, len(items))
	for _, it := range items {
		out = append(out, protocol.DiskObject{
			ObjectID:  it.ObjectID,
			SizeBytes: it.SizeBytes,
			ModTime:   it.ModTime,
		})
	}
	return out, nil
}

// HashObject 實作 protocol.NodeIntegrityClient，串流計算單一物件實際 SHA-256 供 Bit-Rot 巡檢使用。
func (s *Service) HashObject(_ context.Context, objectID string) (string, int64, error) {
	return s.storage.ComputeObjectSHA256(objectID)
}

// CancelJob 取消進行中的上傳工作並清理暫存檔。
func (s *Service) CancelJob(ctx context.Context, jobID string) error {
	_ = s.store.UpdateUploadStatus(ctx, jobID, "cancelled", "", "", "已取消")
	return s.storage.RemoveUploadTemp(jobID)
}

// PullObject 由目標 Node 直接從來源 Node Signed URL 串流拉取物件並校驗 SHA-256（Panel 不經手大檔流量）。
func (s *Service) PullObject(ctx context.Context, req protocol.PullObjectRequest) error {
	parsedURL, err := url.Parse(strings.TrimSpace(req.SourceURL))
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return errors.New("無效的跨節點拉取來源網址")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return err
	}
	pullClient := &http.Client{
		Transport: &http.Transport{
			ResponseHeaderTimeout: 30 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := pullClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("跨節點拉取來源連線失敗: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("來源節點回傳非 200 狀態碼: %d", resp.StatusCode)
	}

	tempID := "pull-" + uuid.NewString()
	if err := s.storage.PrepareUploadFile(tempID, 0); err != nil {
		return err
	}
	defer s.storage.RemoveUploadTemp(tempID)

	var offset int64
	buf := make([]byte, 256*1024)
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := s.storage.WriteChunkAt(tempID, offset, buf[:n]); wErr != nil {
				return wErr
			}
			offset += int64(n)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return rErr
		}
	}

	actualSHA, err := s.storage.VerifyTempFileAndPromote(tempID, req.ObjectID, offset, []struct {
		Index  int
		Size   int64
		SHA256 string
	}{{Index: 0, Size: offset, SHA256: ""}}, nil)
	if err != nil {
		return err
	}
	if req.ExpectedSHA256 != "" && actualSHA != req.ExpectedSHA256 {
		_ = s.storage.DeleteObjectFile(req.ObjectID)
		return fmt.Errorf("跨節點拉取物件 SHA-256 不符: 預期=%s 實際=%s", req.ExpectedSHA256, actualSHA)
	}

	return s.store.SaveObject(ctx, &nodedb.ObjectRecord{
		ObjectID:  req.ObjectID,
		DriveID:   req.DriveID,
		SizeBytes: offset,
		SHA256:    actualSHA,
		State:     "active",
	})
}

// SaveInlineObject 直接寫入小型文字／設定檔為正式物件（供線上文字編輯器與 S3 小檔使用）。
func (s *Service) SaveInlineObject(ctx context.Context, driveID string, data []byte) (objectID string, sha256Hex string, err error) {
	tempID := "inline-" + uuid.NewString()
	objectID = uuid.NewString()
	if err := s.storage.PrepareUploadFile(tempID, int64(len(data))); err != nil {
		return "", "", err
	}
	chunkHash, err := s.storage.WriteChunkAt(tempID, 0, data)
	if err != nil {
		_ = s.storage.RemoveUploadTemp(tempID)
		return "", "", err
	}
	finalSHA, err := s.storage.VerifyTempFileAndPromote(tempID, objectID, int64(len(data)), []struct {
		Index  int
		Size   int64
		SHA256 string
	}{{Index: 0, Size: int64(len(data)), SHA256: chunkHash}}, nil)
	if err != nil {
		_ = s.storage.RemoveUploadTemp(tempID)
		return "", "", err
	}
	if err := s.store.SaveObject(ctx, &nodedb.ObjectRecord{
		ObjectID:  objectID,
		DriveID:   driveID,
		SizeBytes: int64(len(data)),
		SHA256:    finalSHA,
		State:     "active",
	}); err != nil {
		return "", "", err
	}
	return objectID, finalSHA, nil
}

// SaveInline 實作 protocol.NodeClient 介面，供 Panel 統一透過 NodeClient 寫入小型物件（本機與遠端行為一致）。
func (s *Service) SaveInline(ctx context.Context, req protocol.SaveInlineObjectRequest) (protocol.SaveInlineObjectResult, error) {
	objectID, shaHex, err := s.SaveInlineObject(ctx, req.DriveID, req.Data)
	if err != nil {
		return protocol.SaveInlineObjectResult{}, err
	}
	return protocol.SaveInlineObjectResult{
		ObjectID: objectID,
		SHA256:   shaHex,
	}, nil
}

// OpenObject 開啟本機儲存節點中的實體物件檔案，供 All-in-One 完整增量備份零網路開銷直讀使用。
func (s *Service) OpenObject(objectID string) (io.ReadCloser, error) {
	f, _, err := s.storage.OpenObject(objectID)
	return f, err
}

// GetStats 收集並回傳節點即時資源與容量統計。
func (s *Service) GetStats(ctx context.Context) (protocol.NodeStats, error) {
	used, trash, version, reserved, err := s.store.SumObjectStats(ctx)
	if err != nil {
		return protocol.NodeStats{}, err
	}

	return s.storage.BuildStats(
		s.NodeID(),
		AppVersion,
		used,
		trash,
		version,
		reserved,
		int(s.activeUploads.Load()),
		int(s.activeDownloads.Load()),
	), nil
}

// Router 回傳 Node 專屬 HTTP 路由（All-in-One 與獨立 Node 共用 /node/api/v1）。
func (s *Service) Router() chi.Router {
	r := chi.NewRouter()
	r.Use(s.corsMiddleware)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":  "ok",
			"service": "mycloud-node",
			"version": AppVersion,
			"node_id": s.NodeID(),
		})
	})

	r.Get("/info", func(w http.ResponseWriter, r *http.Request) {
		// 僅回傳最低限度非敏感識別資訊，避免未認證端點洩漏記憶體配置與詳細容量分佈
		writeJSON(w, http.StatusOK, map[string]any{
			"node_id": s.NodeID(),
			"version": AppVersion,
		})
	})

	// 分片上傳端點（Bearer Token 認證）
	// 固定路徑 /uploads/chunk 搭配 X-Upload-ID / X-Chunk-Index，讓跨網域 Cloudflare Tunnel 只需 1 次 CORS OPTIONS
	// 同時保留舊路徑 /uploads/{id}/chunks/{index} 維持完全向後相容
	r.Put("/uploads/chunk", s.handleUploadChunk)
	r.Put("/uploads/{id}/chunks", s.handleUploadChunk)
	r.Put("/uploads/{id}/chunks/{index}", s.handleUploadChunk)
	r.Get("/uploads/{id}/status", s.handleUploadStatus)
	r.Post("/uploads/{id}/complete", s.handleUploadComplete)
	r.Delete("/uploads/{id}", s.handleUploadCancel)

	// 檔案串流下載與預覽端點（Signed URL Token 認證 + HTTP Range Request）
	r.Put("/protection/mirror", s.serveMirror)
	r.Post("/protection/mirror", s.serveMirror)
	r.Get("/protection/content", s.serveVault)
	r.Get("/files/{objectId}/content", s.handleFileContent)
	r.Head("/files/{objectId}/content", s.handleFileContent)
	r.Get("/files/{objectId}/zip-list", s.handleZipList)
	r.Get("/files/{objectId}/thumbnail", s.handleThumbnail)
	// 多檔／資料夾即時串流 ZIP 封存下載與進度查詢端點（Signed URL Token 認證）
	r.Get("/archives/{archiveId}/download", s.handleArchiveDownload)
	r.Get("/archives/{archiveId}/status", s.handleArchiveStatus)

	return r
}

func (s *Service) isOriginAllowed(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" {
		return true
	}
	normalized := scheme + "://" + strings.ToLower(u.Host)
	s.mu.RLock()
	allowed := s.allowedOrigins
	s.mu.RUnlock()
	if len(allowed) > 0 {
		_, ok := allowed[normalized]
		return ok
	}
	// 若未設定白名單（如獨立測試環境），僅允許 HTTPS 來源
	return scheme == "https"
}

func (s *Service) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			if s.isOriginAllowed(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Chunk-SHA256, X-Upload-ID, X-Chunk-Index, Range")
				w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length, Content-Disposition")
				// 快取跨網域 Preflight 結果 24 小時（Chromium 上限 2 小時），避免 Cloudflare Tunnel 每次分片重複發送 OPTIONS
				w.Header().Set("Access-Control-Max-Age", "86400")
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Service) verifyUploadBearer(r *http.Request, uploadID string) (*security.TransferClaims, error) {
	s.mu.RLock()
	signer := s.signer
	nodeID := s.nodeID
	s.mu.RUnlock()

	if signer == nil {
		return nil, errors.New("節點尚未初始化簽章器")
	}

	authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return nil, errors.New("缺少上傳授權 Bearer Token")
	}
	rawToken := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	claims, err := signer.Verify(rawToken, nodeID, security.ScopeUpload)
	if err != nil {
		return nil, err
	}
	if claims.UploadID == "" || claims.UploadID != uploadID {
		return nil, errors.New("上傳憑證與目標工作 ID 不符")
	}
	return claims, nil
}

// handleUploadChunk 接收單一分片，以串流邊收邊算 SHA-256 並 WriteAt 寫入 .upload 暫存檔指定位移。
func (s *Service) handleUploadChunk(w http.ResponseWriter, r *http.Request) {
	uploadID := strings.TrimSpace(chi.URLParam(r, "id"))
	if uploadID == "" {
		uploadID = strings.TrimSpace(r.Header.Get("X-Upload-ID"))
	}
	indexStr := strings.TrimSpace(chi.URLParam(r, "index"))
	if indexStr == "" {
		indexStr = strings.TrimSpace(r.Header.Get("X-Chunk-Index"))
	}

	claims, err := s.verifyUploadBearer(r, uploadID)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}

	chunkIndex, err := strconv.Atoi(indexStr)
	if err != nil || chunkIndex < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "無效的分片索引"})
		return
	}

	upload, err := s.store.GetUpload(r.Context(), uploadID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到上傳工作"})
		return
	}
	if upload.Status == "completed" || upload.Status == "cancelled" || upload.Status == "expired" {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "此上傳工作已結束，無法寫入分片"})
		return
	}
	if chunkIndex >= upload.TotalChunks {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "分片索引超出範圍"})
		return
	}

	s.activeUploads.Add(1)
	defer s.activeUploads.Add(-1)

	s.mu.RLock()
	chunkLimit := s.maxChunkBytes
	s.mu.RUnlock()
	if chunkLimit <= 0 {
		// direct / custom 模式解除 64 MiB 限制時，仍以 Panel 核發的 upload.ChunkSize 作為安全上限
		chunkLimit = upload.ChunkSize
		if chunkLimit <= 0 {
			chunkLimit = maxSingleChunkBytes
		}
	}

	offset := int64(chunkIndex) * upload.ChunkSize
	// 嚴格計算本分片允許的精確大小，防止客戶端宣告極小 total_bytes 卻寫入巨量分片以繞過配額與流量限制
	var expectedSize int64
	if upload.TotalBytes == 0 {
		if chunkIndex != 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "空檔案僅允許寫入第 0 片"})
			return
		}
		expectedSize = 0
	} else {
		if offset < 0 || offset >= upload.TotalBytes {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "分片位移超出宣告的檔案大小"})
			return
		}
		expectedSize = upload.TotalBytes - offset
		if expectedSize > upload.ChunkSize {
			expectedSize = upload.ChunkSize
		}
	}
	if expectedSize > chunkLimit {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": fmt.Sprintf("單一分片大小超過上限 (%d bytes)", chunkLimit)})
		return
	}

	var bodyReader io.Reader = io.LimitReader(r.Body, expectedSize+1)
	if claims != nil && (claims.MaxFiles > 0 || claims.MaxBytesPerSec > 0) {
		limited, release := s.uploadLimits.Acquire(r.Context(), bodyReader, claims.UserID, uploadID, claims.MaxFiles, claims.MaxBytesPerSec)
		if release == nil {
			writeJSON(w, 429, map[string]any{"error": "已達方案同時傳輸上限"})
			return
		}
		defer release()
		bodyReader = limited
	}

	written, actualHash, err := s.storage.WriteChunkStreamAt(uploadID, offset, bodyReader, expectedSize)
	if err != nil {
		if errors.Is(err, storage.ErrChunkTooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": fmt.Sprintf("分片大小超過預期上限 (%d bytes)", expectedSize)})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if written != expectedSize {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("分片大小與預期不符（預期 %d bytes，實際 %d bytes）", expectedSize, written)})
		return
	}

	expectedHash := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Chunk-SHA256")))
	if expectedHash != "" && expectedHash != actualHash {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":    "分片 SHA-256 校驗失敗，請重傳此分片",
			"expected": expectedHash,
			"actual":   actualHash,
		})
		return
	}

	if upload.MirrorURL != "" {
		if e := sendMirror(r.Context(), upload.MirrorURL, s.storage.UploadTempPath(uploadID), chunkIndex, offset, written, actualHash); e != nil {
			writeJSON(w, 503, map[string]any{"error": "熱備援未確認分塊，請稍後重試"})
			return
		}
	}
	if err := s.store.RecordChunk(r.Context(), uploadID, chunkIndex, written, actualHash); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存分片紀錄失敗"})
		return
	}
	if upload.Status == "pending" {
		_ = s.store.UpdateUploadStatus(r.Context(), uploadID, "uploading", "", "", "")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"upload_id":   uploadID,
		"chunk_index": chunkIndex,
		"size_bytes":  written,
		"sha256":      actualHash,
	})
}

// handleUploadStatus 回傳已完成的分片清單，供瀏覽器斷網續傳使用。
func (s *Service) handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	uploadID := chi.URLParam(r, "id")
	if _, err := s.verifyUploadBearer(r, uploadID); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}

	upload, err := s.store.GetUpload(r.Context(), uploadID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到上傳工作"})
		return
	}
	chunks, err := s.store.ListChunks(r.Context(), uploadID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "無法讀取分片狀態"})
		return
	}

	completedIndices := make([]int, 0, len(chunks))
	var uploadedBytes int64
	for _, c := range chunks {
		completedIndices = append(completedIndices, c.ChunkIndex)
		uploadedBytes += c.SizeBytes
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"upload_id":        upload.UploadID,
		"status":           upload.Status,
		"total_bytes":      upload.TotalBytes,
		"uploaded_bytes":   uploadedBytes,
		"chunk_size":       upload.ChunkSize,
		"total_chunks":     upload.TotalChunks,
		"completed_chunks": completedIndices,
		"object_id":        upload.ObjectID,
		"final_sha256":     upload.FinalSHA256,
		"error_message":    upload.ErrorMessage,
	})
}

// handleUploadComplete 立即回傳 202 Accepted，並於背景執行分片複驗 + 整檔 SHA-256，避免觸發 Cloudflare 120s 逾時。
func (s *Service) handleUploadComplete(w http.ResponseWriter, r *http.Request) {
	uploadID := chi.URLParam(r, "id")
	if _, err := s.verifyUploadBearer(r, uploadID); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}

	upload, err := s.store.GetUpload(r.Context(), uploadID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到上傳工作"})
		return
	}
	if upload.Status == "completed" {
		writeJSON(w, http.StatusOK, map[string]any{
			"upload_id":    upload.UploadID,
			"status":       "completed",
			"object_id":    upload.ObjectID,
			"final_sha256": upload.FinalSHA256,
		})
		return
	}
	if upload.Status == "verifying" {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"upload_id": upload.UploadID,
			"status":    "verifying",
			"message":   "背景完整性校驗進行中",
		})
		return
	}

	chunks, err := s.store.ListChunks(r.Context(), uploadID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "讀取分片列表失敗"})
		return
	}
	if len(chunks) != upload.TotalChunks {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":           "尚有未完成的分片，無法合併驗證",
			"received_chunks": len(chunks),
			"expected_chunks": upload.TotalChunks,
		})
		return
	}

	if err := s.store.UpdateUploadStatus(r.Context(), uploadID, "verifying", "", "", ""); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "更新校驗狀態失敗"})
		return
	}

	go s.runBackgroundVerify(uploadID)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"upload_id": uploadID,
		"status":    "verifying",
		"message":   "所有分片已接收，正在背景進行分片複驗與整檔 SHA-256 校驗",
	})
}

func (s *Service) runBackgroundVerify(uploadID string) {
	s.verifySem <- struct{}{}
	defer func() { <-s.verifySem }()

	ctx := context.Background()
	upload, err := s.store.GetUpload(ctx, uploadID)
	if err != nil {
		return
	}
	chunks, err := s.store.ListChunks(ctx, uploadID)
	if err != nil {
		_ = s.store.UpdateUploadStatus(ctx, uploadID, "failed", "", "", err.Error())
		return
	}

	expected := make([]struct {
		Index  int
		Size   int64
		SHA256 string
	}, len(chunks))
	var sumChunkBytes int64
	for i, c := range chunks {
		expected[i].Index = c.ChunkIndex
		expected[i].Size = c.SizeBytes
		expected[i].SHA256 = c.SHA256
		sumChunkBytes += c.SizeBytes
	}

	objectID := uuid.NewString()
	lastNotify := time.Now()
	s.mu.RLock()
	onProgress := s.onProgress
	onComplete := s.onComplete
	s.mu.RUnlock()

	// 驗證所有分片總和與實體暫存檔大小皆嚴格符合宣告的 TotalBytes
	if sumChunkBytes != upload.TotalBytes {
		sizeErr := fmt.Errorf("分片總大小 (%d) 與宣告檔案大小 (%d) 不符", sumChunkBytes, upload.TotalBytes)
		_ = s.store.UpdateUploadStatus(ctx, uploadID, "failed", "", "", sizeErr.Error())
		if onProgress != nil {
			onProgress(uploadID, 0, upload.TotalBytes, "failed")
		}
		if onComplete != nil {
			onComplete(uploadID, "", "", upload.TotalBytes, sizeErr)
		}
		return
	}
	if st, statErr := os.Stat(s.storage.UploadTempPath(uploadID)); statErr != nil || st.Size() != upload.TotalBytes {
		actualSize := int64(-1)
		if st != nil {
			actualSize = st.Size()
		}
		sizeErr := fmt.Errorf("實體暫存檔大小 (%d) 與宣告檔案大小 (%d) 不符", actualSize, upload.TotalBytes)
		_ = s.store.UpdateUploadStatus(ctx, uploadID, "failed", "", "", sizeErr.Error())
		if onProgress != nil {
			onProgress(uploadID, 0, upload.TotalBytes, "failed")
		}
		if onComplete != nil {
			onComplete(uploadID, "", "", upload.TotalBytes, sizeErr)
		}
		return
	}

	if onProgress != nil {
		onProgress(uploadID, 0, upload.TotalBytes, "verifying")
	}

	finalSHA, err := s.storage.VerifyTempFileAndPromote(uploadID, objectID, upload.ChunkSize, expected, func(readBytes int64) {
		if onProgress != nil && time.Since(lastNotify) > 500*time.Millisecond {
			lastNotify = time.Now()
			onProgress(uploadID, readBytes, upload.TotalBytes, "verifying")
		}
	})
	if err != nil {
		s.logger.Error("背景整檔校驗失敗", "upload_id", uploadID, "error", err)
		_ = s.store.UpdateUploadStatus(ctx, uploadID, "failed", "", "", err.Error())
		if onProgress != nil {
			onProgress(uploadID, 0, upload.TotalBytes, "failed")
		}
		if onComplete != nil {
			onComplete(uploadID, "", "", upload.TotalBytes, err)
		}
		return
	}

	if upload.MirrorURL != "" {
		if e := sendMirror(ctx, upload.MirrorURL, "", -1, 0, 0, finalSHA); e != nil {
			_ = s.store.UpdateUploadStatus(ctx, uploadID, "failed", objectID, finalSHA, e.Error())
			if onComplete != nil {
				onComplete(uploadID, "", "", upload.TotalBytes, e)
			}
			return
		}
	}
	err = s.store.SaveObject(ctx, &nodedb.ObjectRecord{
		ObjectID:  objectID,
		DriveID:   upload.DriveID,
		SizeBytes: upload.TotalBytes,
		SHA256:    finalSHA,
		State:     "active",
	})
	if err == nil {
		err = s.store.UpdateUploadStatus(ctx, uploadID, "completed", objectID, finalSHA, "")
	}
	if err != nil {
		if onComplete != nil {
			onComplete(uploadID, "", "", upload.TotalBytes, err)
		}
		return
	}

	if onProgress != nil {
		onProgress(uploadID, upload.TotalBytes, upload.TotalBytes, "completed")
	}
	if onComplete != nil {
		onComplete(uploadID, objectID, finalSHA, upload.TotalBytes, nil)
	}
}

func (s *Service) handleUploadCancel(w http.ResponseWriter, r *http.Request) {
	uploadID := chi.URLParam(r, "id")
	if _, err := s.verifyUploadBearer(r, uploadID); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	_ = s.CancelJob(r.Context(), uploadID)
	writeJSON(w, http.StatusOK, map[string]any{"message": "上傳工作已取消"})
}

// handleFileContent 驗證 Signed URL 後以 http.ServeContent 提供串流 HTTP Range 下載／預覽（零整檔載入 RAM）。
func (s *Service) handleFileContent(w http.ResponseWriter, r *http.Request) {
	objectID := chi.URLParam(r, "objectId")
	rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if rawToken == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "缺少下載授權憑證"})
		return
	}

	s.mu.RLock()
	signer := s.signer
	nodeID := s.nodeID
	s.mu.RUnlock()
	if signer == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "節點簽章器未就緒"})
		return
	}

	// 支援 download / preview_image / preview_media 三種 Signed URL 權限
	claims, err := signer.Verify(rawToken, nodeID, "")
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	switch claims.Scope {
	case security.ScopeDownload, security.ScopePreviewImage, security.ScopePreviewMedia:
	default:
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "憑證無下載或預覽權限"})
		return
	}
	if claims.FileID == "" || claims.FileID != objectID {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "憑證與目標物件不符"})
		return
	}

	f, info, err := s.storage.OpenObject(objectID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "找不到實體檔案物件"})
		return
	}
	defer f.Close()

	s.activeDownloads.Add(1)
	defer s.activeDownloads.Add(-1)

	// 私人檔案嚴格禁止 CDN 快取、阻絕 Referer 外洩，並強制 nosniff 與沙箱 CSP 防止同源儲存型 XSS
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")

	if index := r.URL.Query().Get("zip_entry"); index != "" {
		if claims.FileID != objectID || claims.Scope != security.ScopeDownload {
			http.Error(w, "download ticket required", 403)
			return
		}
		s.serveZipEntry(w, r, claims, objectID, f, info.Size(), index)
		return
	}
	filename := r.URL.Query().Get("filename")
	if filename == "" {
		filename = objectID
	}

	// 僅允許安全非腳本型 MIME 白名單進行 inline 預覽；其餘一律強制 attachment + application/octet-stream
	disposition := "attachment"
	contentType := "application/octet-stream"
	if safeMIME, ok := sanitizeSafeInlineMIME(r.URL.Query().Get("mime")); ok {
		contentType = safeMIME
		if claims.Scope == security.ScopePreviewImage || claims.Scope == security.ScopePreviewMedia {
			disposition = "inline"
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename*=UTF-8''%s`, disposition, url.PathEscape(filename)))

	// http.ServeContent 原生支援 HTTP Range (206 Partial Content)、HEAD 與零整檔記憶體串流
	var content io.ReadSeeker = f
	if claims.MaxFiles > 0 || claims.MaxBytesPerSec > 0 {
		reader, release := s.downloadLimits.Acquire(r.Context(), f, claims.UserID, objectID, claims.MaxFiles, claims.MaxBytesPerSec)
		if release == nil {
			writeJSON(w, 429, map[string]any{"error": "已達方案同時下載上限"})
			return
		}
		defer release()
		content = struct {
			io.Reader
			io.Seeker
		}{reader, f}
	}
	http.ServeContent(w, r, filename, info.ModTime(), content)
}

// handleZipList 透過 Signed URL 讀取壓縮檔內目錄清單（免下載整個 ZIP）。
func (s *Service) handleZipList(w http.ResponseWriter, r *http.Request) {
	objectID := chi.URLParam(r, "objectId")
	if _, err := s.verifySignedURLToken(r, objectID); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	entries, err := preview.ListZipEntries(s.storage.ObjectPath(objectID), 500)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// handleThumbnail 產生並回傳快取於 storage/previews/ 的圖片或影片縮圖。
func (s *Service) handleThumbnail(w http.ResponseWriter, r *http.Request) {
	objectID := chi.URLParam(r, "objectId")
	if _, err := s.verifySignedURLToken(r, objectID); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return
	}
	previewDir := filepath.Join(s.storage.RootPath(), "previews")
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))

	var (
		thumbPath string
		err       error
	)
	if kind == "video" {
		ffmpeg := s.ffmpegConfig()
		if !ffmpeg.Available() {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": "節點未啟用或未安裝 FFmpeg 影片縮圖外掛"})
			return
		}
		thumbPath, err = ffmpeg.EnsureVideoThumbnail(r.Context(), s.storage.ObjectPath(objectID), previewDir, objectID, 480)
	} else {
		thumbPath, err = preview.EnsureImageThumbnail(s.storage.ObjectPath(objectID), previewDir, objectID, 320)
	}
	if err != nil {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeFile(w, r, thumbPath)
}

// sanitizeSafeInlineMIME 僅放行不含可執行腳本風險的媒體／文件 MIME 類型（嚴格排除 HTML、SVG、XML、JS）。
func sanitizeSafeInlineMIME(raw string) (string, bool) {
	base := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	switch base {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp", "image/bmp", "image/avif",
		"video/mp4", "video/webm", "video/ogg", "video/quicktime",
		"audio/mpeg", "audio/mp3", "audio/ogg", "audio/wav", "audio/webm", "audio/flac", "audio/mp4", "audio/aac",
		"application/pdf":
		return base, true
	case "text/plain":
		return "text/plain; charset=utf-8", true
	default:
		return "", false
	}
}

func (s *Service) verifySignedURLToken(r *http.Request, objectID string) (*security.TransferClaims, error) {
	rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if rawToken == "" {
		return nil, errors.New("缺少授權憑證")
	}
	s.mu.RLock()
	signer := s.signer
	nodeID := s.nodeID
	s.mu.RUnlock()
	if signer == nil {
		return nil, errors.New("節點簽章器未就緒")
	}
	claims, err := signer.Verify(rawToken, nodeID, "")
	if err != nil {
		return nil, err
	}
	switch claims.Scope {
	case security.ScopeDownload, security.ScopePreviewImage, security.ScopePreviewMedia:
	default:
		return nil, errors.New("憑證範圍不具備檢視權限")
	}
	if claims.FileID == "" || claims.FileID != objectID {
		return nil, errors.New("憑證與目標物件不符")
	}
	return claims, nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func serveZipEntry(w http.ResponseWriter, f io.ReaderAt, size int64, index string) {
	(&Service{}).serveZipEntry(w, nil, nil, "", f, size, index)
}

func (s *Service) serveZipEntry(w http.ResponseWriter, r *http.Request, claims *security.TransferClaims, objectID string, f io.ReaderAt, size int64, index string) {
	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= 500 {
		http.Error(w, "invalid index", 400)
		return
	}
	z, err := zip.NewReader(f, size)
	if err != nil || i >= len(z.File) {
		http.Error(w, "invalid archive", 400)
		return
	}
	entry := z.File[i]
	if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 64<<20 {
		http.Error(w, "entry unavailable", 413)
		return
	}
	stream, err := entry.Open()
	if err != nil {
		http.Error(w, "unsupported entry", 400)
		return
	}
	defer stream.Close()
	var reader io.Reader = io.LimitReader(stream, int64(entry.UncompressedSize64))
	if claims != nil && (claims.MaxFiles > 0 || claims.MaxBytesPerSec > 0) {
		limited, release := s.downloadLimits.Acquire(r.Context(), reader, claims.UserID, objectID, claims.MaxFiles, claims.MaxBytesPerSec)
		if release == nil {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "已達方案同時下載上限"})
			return
		}
		defer release()
		reader = limited
	}
	name := path.Base(strings.ReplaceAll(entry.Name, "\\", "/"))
	w.Header().Del("Accept-Ranges")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	_, _ = io.Copy(w, reader)
}
