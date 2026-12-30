package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ServerStatus 代表 MyCloud 伺服器公開狀態。
type ServerStatus struct {
	Initialized bool   `json:"initialized"`
	AppName     string `json:"app_name"`
	Mode        string `json:"mode"`
	Version     string `json:"version"`
}

// UserInfo 代表目前登入使用者資訊。
type UserInfo struct {
	ID              string `json:"id"`
	Username        string `json:"username"`
	Email           string `json:"email"`
	Role            string `json:"role"`
	StorageLimitGB  int64  `json:"storage_limit_gb"`
	StorageUsedByte int64  `json:"storage_used_bytes"`
}

// DriveInfo 代表雲端硬碟資訊。
type DriveInfo struct {
	ID            string `json:"id"`
	OwnerUserID   string `json:"owner_user_id"`
	OwnerUsername string `json:"owner_username,omitempty"`
	NodeID        string `json:"node_id"`
	NodeName      string `json:"node_name,omitempty"`
	Name          string `json:"name"`
	IsShared      bool   `json:"is_shared"`
	AccessRole    string `json:"access_role,omitempty"`
	QuotaBytes    int64  `json:"quota_bytes"`
	UsedBytes     int64  `json:"used_bytes"`
	ReservedBytes int64  `json:"reserved_bytes"`
}

// FileItem 代表雲端檔案或資料夾節點。
type FileItem struct {
	ID           string    `json:"id"`
	DriveID      string    `json:"drive_id"`
	ParentID     string    `json:"parent_id"`
	Name         string    `json:"name"`
	Path         string    `json:"path,omitempty"`
	IsDir        bool      `json:"is_dir"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	SHA256       string    `json:"sha256,omitempty"`
	VersionCount int       `json:"version_count"`
	IsStarred    bool      `json:"is_starred"`
	IsTrashed    bool      `json:"is_trashed"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// LoginResult 封裝帳密登入結果（可能是需要 2FA 挑戰，或是直接簽發桌面 API Key 完成）。
type LoginResult struct {
	Requires2FA    bool     `json:"requires_2fa"`
	ChallengeToken string   `json:"challenge_token,omitempty"`
	Username       string   `json:"username,omitempty"`
	User           UserInfo `json:"user,omitempty"`
	APIKey         string   `json:"-"`
	KeyPrefix      string   `json:"key_prefix,omitempty"`
}

// ProgressFunc 回報傳輸進度（已完成位元組、總位元組）。
type ProgressFunc func(doneBytes, totalBytes int64)

// ZipEntry 描述 ZIP 壓縮檔內的單一項目（免下載線上預覽）。
type ZipEntry struct {
	Name             string `json:"name"`
	IsDir            bool   `json:"is_dir"`
	UncompressedSize uint64 `json:"uncompressed_size"`
	CompressedSize   uint64 `json:"compressed_size"`
	ModifiedAt       string `json:"modified_at"`
}

// PreviewPayload 封裝桌面預覽視窗所需的所有資料（圖片/影音/PDF/純文字/ZIP）。
type PreviewPayload struct {
	Kind       string     `json:"kind"` // image | video | audio | pdf | text | zip | unsupported
	File       FileItem   `json:"file"`
	URL        string     `json:"url,omitempty"`
	Text       string     `json:"text,omitempty"`
	Editable   bool       `json:"editable"`
	Truncated  bool       `json:"truncated,omitempty"`
	ZipEntries []ZipEntry `json:"zip_entries,omitempty"`
}

// Client 封裝 MyCloud Panel 與 Node HTTP API 呼叫。
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// NewClient 建立 MyCloud API 客戶端。
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  strings.TrimSpace(apiKey),
		httpClient: &http.Client{
			Timeout: 10 * time.Minute,
		},
	}
}

