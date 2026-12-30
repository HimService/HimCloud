package service

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mycloud/mycloud/internal/node/ratelimit"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	// defaultArchiveTTL 控制封存清單在記憶體中的預設存活時間，逾時自動淘汰避免記憶體累積。
	defaultArchiveTTL = 15 * time.Minute
	// maxPendingArchives 限制單一節點同時快取的封存清單上限，防止惡意請求耗盡記憶體。
	maxPendingArchives = 1000
	// maxArchiveEntries 限制單次 ZIP 封存最多包含的項目數。
	maxArchiveEntries = 10000
	// archiveStreamBufBytes 串流寫入 ZIP 的固定緩衝區大小（256 KiB），兼顧低記憶體與吞吐量。
	archiveStreamBufBytes = 256 * 1024
)

// alreadyCompressedExts 列出本身已壓縮的副檔名；此類檔案改用 zip.Store 可避免徒耗 CPU 並大幅提升串流速度。
var alreadyCompressedExts = map[string]struct{}{
	".zip": {}, ".gz": {}, ".tgz": {}, ".bz2": {}, ".xz": {}, ".7z": {}, ".rar": {}, ".zst": {},
	".jpg": {}, ".jpeg": {}, ".png": {}, ".gif": {}, ".webp": {}, ".avif": {}, ".heic": {},
	".mp4": {}, ".mkv": {}, ".mov": {}, ".webm": {}, ".avi": {}, ".m4v": {},
	".mp3": {}, ".aac": {}, ".m4a": {}, ".ogg": {}, ".opus": {}, ".flac": {},
	".pdf": {}, ".woff2": {},
}

// ArchiveProgressSnapshot 描述單次串流 ZIP 打包的即時進度快照，供前端右下角狀態小視窗顯示。
type ArchiveProgressSnapshot struct {
	ArchiveID        string `json:"archive_id"`
	FileName         string `json:"file_name"`
	Status           string `json:"status"` // pending | packing | completed | cancelled | failed
	TotalEntries     int    `json:"total_entries"`
	ProcessedEntries int    `json:"processed_entries"`
	TotalBytes       int64  `json:"total_bytes"`
	ProcessedBytes   int64  `json:"processed_bytes"`
	CurrentEntry     string `json:"current_entry,omitempty"`
	ErrorMessage     string `json:"error_message,omitempty"`
}

type archiveSession struct {
	req       protocol.ArchiveRequest
	expiresAt time.Time
	createdAt time.Time

	mu               sync.RWMutex
	status           string
	totalEntries     int
	processedEntries int
	totalBytes       int64
	processedBytes   int64
	currentEntry     string
	errorMessage     string
}

func (s *archiveSession) snapshot() ArchiveProgressSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return ArchiveProgressSnapshot{
		ArchiveID:        s.req.ArchiveID,
		FileName:         s.req.FileName,
		Status:           s.status,
		TotalEntries:     s.totalEntries,
		ProcessedEntries: s.processedEntries,
		TotalBytes:       s.totalBytes,
		ProcessedBytes:   s.processedBytes,
		CurrentEntry:     s.currentEntry,
		ErrorMessage:     s.errorMessage,
	}
}

func (s *archiveSession) markPackingStart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = "packing"
	s.processedEntries = 0
	s.processedBytes = 0
	s.currentEntry = ""
	s.errorMessage = ""
}

func (s *archiveSession) setCurrentEntry(entryPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.currentEntry = entryPath
}

func (s *archiveSession) addProcessedBytes(n int64) {
	if n <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processedBytes += n
}

func (s *archiveSession) incProcessedEntries() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processedEntries++
}

func (s *archiveSession) finish(status, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
	s.errorMessage = errMsg
	if status == "completed" {
		s.processedEntries = s.totalEntries
		if s.totalBytes > 0 && s.processedBytes < s.totalBytes {
			s.processedBytes = s.totalBytes
		}
		s.currentEntry = ""
	}
}

// progressTrackingReader 包裝 io.Reader，在串流讀取實體檔案寫入 ZIP 時即時回報已處理位元組數。
type progressTrackingReader struct {
	r       io.Reader
	onBytes func(int64)
}

func (p *progressTrackingReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 && p.onBytes != nil {
		p.onBytes(int64(n))
	}
	return n, err
}

// archiveRegistry 管理短效串流 ZIP 封存下載清單（執行緒安全、自動過期回收）。
type archiveRegistry struct {
	mu    sync.Mutex
	items map[string]*archiveSession
}

func newArchiveRegistry() *archiveRegistry {
	return &archiveRegistry{
		items: make(map[string]*archiveSession),
	}
}

