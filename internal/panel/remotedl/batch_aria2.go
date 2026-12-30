package remotedl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// BatchSubmitRequest 定義批次提交多個離線下載連結的參數。
type BatchSubmitRequest struct {
	DriveID       string            `json:"drive_id"`
	ParentID      string            `json:"parent_id"`
	URLs          []string          `json:"urls"`
	CustomHeaders map[string]string `json:"custom_headers,omitempty"`
}

// BatchSubmitItem 記錄批次中單一連結的提交結果。
type BatchSubmitItem struct {
	URL   string                     `json:"url"`
	Task  *domain.RemoteDownloadTask `json:"task,omitempty"`
	Error string                     `json:"error,omitempty"`
}

// allowedCustomHeaderWhitelist 僅允許安全常用的下載標頭，防止偽造 Host 或系統內部標頭。
var allowedCustomHeaderWhitelist = map[string]bool{
	"authorization": true,
	"referer":       true,
	"user-agent":    true,
	"cookie":        true,
	"accept":        true,
}

// SanitizeCustomHeaders 過濾並驗證使用者提供的自訂 HTTP 標頭。
func SanitizeCustomHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string)
	for k, v := range in {
		lk := strings.ToLower(strings.TrimSpace(k))
		if !allowedCustomHeaderWhitelist[lk] {
			continue
		}
		val := strings.TrimSpace(v)
		if val == "" || strings.ContainsAny(val, "\r\n") {
			continue
		}
		out[k] = val
	}
	return out
}

// SubmitBatch 批次建立多個離線下載任務（受管理後台 batch_enabled 開關控管）。
func (s *Service) SubmitBatch(ctx context.Context, user *domain.User, req BatchSubmitRequest) ([]BatchSubmitItem, error) {
	cfg := s.featMgr.Get(ctx)
	if !cfg.RemoteDownload.Enabled {
		return nil, errors.New("管理員目前已停用離線下載功能")
	}
	if !cfg.RemoteDownload.BatchEnabled {
		return nil, errors.New("管理員目前已停用離線下載批次提交功能")
	}
	if len(req.URLs) == 0 {
		return nil, errors.New("請至少提供一個下載連結")
	}
	if len(req.URLs) > 20 {
		return nil, errors.New("單次批次提交上限為 20 個連結")
	}

	// 預先驗證目標硬碟存在且使用者具備寫入權限，防止 magnet 連結繞過硬碟權限與配額檢查
	drive, dErr := s.store.GetDriveByID(ctx, req.DriveID)
	if dErr != nil {
		return nil, domain.ErrNotFound
	}
	if drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin {
		member, mErr := s.store.GetDriveMember(ctx, drive.ID, user.ID)
		if mErr != nil || (member.Role != "owner" && member.Role != "admin" && member.Role != "editor") {
			return nil, domain.ErrForbidden
		}
	}

	results := make([]BatchSubmitItem, 0, len(req.URLs))
	aria2Count := 0
	for _, raw := range req.URLs {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		// 若為 magnet:// 連結且已啟用 aria2 RPC 外掛，交由 aria2 處理（仍須受並發與剩餘配額限制）
		if strings.HasPrefix(strings.ToLower(u), "magnet:") {
			if !cfg.Integrations.Aria2Enabled {
				results = append(results, BatchSubmitItem{URL: u, Error: "尚未於管理後台啟用 aria2 RPC 外掛，無法處理磁力連結"})
				continue
			}
			avail := drive.QuotaBytes - drive.UsedBytes - drive.ReservedBytes - drive.TrashBytes - drive.VersionBytes
			if avail <= 0 {
				results = append(results, BatchSubmitItem{URL: u, Error: "目標硬碟剩餘容量不足"})
				continue
			}
			active, aErr := s.store.CountActiveRemoteDownloadsByUser(ctx, user.ID)
			if aErr != nil || active+aria2Count >= cfg.RemoteDownload.MaxConcurrentPerUser {
				results = append(results, BatchSubmitItem{URL: u, Error: fmt.Sprintf("已達同時進行離線下載上限（%d 個任務）", cfg.RemoteDownload.MaxConcurrentPerUser)})
				continue
			}
			if _, err := AddAria2URI(ctx, cfg.Integrations.Aria2RPCURL, cfg.Integrations.Aria2Secret, u); err != nil {
				results = append(results, BatchSubmitItem{URL: u, Error: "提交至 aria2 失敗: " + err.Error()})
			} else {
				aria2Count++
				results = append(results, BatchSubmitItem{URL: u})
			}
			continue
		}

		task, err := s.Submit(ctx, user, SubmitRequest{
			DriveID:  req.DriveID,
			ParentID: req.ParentID,
			URL:      u,
		})
		if err != nil {
			results = append(results, BatchSubmitItem{URL: u, Error: err.Error()})
		} else {
			results = append(results, BatchSubmitItem{URL: u, Task: task})
		}
	}
	return results, nil
}

// AddAria2URI 透過標準 JSON-RPC 2.0 將 HTTP/Magnet 任務推送至外部 aria2c 服務（純 Go，零依賴）。
func AddAria2URI(ctx context.Context, rpcURL, secret, targetURI string) (string, error) {
	rpcURL = strings.TrimSpace(rpcURL)
	if rpcURL == "" {
		return "", errors.New("尚未設定 aria2 JSON-RPC 網址")
	}
	params := make([]any, 0, 2)
	if strings.TrimSpace(secret) != "" {
		params = append(params, "token:"+strings.TrimSpace(secret))
	}
	params = append(params, []string{targetURI})

	reqBody, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "mycloud",
		"method":  "aria2.addUri",
		"params":  params,
	})
	if err != nil {
		return "", err
	}
	// aria2 通常部署於本機或內網，因此允許本機 loopback 連線但不自動重導向
	client := security.NewSafeHTTPClient(10*time.Second, false)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, rpcURL, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("aria2 RPC 回傳 HTTP %d", resp.StatusCode)
	}
	var rpcResp struct {
		Result string `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rpcResp); err != nil {
		return "", err
	}
	if rpcResp.Error != nil {
		return "", errors.New(rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}