// CheckStatus 檢查伺服器連線與版本資訊。
func (c *Client) CheckStatus(ctx context.Context) (*ServerStatus, error) {
	var out ServerStatus
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/setup/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// LoginWithPassword 使用帳號密碼登入；若未啟用 2FA，會於臨時 Session 自動簽發桌面專用 API Key 並登出臨時 Session。
func (c *Client) LoginWithPassword(ctx context.Context, identifier, password, deviceName string) (*LoginResult, error) {
	jar, _ := cookiejar.New(nil)
	sessClient := &http.Client{
		Timeout: 30 * time.Second,
		Jar:     jar,
	}

	payload := map[string]string{
		"identifier": strings.TrimSpace(identifier),
		"password":   password,
	}
	var resp struct {
		TOTPRequired   bool     `json:"totp_required"`
		ChallengeToken string   `json:"challenge_token"`
		Username       string   `json:"username"`
		User           UserInfo `json:"user"`
		CSRFToken      string   `json:"csrf_token"`
	}
	if err := doSessionJSON(ctx, sessClient, c.baseURL, "", http.MethodPost, "/api/v1/auth/login", payload, &resp); err != nil {
		return nil, err
	}
	if resp.TOTPRequired {
		return &LoginResult{
			Requires2FA:    true,
			ChallengeToken: resp.ChallengeToken,
			Username:       resp.Username,
		}, nil
	}

	rawKey, prefix, err := issueDesktopAPIKey(ctx, sessClient, c.baseURL, resp.CSRFToken, deviceName)
	if err != nil {
		return nil, err
	}
	return &LoginResult{
		Requires2FA: false,
		User:        resp.User,
		APIKey:      rawKey,
		KeyPrefix:   prefix,
	}, nil
}

// Complete2FALogin 完成 TOTP 2FA 驗證並自動簽發桌面專用 API Key。
func (c *Client) Complete2FALogin(ctx context.Context, challengeToken, totpCode, deviceName string) (*LoginResult, error) {
	jar, _ := cookiejar.New(nil)
	sessClient := &http.Client{
		Timeout: 30 * time.Second,
		Jar:     jar,
	}

	payload := map[string]string{
		"challenge_token": strings.TrimSpace(challengeToken),
		"totp_code":       strings.TrimSpace(totpCode),
	}
	var resp struct {
		User      UserInfo `json:"user"`
		CSRFToken string   `json:"csrf_token"`
	}
	if err := doSessionJSON(ctx, sessClient, c.baseURL, "", http.MethodPost, "/api/v1/auth/login/2fa", payload, &resp); err != nil {
		return nil, err
	}
	rawKey, prefix, err := issueDesktopAPIKey(ctx, sessClient, c.baseURL, resp.CSRFToken, deviceName)
	if err != nil {
		return nil, err
	}
	return &LoginResult{
		Requires2FA: false,
		User:        resp.User,
		APIKey:      rawKey,
		KeyPrefix:   prefix,
	}, nil
}

func issueDesktopAPIKey(ctx context.Context, sessClient *http.Client, baseURL, csrfToken, deviceName string) (string, string, error) {
	if strings.TrimSpace(deviceName) == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "Windows"
		}
		deviceName = fmt.Sprintf("MyCloud Desktop (%s)", host)
	}
	reqBody := map[string]any{
		"name":            deviceName,
		"scopes":          []string{"read", "write", "sync", "webdav"},
		"expires_in_days": 0,
	}
	var keyResp struct {
		RawKey string `json:"raw_key"`
		APIKey struct {
			Prefix string `json:"prefix"`
		} `json:"api_key"`
	}
	if err := doSessionJSON(ctx, sessClient, baseURL, csrfToken, http.MethodPost, "/api/v1/api-keys", reqBody, &keyResp); err != nil {
		return "", "", fmt.Errorf("登入成功但建立桌面 API Key 失敗: %w", err)
	}
	// 釋放臨時瀏覽器 Session，後續全面使用獨立 Scoped API Key。
	_ = doSessionJSON(ctx, sessClient, baseURL, csrfToken, http.MethodPost, "/api/v1/auth/logout", map[string]any{}, nil)
	if keyResp.RawKey == "" {
		return "", "", errors.New("伺服器未回傳桌面 API Key")
	}
	return keyResp.RawKey, keyResp.APIKey.Prefix, nil
}

