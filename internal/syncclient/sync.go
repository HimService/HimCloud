package syncclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ConflictPolicy 定義同名檔案在雙邊同時異動或首次同步內容不一致時的處理策略。
type ConflictPolicy string

const (
	// ConflictKeepBoth 預設安全策略：保留雲端原檔，同時將本機版本另存為衝突副本並上傳，確保雙邊修改零遺失。
	ConflictKeepBoth ConflictPolicy = "keep-both"
	// ConflictLocalWins 衝突時以本機版本為主上傳。
	ConflictLocalWins ConflictPolicy = "local-wins"
	// ConflictRemoteWins 衝突時以雲端版本為主下載覆蓋本機。
	ConflictRemoteWins ConflictPolicy = "remote-wins"
)

const (
	stateFileName         = ".mycloud-sync-state.json"
	defaultChunkSizeBytes = 16 * 1024 * 1024
	uploadPollInterval    = 150 * time.Millisecond
	uploadCompleteTimeout = 120 * time.Second
)

// Config 定義雙向同步客戶端設定。
type Config struct {
	PanelURL       string
	APIKey         string
	DriveID        string
	SyncDir        string
	ConflictPolicy ConflictPolicy
	HTTPClient     *http.Client
	Logger         *log.Logger
	NowFunc        func() time.Time
}

// SyncSummary 記錄單次雙向同步的執行統計，供日誌與自動化測試驗證。
type SyncSummary struct {
	Failed         int
	Uploaded       int
	Downloaded     int
	FoldersCreated int
	Conflicts      int
	Skipped        int
}