func (r *archiveRegistry) put(req protocol.ArchiveRequest, expiresAt time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		r.items = make(map[string]*archiveSession)
	}
	now := time.Now().UTC()
	// 先回收所有已過期的清單
	for id, sess := range r.items {
		if now.After(sess.expiresAt) {
			delete(r.items, id)
		}
	}
	// 若仍達上限，淘汰最早建立的清單
	if len(r.items) >= maxPendingArchives {
		var oldestID string
		var oldestTime time.Time
		for id, sess := range r.items {
			if oldestID == "" || sess.createdAt.Before(oldestTime) {
				oldestID = id
				oldestTime = sess.createdAt
			}
		}
		if oldestID != "" {
			delete(r.items, oldestID)
		}
	}
	var totalBytes int64
	for _, entry := range req.Entries {
		if !entry.IsDir && entry.SizeBytes > 0 {
			totalBytes += entry.SizeBytes
		}
	}
	r.items[req.ArchiveID] = &archiveSession{
		req:          req,
		expiresAt:    expiresAt,
		createdAt:    now,
		status:       "pending",
		totalEntries: len(req.Entries),
		totalBytes:   totalBytes,
	}
}

func (r *archiveRegistry) get(archiveID string) (*archiveSession, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items == nil {
		return nil, false
	}
	sess, ok := r.items[archiveID]
	if !ok {
		return nil, false
	}
	if time.Now().UTC().After(sess.expiresAt) {
		delete(r.items, archiveID)
		return nil, false
	}
	return sess, true
}

// CreateArchive 註冊一份串流 ZIP 封存下載清單至 Node 記憶體（不預先產生暫存 ZIP 檔，零額外磁碟占用）。
func (s *Service) CreateArchive(_ context.Context, req protocol.ArchiveRequest) error {
	req.ArchiveID = strings.TrimSpace(req.ArchiveID)
	if req.ArchiveID == "" {
		return errors.New("缺少 archive_id")
	}
	if len(req.Entries) == 0 {
		return errors.New("封存清單不可為空")
	}
	if len(req.Entries) > maxArchiveEntries {
		return fmt.Errorf("單次封存項目數不可超過 %d 項", maxArchiveEntries)
	}

	cleaned := make([]protocol.ArchiveEntry, 0, len(req.Entries))
	for _, entry := range req.Entries {
		safePath, err := cleanArchiveEntryPath(entry.Path, entry.IsDir)
		if err != nil {
			return err
		}
		if !entry.IsDir && strings.TrimSpace(entry.ObjectID) == "" {
			return fmt.Errorf("檔案項目缺少 object_id: %s", safePath)
		}
		entry.Path = safePath
		cleaned = append(cleaned, entry)
	}
	req.Entries = cleaned

	req.FileName = sanitizeArchiveDownloadName(req.FileName)

	now := time.Now().UTC()
	exp := now.Add(defaultArchiveTTL)
	if req.ExpiresAt > now.Unix() {
		exp = time.Unix(req.ExpiresAt, 0).UTC()
	}

	if s.archives == nil {
		s.archives = newArchiveRegistry()
	}
	s.archives.put(req, exp)
	return nil
}

// verifyArchiveSession 統一驗證封存下載與狀態查詢的 Signed URL Token 並取出對應 Session。
func (s *Service) verifyArchiveSession(w http.ResponseWriter, r *http.Request) (*archiveSession, *security.TransferClaims, bool) {
	archiveID := strings.TrimSpace(chi.URLParam(r, "archiveId"))
	rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
	if rawToken == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "缺少封存下載授權憑證"})
		return nil, nil, false
	}

	s.mu.RLock()
	signer := s.signer
	nodeID := s.nodeID
	s.mu.RUnlock()
	if signer == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "節點簽章器未就緒"})
		return nil, nil, false
	}

	claims, err := signer.Verify(rawToken, nodeID, security.ScopeDownload)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
		return nil, nil, false
	}
	if claims.FileID == "" || claims.FileID != archiveID {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "憑證與目標封存清單不符"})
		return nil, nil, false
	}

	if s.archives == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "封存下載清單不存在或已過期，請重新發起下載"})
		return nil, nil, false
	}
	sess, ok := s.archives.get(archiveID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "封存下載清單不存在或已過期，請重新發起下載"})
		return nil, nil, false
	}
	return sess, claims, true
}