// GetMe 驗證 API Key 並取得目前使用者與個人硬碟列表。
func (c *Client) GetMe(ctx context.Context) (*UserInfo, []DriveInfo, error) {
	var resp struct {
		User   UserInfo    `json:"user"`
		Drives []DriveInfo `json:"drives"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/me", nil, &resp); err != nil {
		return nil, nil, err
	}
	return &resp.User, resp.Drives, nil
}

// ListDrives 取得個人與共用硬碟清單。
func (c *Client) ListDrives(ctx context.Context) ([]DriveInfo, error) {
	var owned struct {
		Drives []DriveInfo `json:"drives"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/drives", nil, &owned); err != nil {
		return nil, err
	}
	var shared struct {
		Drives []DriveInfo `json:"drives"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/v1/drives/shared", nil, &shared); err == nil {
		for _, d := range shared.Drives {
			d.IsShared = true
			owned.Drives = append(owned.Drives, d)
		}
	}
	return owned.Drives, nil
}

// ListFiles 列出指定硬碟資料夾下的檔案與子資料夾。
func (c *Client) ListFiles(ctx context.Context, driveID, parentID string) ([]FileItem, error) {
	path := fmt.Sprintf("/api/v1/drives/%s/files", url.PathEscape(driveID))
	if strings.TrimSpace(parentID) != "" {
		path += "?parent_id=" + url.QueryEscape(parentID)
	}
	var resp struct {
		Files []FileItem `json:"files"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Files, nil
}

// ListSpecialFiles 查詢特殊視圖（recent / starred / trash）或關鍵字搜尋（search）。
func (c *Client) ListSpecialFiles(ctx context.Context, kind, query string) ([]FileItem, error) {
	endpoint := "/api/v1/files/" + kind
	if kind == "search" {
		endpoint += "?q=" + url.QueryEscape(query)
	}
	var resp struct {
		Files []FileItem `json:"files"`
	}
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Files, nil
}

// CreateFolder 於指定硬碟建立新資料夾。
func (c *Client) CreateFolder(ctx context.Context, driveID, parentID, name string) (*FileItem, error) {
	var resp struct {
		File FileItem `json:"file"`
	}
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/folders", map[string]string{
		"drive_id":  driveID,
		"parent_id": parentID,
		"name":      strings.TrimSpace(name),
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp.File, nil
}

// UpdateFile 重新命名檔案、移動資料夾或切換星號。
func (c *Client) UpdateFile(ctx context.Context, fileID string, patch map[string]any) error {
	return c.doJSON(ctx, http.MethodPatch, "/api/v1/files/"+url.PathEscape(fileID), patch, nil)
}

// DeleteFile 將檔案移至垃圾桶或永久刪除。
func (c *Client) DeleteFile(ctx context.Context, fileID string, permanent bool) error {
	endpoint := "/api/v1/files/" + url.PathEscape(fileID)
	if permanent {
		endpoint += "?permanent=true"
	}
	return c.doJSON(ctx, http.MethodDelete, endpoint, nil, nil)
}

// RestoreFile 從垃圾桶還原檔案。
func (c *Client) RestoreFile(ctx context.Context, fileID string) error {
	return c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(fileID)+"/restore", map[string]any{}, nil)
}

const maxPreviewTextBytes = 2 * 1024 * 1024 // 桌面文字預覽上限 2 MiB