type remoteFile struct {
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Name      string `json:"name"`
	IsDir     bool   `json:"is_dir"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

type stateEntry struct {
	SHA256       string `json:"sha256"`
	RemoteFileID string `json:"remote_file_id"`
	SyncedAt     int64  `json:"synced_at"`
}

type syncState struct {
	DriveID string                `json:"drive_id"`
	Panel   string                `json:"panel"`
	Version int                   `json:"version"`
	Entries map[string]stateEntry `json:"entries"`
}

// Client 封裝 MyCloud 雙向同步引擎（支援遞迴子資料夾與三向衝突偵測）。
type Client struct {
	cfg        Config
	baseURL    string
	httpClient *http.Client
	logger     *log.Logger
	nowFunc    func() time.Time
}

// New 建立雙向同步引擎實例。
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.PanelURL) == "" || strings.TrimSpace(cfg.APIKey) == "" || strings.TrimSpace(cfg.DriveID) == "" {
		return nil, errors.New("缺少必要參數：PanelURL、APIKey 與 DriveID 皆不可為空")
	}
	if strings.TrimSpace(cfg.SyncDir) == "" {
		return nil, errors.New("缺少本機同步資料夾路徑 SyncDir")
	}
	if cfg.ConflictPolicy == "" {
		cfg.ConflictPolicy = ConflictKeepBoth
	}
	switch cfg.ConflictPolicy {
	case ConflictKeepBoth, ConflictLocalWins, ConflictRemoteWins:
	default:
		return nil, fmt.Errorf("不支援的衝突策略: %s（僅支援 keep-both / local-wins / remote-wins）", cfg.ConflictPolicy)
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2 * time.Hour, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	nowFunc := cfg.NowFunc
	if nowFunc == nil {
		nowFunc = time.Now
	}
	return &Client{
		cfg:        cfg,
		baseURL:    strings.TrimRight(strings.TrimSpace(cfg.PanelURL), "/"),
		httpClient: httpClient,
		logger:     logger,
		nowFunc:    nowFunc,
	}, nil
}

// SyncOnce 執行一次完整的雙向遞迴同步（含子資料夾與三向衝突保護）。
func (c *Client) SyncOnce(ctx context.Context) (SyncSummary, error) {
	if info, e := os.Lstat(c.cfg.SyncDir); e == nil && info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return SyncSummary{}, errors.New("請選擇實體資料夾")
	}
	if err := os.MkdirAll(c.cfg.SyncDir, 0o755); err != nil {
		return SyncSummary{}, fmt.Errorf("建立本機同步資料夾失敗: %w", err)
	}

	state := c.loadState()
	if state.DriveID != "" && (state.DriveID != c.cfg.DriveID || state.Panel != c.baseURL) {
		return SyncSummary{}, errors.New("此資料夾已綁定其他硬碟或伺服器，請選擇另一資料夾")
	}
	state.DriveID = c.cfg.DriveID
	state.Panel = c.baseURL
	var summary SyncSummary

	if err := c.syncDirectory(ctx, "", "", c.cfg.SyncDir, state, &summary); err != nil {
		_ = c.saveState(state)
		return summary, err
	}
	if err := c.saveState(state); err != nil {
		return summary, fmt.Errorf("保存同步狀態檔失敗: %w", err)
	}
	if summary.Failed > 0 {
		return summary, fmt.Errorf("%d 個項目同步失敗，請檢查紀錄", summary.Failed)
	}
	return summary, nil
}

func (c *Client) syncDirectory(ctx context.Context, parentID, relDir, localDir string, state *syncState, summary *SyncSummary) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	remoteItems, err := c.listRemoteFiles(ctx, parentID)
	if err != nil {
		return err
	}

	remoteFiles := make(map[string]remoteFile)
	remoteDirs := make(map[string]remoteFile)
	names := map[string]string{}
	for _, item := range remoteItems {
		if !filepath.IsLocal(item.Name) || filepath.Base(item.Name) != item.Name || strings.ContainsAny(item.Name, "/\\") {
			return fmt.Errorf("無效的雲端名稱 %q", item.Name)
		}
		if shouldIgnoreName(item.Name) {
			continue
		}
		if runtime.GOOS == "windows" {
			key := strings.ToLower(item.Name)
			if strings.TrimRight(item.Name, " .") != item.Name || strings.ContainsAny(item.Name, "<>:\"|?*") || names[key] != "" {
				return fmt.Errorf("Windows 名稱不相容或重複 %q", item.Name)
			}
			names[key] = item.Name
		}
		if item.IsDir {
			remoteDirs[item.Name] = item
		} else {
			// 若同一目錄存在多筆同名檔案，保留清單中最新出現者
			remoteFiles[item.Name] = item
		}
	}

	localEntries, err := os.ReadDir(localDir)
	if err != nil {
		return fmt.Errorf("讀取本機目錄 %s 失敗: %w", localDir, err)
	}

	localSeenFiles := make(map[string]bool)
	localSeenDirs := make(map[string]bool)
	ignoreMatcher := LoadIgnoreMatcher(c.cfg.SyncDir)

	// 1. 掃描本機檔案與子資料夾
	for _, e := range localEntries {
		name := e.Name()
		if e.Type()&os.ModeSymlink != 0 || e.Type()&os.ModeIrregular != 0 {
			return fmt.Errorf("請移除同步目錄內的連結或特殊檔案 %q", name)
		}
		if other := names[strings.ToLower(name)]; other != "" && other != name {
			return fmt.Errorf("本機和雲端名稱大小寫不一致 %q", name)
		}
		if shouldIgnoreName(name) {
			continue
		}
		fullPath := filepath.Join(localDir, name)
		relPath := joinRelPath(relDir, name)
		if ignoreMatcher.Match(relPath, e.IsDir()) {
			continue
		}

		if e.IsDir() {
			localSeenDirs[name] = true
			rd, exists := remoteDirs[name]
			if !exists {
				c.logger.Printf("[建立雲端資料夾] %s", relPath)
				created, err := c.createRemoteFolder(ctx, parentID, name)
				if err != nil {
					summary.Failed++
					c.logger.Printf("[建立雲端資料夾失敗] %s: %v", relPath, err)
					continue
				}
				rd = created
				remoteDirs[name] = created
				summary.FoldersCreated++
			}
			if err := c.syncDirectory(ctx, rd.ID, relPath, fullPath, state, summary); err != nil {
				return err
			}
			continue
		}

		localSeenFiles[name] = true
		localSHA, localSize, err := fileSHA256(fullPath)
		if err != nil {
			summary.Failed++
			c.logger.Printf("[讀取本機檔案失敗] %s: %v", relPath, err)
			continue
		}

		rf, remoteExists := remoteFiles[name]
		if !remoteExists {
			// 僅本機存在 -> 上傳至雲端
			c.logger.Printf("[上傳] %s (%d bytes)", relPath, localSize)
			fileID, err := c.uploadFileChunked(ctx, parentID, fullPath, name, localSize)
			if err != nil {
				summary.Failed++
				c.logger.Printf("[上傳失敗] %s: %v", relPath, err)
				continue
			}
			state.Entries[relPath] = stateEntry{
				SHA256:       localSHA,
				RemoteFileID: fileID,
				SyncedAt:     c.nowFunc().Unix(),
			}
			summary.Uploaded++
			continue
		}

		if rf.SHA256 == localSHA {
			state.Entries[relPath] = stateEntry{
				SHA256:       localSHA,
				RemoteFileID: rf.ID,
				SyncedAt:     c.nowFunc().Unix(),
			}
			summary.Skipped++
			continue
		}

		// 雙邊皆存在但內容不同 -> 依據上次同步基準進行三向判斷
		prev, hasPrev := state.Entries[relPath]
		localChanged := !hasPrev || prev.SHA256 != localSHA
		remoteChanged := !hasPrev || prev.SHA256 != rf.SHA256

		switch {
		case localChanged && !remoteChanged:
			// 僅本機修改 -> 安全上傳至雲端
			c.logger.Printf("[更新上傳] %s (%d bytes)", relPath, localSize)
			fileID, err := c.uploadFileChunked(ctx, parentID, fullPath, name, localSize)
			if err != nil {
				summary.Failed++
				c.logger.Printf("[更新上傳失敗] %s: %v", relPath, err)
				continue
			}
			state.Entries[relPath] = stateEntry{
				SHA256:       localSHA,
				RemoteFileID: fileID,
				SyncedAt:     c.nowFunc().Unix(),
			}
			summary.Uploaded++

		case !localChanged && remoteChanged:
			// 僅雲端修改 -> 安全下載覆蓋本機
			c.logger.Printf("[更新下載] %s (%d bytes)", relPath, rf.SizeBytes)
			if err := c.downloadFileAtomic(ctx, rf, fullPath); err != nil {
				summary.Failed++
				c.logger.Printf("[更新下載失敗] %s: %v", relPath, err)
				continue
			}
			state.Entries[relPath] = stateEntry{
				SHA256:       rf.SHA256,
				RemoteFileID: rf.ID,
				SyncedAt:     c.nowFunc().Unix(),
			}
			summary.Downloaded++

		default:
			// 雙邊皆修改或首次同步兩邊內容不一致 -> 觸發衝突保護，絕不盲目覆蓋雲端
			if err := c.resolveConflict(ctx, parentID, relDir, localDir, name, fullPath, localSHA, localSize, rf, state, summary); err != nil {
				summary.Failed++
				c.logger.Printf("[衝突處理失敗] %s: %v", relPath, err)
			}
		}
	}

	// 2. 雲端存在但本機沒有的檔案 -> 自動下載至本機
	for name, rf := range remoteFiles {
		if localSeenFiles[name] || shouldIgnoreName(name) {
			continue
		}
		relPath := joinRelPath(relDir, name)
		dstPath := filepath.Join(localDir, name)
		c.logger.Printf("[下載] %s (%d bytes)", relPath, rf.SizeBytes)
		if err := c.downloadFileAtomic(ctx, rf, dstPath); err != nil {
			summary.Failed++
			c.logger.Printf("[下載失敗] %s: %v", relPath, err)
			continue
		}
		state.Entries[relPath] = stateEntry{
			SHA256:       rf.SHA256,
			RemoteFileID: rf.ID,
			SyncedAt:     c.nowFunc().Unix(),
		}
		summary.Downloaded++
	}

	// 3. 雲端存在但本機沒有的子資料夾 -> 建立本機目錄並遞迴同步
	for name, rd := range remoteDirs {
		if localSeenDirs[name] || shouldIgnoreName(name) {
			continue
		}
		relPath := joinRelPath(relDir, name)
		subLocalDir := filepath.Join(localDir, name)
		c.logger.Printf("[建立本機資料夾] %s", relPath)
		if err := os.MkdirAll(subLocalDir, 0o755); err != nil {
			summary.Failed++
			c.logger.Printf("[建立本機資料夾失敗] %s: %v", relPath, err)
			continue
		}
		summary.FoldersCreated++
		if err := c.syncDirectory(ctx, rd.ID, relPath, subLocalDir, state, summary); err != nil {
			return err
		}
	}

	return nil
}

func (c *Client) resolveConflict(
	ctx context.Context,
	parentID, relDir, localDir, name, fullPath, localSHA string,
	localSize int64,
	rf remoteFile,
	state *syncState,
	summary *SyncSummary,
) error {
	relPath := joinRelPath(relDir, name)
	summary.Conflicts++

	switch c.cfg.ConflictPolicy {
	case ConflictLocalWins:
		c.logger.Printf("[衝突-本機優先] %s：依策略上傳本機版本", relPath)
		fileID, err := c.uploadFileChunked(ctx, parentID, fullPath, name, localSize)
		if err != nil {
			return err
		}
		state.Entries[relPath] = stateEntry{
			SHA256:       localSHA,
			RemoteFileID: fileID,
			SyncedAt:     c.nowFunc().Unix(),
		}
		summary.Uploaded++
		return nil

	case ConflictRemoteWins:
		c.logger.Printf("[衝突-雲端優先] %s：依策略下載雲端版本", relPath)
		if err := c.downloadFileAtomic(ctx, rf, fullPath); err != nil {
			return err
		}
		state.Entries[relPath] = stateEntry{
			SHA256:       rf.SHA256,
			RemoteFileID: rf.ID,
			SyncedAt:     c.nowFunc().Unix(),
		}
		summary.Downloaded++
		return nil

	default: // ConflictKeepBoth
		conflictName := buildConflictFileName(name, c.nowFunc())
		conflictLocalPath := filepath.Join(localDir, conflictName)
		conflictRelPath := joinRelPath(relDir, conflictName)

		c.logger.Printf("[衝突保留兩者] %s：本機版本將另存為 %s，原檔名同步為雲端版本", relPath, conflictName)

		// 1. 將本機檔案改名為衝突副本（避免覆蓋雲端）
		if _, err := os.Lstat(conflictLocalPath); !os.IsNotExist(err) {
			return errors.New("衝突副本名稱已存在")
		}
		if err := os.Rename(fullPath, conflictLocalPath); err != nil {
			return fmt.Errorf("另存本機衝突副本失敗: %w", err)
		}

		// 2. 下載雲端版本至原檔名
		if err := c.downloadFileAtomic(ctx, rf, fullPath); err != nil {
			// 下載失敗時還原本機檔名，避免本機原檔不見
			_ = os.Rename(conflictLocalPath, fullPath)
			return fmt.Errorf("下載雲端版本失敗: %w", err)
		}
		state.Entries[relPath] = stateEntry{
			SHA256:       rf.SHA256,
			RemoteFileID: rf.ID,
			SyncedAt:     c.nowFunc().Unix(),
		}
		summary.Downloaded++

		// 3. 將衝突副本上傳至雲端，使雙邊都完整保存兩個版本
		conflictFileID, err := c.uploadFileChunked(ctx, parentID, conflictLocalPath, conflictName, localSize)
		if err != nil {
			return fmt.Errorf("上傳本機衝突副本失敗: %w", err)
		}
		state.Entries[conflictRelPath] = stateEntry{
			SHA256:       localSHA,
			RemoteFileID: conflictFileID,
			SyncedAt:     c.nowFunc().Unix(),
		}
		summary.Uploaded++
		return nil
	}
}

func (c *Client) listRemoteFiles(ctx context.Context, parentID string) ([]remoteFile, error) {
	endpoint := fmt.Sprintf("%s/api/v1/drives/%s/files", c.baseURL, url.PathEscape(c.cfg.DriveID))
	if parentID != "" {
		endpoint += "?parent_id=" + url.QueryEscape(parentID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("查詢雲端清單失敗: HTTP %d", resp.StatusCode)
	}

	var listResp struct {
		Files []remoteFile `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listResp); err != nil {
		return nil, err
	}
	return listResp.Files, nil
}