// handleArchiveStatus 回傳指定串流 ZIP 封存工作的即時打包進度，供前端浮動狀態視窗輪詢顯示。
func (s *Service) handleArchiveStatus(w http.ResponseWriter, r *http.Request) {
	sess, _, ok := s.verifyArchiveSession(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeJSON(w, http.StatusOK, sess.snapshot())
}

// handleArchiveDownload 驗證 Signed URL 後，以 archive/zip 即時串流打包並輸出至瀏覽器（零暫存檔、O(1) 記憶體）。
func (s *Service) handleArchiveDownload(w http.ResponseWriter, r *http.Request) {
	sess, claims, ok := s.verifyArchiveSession(w, r)
	if !ok {
		return
	}
	archiveID := sess.req.ArchiveID

	s.activeDownloads.Add(1)
	defer s.activeDownloads.Add(-1)

	filename := sess.req.FileName
	if qName := strings.TrimSpace(r.URL.Query().Get("filename")); qName != "" {
		filename = sanitizeArchiveDownloadName(qName)
	}

	// 私人檔案嚴格禁止 CDN 快取並阻絕 Referer 外洩 Signed URL Token
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename*=UTF-8''%s`, url.PathEscape(filename)))
	w.WriteHeader(http.StatusOK)

	sess.markPackingStart()

	zw := zip.NewWriter(w)
	buf := make([]byte, archiveStreamBufBytes)
	var streamErr error

	for _, entry := range sess.req.Entries {
		if r.Context().Err() != nil {
			streamErr = r.Context().Err()
			break
		}

		sess.setCurrentEntry(entry.Path)

		if entry.IsDir {
			dirPath := entry.Path
			if !strings.HasSuffix(dirPath, "/") {
				dirPath += "/"
			}
			hdr := &zip.FileHeader{
				Name:     dirPath,
				Method:   zip.Store,
				Modified: time.Now().UTC(),
			}
			if _, err := zw.CreateHeader(hdr); err != nil {
				streamErr = err
				if s.logger != nil {
					s.logger.Warn("寫入 ZIP 資料夾項目失敗", "archive_id", archiveID, "path", dirPath, "error", err)
				}
				break
			}
			sess.incProcessedEntries()
			continue
		}

		f, info, err := s.storage.OpenObject(entry.ObjectID)
		if err != nil {
			if s.logger != nil {
				s.logger.Warn("打包 ZIP 時找不到實體物件，略過此項目", "archive_id", archiveID, "object_id", entry.ObjectID, "path", entry.Path, "error", err)
			}
			sess.incProcessedEntries()
			continue
		}

		hdr := &zip.FileHeader{
			Name:     entry.Path,
			Method:   chooseZipMethod(entry.Path),
			Modified: info.ModTime(),
		}
		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = f.Close()
			streamErr = err
			if s.logger != nil {
				s.logger.Warn("建立 ZIP 檔案標頭失敗", "archive_id", archiveID, "path", entry.Path, "error", err)
			}
			break
		}

		var reader io.Reader = &progressTrackingReader{
			r:       f,
			onBytes: sess.addProcessedBytes,
		}
		if claims.MaxBytesPerSec > 0 {
			reader = ratelimit.NewReader(r.Context(), reader, claims.MaxBytesPerSec)
		}

		_, copyErr := io.CopyBuffer(ew, reader, buf)
		_ = f.Close()
		if copyErr != nil {
			streamErr = copyErr
			if s.logger != nil && r.Context().Err() == nil {
				s.logger.Warn("串流寫入 ZIP 檔案內容失敗", "archive_id", archiveID, "path", entry.Path, "error", copyErr)
			}
			break
		}
		sess.incProcessedEntries()
	}

	if err := zw.Close(); err != nil {
		if streamErr == nil {
			streamErr = err
		}
		if s.logger != nil && r.Context().Err() == nil {
			s.logger.Warn("關閉 ZIP 串流寫入器失敗", "archive_id", archiveID, "error", err)
		}
	}

	switch {
	case r.Context().Err() != nil:
		sess.finish("cancelled", "下載已由使用者或瀏覽器取消")
	case streamErr != nil:
		sess.finish("failed", "打包串流過程中發生錯誤")
	default:
		sess.finish("completed", "")
	}
}

// chooseZipMethod 針對已壓縮影音／圖片／壓縮檔採用 zip.Store 避免重複壓縮耗費 CPU；其餘檔案使用 zip.Deflate。
func chooseZipMethod(entryPath string) uint16 {
	ext := strings.ToLower(path.Ext(entryPath))
	if _, ok := alreadyCompressedExts[ext]; ok {
		return zip.Store
	}
	return zip.Deflate
}

// cleanArchiveEntryPath 淨化 ZIP 內部路徑，阻絕 Zip Slip 路徑穿越與非法絕對路徑。
func cleanArchiveEntryPath(raw string, isDir bool) (string, error) {
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	normalized = strings.TrimLeft(normalized, "/")
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == "" || cleaned == "/" || strings.HasPrefix(cleaned, "../") || cleaned == ".." {
		return "", fmt.Errorf("無效的封存項目路徑: %q", raw)
	}
	if isDir && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned, nil
}

// sanitizeArchiveDownloadName 確保回傳給瀏覽器的 ZIP 下載檔名安全且具備 .zip 副檔名。
func sanitizeArchiveDownloadName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.NewReplacer("/", "_", "\\", "_", "\r", "", "\n", "", "\"", "").Replace(name)
	if name == "" || name == "." || name == ".." {
		name = "download.zip"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".zip") {
		name += ".zip"
	}
	return name
}