// DetectPreviewKind 依副檔名與 MIME 類型判斷最適合的桌面預覽模式。
func DetectPreviewKind(fileName, mimeType string) string {
	ext := strings.ToLower(filepath.Ext(fileName))
	mimeLower := strings.ToLower(strings.TrimSpace(mimeType))

	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".svg", ".ico", ".avif":
		return "image"
	case ".mp4", ".webm", ".mov", ".m4v", ".mkv", ".ogv":
		return "video"
	case ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac", ".opus":
		return "audio"
	case ".pdf":
		return "pdf"
	case ".zip":
		return "zip"
	case ".txt", ".md", ".markdown", ".json", ".yaml", ".yml", ".toml", ".xml", ".csv", ".log",
		".ini", ".conf", ".env", ".go", ".ts", ".tsx", ".js", ".jsx", ".vue", ".html", ".css",
		".scss", ".py", ".rs", ".java", ".c", ".cpp", ".h", ".cs", ".sh", ".ps1", ".bat", ".sql":
		return "text"
	}

	switch {
	case strings.HasPrefix(mimeLower, "image/"):
		return "image"
	case strings.HasPrefix(mimeLower, "video/"):
		return "video"
	case strings.HasPrefix(mimeLower, "audio/"):
		return "audio"
	case mimeLower == "application/pdf":
		return "pdf"
	case mimeLower == "application/zip" || mimeLower == "application/x-zip-compressed":
		return "zip"
	case strings.HasPrefix(mimeLower, "text/") || strings.Contains(mimeLower, "json") || strings.Contains(mimeLower, "xml"):
		return "text"
	default:
		return "unsupported"
	}
}

// GetFilePreview 依據檔案類型自動簽發對應預覽票券或抓取文字／ZIP 目錄內容。
func (c *Client) GetFilePreview(ctx context.Context, item FileItem) (*PreviewPayload, error) {
	kind := DetectPreviewKind(item.Name, item.MimeType)
	payload := &PreviewPayload{
		Kind: kind,
		File: item,
	}

	switch kind {
	case "unsupported":
		return payload, nil
	case "zip":
		var aux struct {
			ZipListURL string `json:"zip_list_url"`
		}
		if err := c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(item.ID)+"/aux-tickets", map[string]any{}, &aux); err != nil {
			return nil, err
		}
		zipURL := aux.ZipListURL
		if strings.HasPrefix(zipURL, "/") {
			zipURL = c.baseURL + zipURL
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, zipURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, parseAPIError(resp.StatusCode, raw)
		}
		var listResp struct {
			Entries []ZipEntry `json:"entries"`
		}
		if err := json.Unmarshal(raw, &listResp); err != nil {
			return nil, err
		}
		payload.ZipEntries = listResp.Entries
		return payload, nil
	}

	purpose := "download"
	if kind == "image" {
		purpose = "preview_image"
	} else if kind == "video" || kind == "audio" {
		purpose = "preview_media"
	}

	var ticket struct {
		URL  string   `json:"url"`
		File FileItem `json:"file"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(item.ID)+"/download-ticket", map[string]string{
		"purpose": purpose,
	}, &ticket); err != nil {
		return nil, err
	}
	signedURL := ticket.URL
	if strings.HasPrefix(signedURL, "/") {
		signedURL = c.baseURL + signedURL
	}
	if ticket.File.ID != "" {
		payload.File = ticket.File
	}
	payload.URL = signedURL

	if kind == "text" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxPreviewTextBytes+1))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, parseAPIError(resp.StatusCode, data)
		}
		if len(data) > maxPreviewTextBytes {
			data = data[:maxPreviewTextBytes]
			payload.Truncated = true
		}
		payload.Text = string(data)
		payload.Editable = !payload.Truncated && !payload.File.IsTrashed
	}
	return payload, nil
}

// SaveTextFileContent 將編輯後的純文字／程式碼內容寫回伺服器（自動建立新歷史版本）。
func (c *Client) SaveTextFileContent(ctx context.Context, fileID, content string) (*FileItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.baseURL+"/api/v1/files/"+url.PathEscape(fileID)+"/content", strings.NewReader(content))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	req.Header.Set("User-Agent", "MyCloudDesktop/2.0.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, raw)
	}
	var out struct {
		File FileItem `json:"file"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return &out.File, nil
}

// UploadFileResult 描述原生分片上傳結果。
type UploadFileResult struct {
	FileID     string
	InstantHit bool
}