func (c *Client) createRemoteFolder(ctx context.Context, parentID, name string) (remoteFile, error) {
	body, _ := json.Marshal(map[string]any{
		"drive_id":  c.cfg.DriveID,
		"parent_id": parentID,
		"name":      name,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/folders", bytes.NewReader(body))
	if err != nil {
		return remoteFile{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return remoteFile{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return remoteFile{}, fmt.Errorf("建立雲端資料夾失敗: HTTP %d", resp.StatusCode)
	}
	var out struct {
		File remoteFile `json:"file"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return remoteFile{}, err
	}
	return out.File, nil
}

func (c *Client) uploadFileChunked(ctx context.Context, parentID, fullPath, fileName string, totalBytes int64) (string, error) {
	initBody, _ := json.Marshal(map[string]any{
		"drive_id":    c.cfg.DriveID,
		"parent_id":   parentID,
		"file_name":   fileName,
		"mime_type":   "application/octet-stream",
		"total_bytes": totalBytes,
		"chunk_size":  int64(defaultChunkSizeBytes),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/uploads", bytes.NewReader(initBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("建立上傳失敗: HTTP %d", resp.StatusCode)
	}

	var upInit struct {
		Upload struct {
			ID          string `json:"id"`
			ChunkSize   int64  `json:"chunk_size"`
			TotalChunks int    `json:"total_chunks"`
		} `json:"upload"`
		NodeBaseURL string `json:"node_base_url"`
		UploadToken string `json:"upload_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&upInit); err != nil {
		return "", err
	}

	nodePrefix, err := c.resolveSafeEndpoint(upInit.NodeBaseURL)
	if err != nil {
		return "", fmt.Errorf("不安全的節點端點位址: %w", err)
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	chunkSize := upInit.Upload.ChunkSize
	if chunkSize <= 0 {
		chunkSize = defaultChunkSizeBytes
	}
	if chunkSize > 512<<20 {
		return "", errors.New("分片大小超過限制")
	}
	buf := make([]byte, chunkSize)
	for i := 0; i < upInit.Upload.TotalChunks; i++ {
		n, rErr := io.ReadFull(f, buf)
		if rErr != nil && rErr != io.EOF && rErr != io.ErrUnexpectedEOF {
			return "", rErr
		}
		chunk := buf[:n]
		sum := sha256.Sum256(chunk)
		cReq, err := http.NewRequestWithContext(
			ctx,
			http.MethodPut,
			fmt.Sprintf("%s/uploads/%s/chunks/%d", nodePrefix, url.PathEscape(upInit.Upload.ID), i),
			bytes.NewReader(chunk),
		)
		if err != nil {
			return "", err
		}
		cReq.Header.Set("Authorization", "Bearer "+upInit.UploadToken)
		cReq.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
		cResp, err := c.httpClient.Do(cReq)
		if err != nil {
			return "", err
		}
		cResp.Body.Close()
		if cResp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("分片 %d 上傳失敗: HTTP %d", i, cResp.StatusCode)
		}
	}

	compReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		fmt.Sprintf("%s/uploads/%s/complete", nodePrefix, url.PathEscape(upInit.Upload.ID)),
		nil,
	)
	if err != nil {
		return "", err
	}
	compReq.Header.Set("Authorization", "Bearer "+upInit.UploadToken)
	compResp, err := c.httpClient.Do(compReq)
	if err != nil {
		return "", err
	}
	compResp.Body.Close()
	if compResp.StatusCode != http.StatusAccepted && compResp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("完成上傳請求失敗: HTTP %d", compResp.StatusCode)
	}

	// 等待背景整檔校驗完成，確保檔案已正式寫入雲端清單
	return c.waitUploadCompleted(ctx, upInit.Upload.ID)
}

func (c *Client) waitUploadCompleted(ctx context.Context, uploadID string) (string, error) {
	deadline := time.Now().Add(uploadCompleteTimeout)
	for {
		if time.Now().After(deadline) {
			return "", fmt.Errorf("等待上傳 %s 校驗完成逾時", uploadID)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/uploads/%s", c.baseURL, url.PathEscape(uploadID)), nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return "", err
		}
		var statusResp struct {
			Upload struct {
				Status       string `json:"status"`
				ErrorMessage string `json:"error_message"`
				FileID       string `json:"file_id"`
			} `json:"upload"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&statusResp)
		resp.Body.Close()

		switch statusResp.Upload.Status {
		case "completed":
			return statusResp.Upload.FileID, nil
		case "failed", "canceled", "cancelled", "expired":
			return "", fmt.Errorf("雲端校驗失敗: %s", statusResp.Upload.ErrorMessage)
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(uploadPollInterval):
		}
	}
}

func (c *Client) downloadFileAtomic(ctx context.Context, rf remoteFile, dstPath string) error {
	fileID := rf.ID
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		fmt.Sprintf("%s/api/v1/files/%s/download-ticket", c.baseURL, url.PathEscape(fileID)),
		bytes.NewReader([]byte(`{"purpose":"download"}`)),
	)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("取得下載票券失敗: HTTP %d", resp.StatusCode)
	}
	var ticket struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ticket); err != nil {
		return err
	}

	dlURL, err := c.resolveSafeEndpoint(ticket.URL)
	if err != nil {
		return fmt.Errorf("不安全的下載票券位址: %w", err)
	}
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	dlResp, err := c.httpClient.Do(dlReq)
	if err != nil {
		return err
	}
	defer dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK && dlResp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("下載檔案失敗: HTTP %d", dlResp.StatusCode)
	}

	out, err := os.CreateTemp(filepath.Dir(dstPath), ".*.mycloud-dl.tmp")
	if err != nil {
		return err
	}
	tmpPath := out.Name()
	hash := sha256.New()
	if err != nil {
		return err
	}
	if _, err := io.Copy(io.MultiWriter(out, hash), dlResp.Body); err != nil {
		out.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if rf.SHA256 != "" && !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), rf.SHA256) {
		os.Remove(tmpPath)
		return errors.New("下載內容校驗不符")
	} // Windows 下若目標檔案已存在，os.Rename 會覆蓋（Go 1.5+ MoveFileEx MOVEFILE_REPLACE_EXISTING）
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func (c *Client) statePath() string {
	return filepath.Join(c.cfg.SyncDir, stateFileName)
}

func (c *Client) loadState() *syncState {
	st := &syncState{
		Version: 1,
		Entries: make(map[string]stateEntry),
	}
	raw, err := os.ReadFile(c.statePath())
	if err != nil {
		return st
	}
	var loaded syncState
	if err := json.Unmarshal(raw, &loaded); err == nil && loaded.Entries != nil {
		return &loaded
	}
	return st
}

func (c *Client) saveState(st *syncState) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(c.cfg.SyncDir, ".mycloud-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), c.statePath())
}

func shouldIgnoreName(name string) bool {
	return name == "" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".mycloud-dl.tmp")
}

func joinRelPath(relDir, name string) string {
	if relDir == "" {
		return name
	}
	return path.Join(relDir, name)
}

// buildConflictFileName 產生保留副檔名的衝突副本檔名（例如 report.txt -> report.conflict-20261228-213000.txt）。
func buildConflictFileName(name string, now time.Time) string {
	ts := now.UTC().Format("20060102-150405")
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" {
		return fmt.Sprintf("%s.conflict-%s", name, ts)
	}
	return fmt.Sprintf("%s.conflict-%s%s", base, ts, ext)
}

func fileSHA256(filePath string) (string, int64, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// resolveSafeEndpoint 驗證伺服器回傳的節點或下載票券 URL，防止協定降級（HTTPS -> HTTP）與協定相對路徑注入。
func (c *Client) resolveSafeEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("端點位址為空")
	}
	if strings.HasPrefix(raw, "/") {
		if strings.HasPrefix(raw, "//") {
			return "", errors.New("禁止協定相對路徑 (//)")
		}
		return c.baseURL + raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return "", errors.New("無效的絕對端點位址")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", fmt.Errorf("不支援的協定: %s", u.Scheme)
	}
	if strings.HasPrefix(strings.ToLower(c.baseURL), "https://") && scheme != "https" {
		return "", errors.New("拒絕將 HTTPS 連線降級為明文 HTTP")
	}
	return u.String(), nil
}