// UploadFile 執行原生分片上傳（自動計算 SHA-256 觸發同節點秒傳、逐片 X-Chunk-SHA256 校驗、自動續簽 Token 與背景完成輪詢）。
func (c *Client) UploadFile(
	ctx context.Context,
	driveID, parentID, localPath string,
	chunkSize int64,
	conflictAction string,
	onProgress ProgressFunc,
) (*UploadFileResult, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("不可直接將資料夾作為單一檔案上傳")
	}
	if chunkSize <= 0 {
		chunkSize = 16 * 1024 * 1024
	}
	if conflictAction == "" {
		conflictAction = "keep_both"
	}

	// 先計算整檔 SHA-256，讓支援秒傳的節點免傳輸即可瞬間完成。
	fileHash, err := computeFileSHA256(ctx, localPath)
	if err != nil {
		return nil, err
	}

	mimeType := mime.TypeByExtension(filepath.Ext(localPath))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	var createResp struct {
		Instant bool `json:"instant"`
		File    struct {
			ID string `json:"id"`
		} `json:"file"`
		Upload struct {
			ID          string `json:"id"`
			ChunkSize   int64  `json:"chunk_size"`
			TotalChunks int    `json:"total_chunks"`
		} `json:"upload"`
		NodeBaseURL string `json:"node_base_url"`
		UploadToken string `json:"upload_token"`
	}

	err = c.doJSON(ctx, http.MethodPost, "/api/v1/uploads", map[string]any{
		"drive_id":        driveID,
		"parent_id":       parentID,
		"file_name":       filepath.Base(localPath),
		"mime_type":       mimeType,
		"total_bytes":     info.Size(),
		"chunk_size":      chunkSize,
		"conflict_action": conflictAction,
		"sha256":          fileHash,
	}, &createResp)
	if err != nil {
		return nil, err
	}

	if createResp.Instant {
		if onProgress != nil {
			onProgress(info.Size(), info.Size())
		}
		return &UploadFileResult{FileID: createResp.File.ID, InstantHit: true}, nil
	}

	nodeBase := createResp.NodeBaseURL
	if strings.HasPrefix(nodeBase, "/") {
		nodeBase = c.baseURL + nodeBase
	}
	nodeBase = strings.TrimRight(nodeBase, "/")
	effChunkSize := createResp.Upload.ChunkSize
	if effChunkSize <= 0 {
		effChunkSize = chunkSize
	}
	totalChunks := createResp.Upload.TotalChunks
	if totalChunks <= 0 {
		totalChunks = 1
	}

	f, err := os.Open(localPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	token := createResp.UploadToken
	tokenIssuedAt := time.Now()
	var uploadedBytes int64

	buf := make([]byte, effChunkSize)
	for idx := 0; idx < totalChunks; idx++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// 若傳輸超過 3.5 分鐘，主動續簽短效 Upload Token 避免 5 分鐘過期。
		if time.Since(tokenIssuedAt) > 210*time.Second {
			var refreshResp struct {
				UploadToken string `json:"upload_token"`
			}
			if rErr := c.doJSON(ctx, http.MethodPost, "/api/v1/uploads/"+url.PathEscape(createResp.Upload.ID)+"/refresh-token", map[string]any{}, &refreshResp); rErr == nil && refreshResp.UploadToken != "" {
				token = refreshResp.UploadToken
				tokenIssuedAt = time.Now()
			}
		}

		offset := int64(idx) * effChunkSize
		remaining := info.Size() - offset
		toRead := effChunkSize
		if remaining < toRead {
			toRead = remaining
		}
		if toRead < 0 {
			toRead = 0
		}
		chunkData := buf[:toRead]
		if toRead > 0 {
			if _, err := io.ReadFull(io.NewSectionReader(f, offset, toRead), chunkData); err != nil {
				return nil, err
			}
		}
		sum := sha256.Sum256(chunkData)
		chunkURL := fmt.Sprintf("%s/uploads/%s/chunks/%d", nodeBase, url.PathEscape(createResp.Upload.ID), idx)
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, chunkURL, bytes.NewReader(chunkData))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("上傳第 %d 分片失敗 (HTTP %d): %s", idx, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		uploadedBytes += toRead
		if onProgress != nil {
			onProgress(uploadedBytes, info.Size())
		}
	}

	// 通知節點執行整檔校驗與提交
	completeURL := fmt.Sprintf("%s/uploads/%s/complete", nodeBase, url.PathEscape(createResp.Upload.ID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, completeURL, bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("提交上傳校驗失敗 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	// 輪詢 Panel 確認背景校驗完成
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var statusResp struct {
			Upload struct {
				Status       string `json:"status"`
				FileID       string `json:"file_id"`
				ErrorMessage string `json:"error_message"`
			} `json:"upload"`
		}
		if err := c.doJSON(ctx, http.MethodGet, "/api/v1/uploads/"+url.PathEscape(createResp.Upload.ID), nil, &statusResp); err != nil {
			return nil, err
		}
		switch statusResp.Upload.Status {
		case "completed":
			return &UploadFileResult{FileID: statusResp.Upload.FileID, InstantHit: false}, nil
		case "failed", "cancelled", "expired":
			msg := statusResp.Upload.ErrorMessage
			if msg == "" {
				msg = statusResp.Upload.Status
			}
			return nil, fmt.Errorf("伺服器校驗上傳失敗: %s", msg)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil, errors.New("等待伺服器完成檔案校驗逾時")
}

// DownloadFile 簽發下載 Signed URL 並以 HTTP Range 支援斷點續傳下載至本機路徑。
func (c *Client) DownloadFile(ctx context.Context, fileID, destPath string, onProgress ProgressFunc) error {
	var ticket struct {
		URL  string   `json:"url"`
		File FileItem `json:"file"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/files/"+url.PathEscape(fileID)+"/download-ticket", map[string]string{
		"purpose": "download",
	}, &ticket); err != nil {
		return err
	}
	dlURL := ticket.URL
	if strings.HasPrefix(dlURL, "/") {
		dlURL = c.baseURL + dlURL
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return err
	}
	partPath := destPath + ".mycloudpart"
	var existingSize int64
	if st, err := os.Stat(partPath); err == nil {
		existingSize = st.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return err
	}
	if existingSize > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existingSize))
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var outFile *os.File
	var doneBytes int64
	switch resp.StatusCode {
	case http.StatusPartialContent:
		outFile, err = os.OpenFile(partPath, os.O_APPEND|os.O_WRONLY, 0o640)
		doneBytes = existingSize
	case http.StatusOK:
		outFile, err = os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
		doneBytes = 0
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("下載檔案失敗 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err != nil {
		return err
	}

	totalBytes := ticket.File.SizeBytes
	if totalBytes <= 0 && resp.ContentLength > 0 {
		totalBytes = doneBytes + resp.ContentLength
	}

	buf := make([]byte, 128*1024)
	for {
		if err := ctx.Err(); err != nil {
			outFile.Close()
			return err
		}
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := outFile.Write(buf[:n]); wErr != nil {
				outFile.Close()
				return wErr
			}
			doneBytes += int64(n)
			if onProgress != nil {
				onProgress(doneBytes, totalBytes)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			outFile.Close()
			return rErr
		}
	}
	if err := outFile.Close(); err != nil {
		return err
	}
	return os.Rename(partPath, destPath)
}

func (c *Client) doJSON(ctx context.Context, method, endpoint string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+endpoint, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	req.Header.Set("User-Agent", "MyCloudDesktop/2.0.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, raw)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func doSessionJSON(ctx context.Context, client *http.Client, baseURL, csrfToken, method, endpoint string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+endpoint, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrfToken != "" {
		req.Header.Set("X-CSRF-Token", csrfToken)
	}
	req.Header.Set("User-Agent", "MyCloudDesktop/2.0.0")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, raw)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func parseAPIError(status int, raw []byte) error {
	var errObj struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &errObj) == nil {
		if errObj.Error != "" {
			return errors.New(errObj.Error)
		}
		if errObj.Message != "" {
			return errors.New(errObj.Message)
		}
	}
	return fmt.Errorf("伺服器回應錯誤 (HTTP %d): %s", status, strings.TrimSpace(string(raw)))
}

func computeFileSHA256(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, 256*1024)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, rErr := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return "", rErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
