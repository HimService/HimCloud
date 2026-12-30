package remotedl

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// NodeResolver 抽象取得本機／遠端 NodeClient 的能力。
type NodeResolver interface {
	ClientForNode(nodeID string) (protocol.NodeClient, error)
}

// Service 管理離線下載任務佇列、SSRF 防護、背景下載與寫入目標儲存節點。
type Service struct {
	store       domain.FullStore
	featMgr     *features.Manager
	nodeRes     NodeResolver
	signer      *security.TokenSigner
	nodeBaseURL func(node *domain.Node) string
	logger      *slog.Logger

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
}

// NewService 建立離線下載服務。
func NewService(
	store domain.FullStore,
	featMgr *features.Manager,
	nodeRes NodeResolver,
	signer *security.TokenSigner,
	nodeBaseURL func(node *domain.Node) string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:       store,
		featMgr:     featMgr,
		nodeRes:     nodeRes,
		signer:      signer,
		nodeBaseURL: nodeBaseURL,
		logger:      logger,
		cancels:     make(map[string]context.CancelFunc),
	}
}

// SubmitRequest 定義使用者提交離線下載的參數。
type SubmitRequest struct {
	DriveID  string `json:"drive_id"`
	ParentID string `json:"parent_id"`
	URL      string `json:"url"`
	FileName string `json:"file_name"`
}

// ValidateTargetURL 依據後台策略檢查 URL 協定、網域白名單／黑名單與主機格式。
func ValidateTargetURL(rawURL string, policy features.RemoteDownloadSettings) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, errors.New("無效的下載網址格式")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("離線下載僅支援 http:// 或 https:// 連結")
	}
	if u.User != nil {
		return nil, errors.New("離線下載網址不可包含嵌入式帳號或密碼")
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("下載網址缺少有效的主機名稱")
	}
	if !features.MatchDomainPolicy(host, policy.AllowedDomains, policy.BlockedDomains) {
		return nil, fmt.Errorf("網域 %s 不在管理員允許的離線下載清單中", host)
	}
	if policy.BlockPrivateIP {
		if ip := net.ParseIP(host); ip != nil && security.IsPrivateOrReservedIP(ip) {
			return nil, errors.New("安全策略已封鎖存取內網或本機 IP 位址")
		}
	}
	return u, nil
}

// isBlockedIP 委派給全域 SSRF 防護檢查（含私網、迴路、Link-Local、CGNAT 與保留網段）。
func isBlockedIP(ip net.IP) bool {
	return security.IsPrivateOrReservedIP(ip)
}

// Submit 驗證管理員開關、限制與使用者權限後建立離線下載任務並於背景啟動。
func (s *Service) Submit(ctx context.Context, user *domain.User, req SubmitRequest) (*domain.RemoteDownloadTask, error) {
	cfg := s.featMgr.Get(ctx)
	if !cfg.RemoteDownload.Enabled {
		return nil, errors.New("管理員目前已停用離線下載功能")
	}
	parsedURL, err := ValidateTargetURL(req.URL, cfg.RemoteDownload)
	if err != nil {
		return nil, err
	}
	active, err := s.store.CountActiveRemoteDownloadsByUser(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	if active >= cfg.RemoteDownload.MaxConcurrentPerUser {
		return nil, fmt.Errorf("已達同時進行離線下載上限（%d 個任務）", cfg.RemoteDownload.MaxConcurrentPerUser)
	}

	drive, err := s.store.GetDriveByID(ctx, req.DriveID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if drive.OwnerUserID != user.ID && user.Role != domain.RoleAdmin {
		member, mErr := s.store.GetDriveMember(ctx, drive.ID, user.ID)
		if mErr != nil || (member.Role != "owner" && member.Role != "admin" && member.Role != "editor") {
			return nil, domain.ErrForbidden
		}
	}

	parentID := strings.TrimSpace(req.ParentID)
	if parentID != "" {
		parent, pErr := s.store.GetFileByID(ctx, parentID)
		if pErr != nil || parent == nil || parent.DriveID != drive.ID || !parent.IsDir || parent.IsTrashed {
			return nil, errors.New("請選擇同一硬碟內有效的目標資料夾")
		}
	}

	fileName := sanitizeFileName(req.FileName)
	if fileName == "" {
		fileName = sanitizeFileName(path.Base(parsedURL.Path))
	}
	if fileName == "" || fileName == "." || fileName == "/" {
		fileName = "download-" + time.Now().UTC().Format("20060102-150405")
	}

	now := time.Now().UTC()
	task := &domain.RemoteDownloadTask{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		DriveID:   drive.ID,
		ParentID:  strings.TrimSpace(req.ParentID),
		URL:       parsedURL.String(),
		FileName:  fileName,
		Status:    "queued",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateRemoteDownload(ctx, task); err != nil {
		return nil, err
	}

	runCtx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.RemoteDownload.TimeoutSeconds)*time.Second)
	s.mu.Lock()
	s.cancels[task.ID] = cancel
	s.mu.Unlock()

	go s.execute(runCtx, cancel, task, user, drive, cfg)
	return task, nil
}

// Cancel 取消進行中的離線下載任務。
func (s *Service) Cancel(ctx context.Context, taskID, userID string) error {
	task, err := s.store.GetRemoteDownloadByID(ctx, taskID)
	if err != nil {
		return err
	}
	if task.UserID != userID {
		return domain.ErrForbidden
	}
	s.mu.Lock()
	cancel, ok := s.cancels[taskID]
	s.mu.Unlock()
	if ok {
		cancel()
	}
	if task.Status == "queued" || task.Status == "downloading" {
		return s.store.UpdateRemoteDownloadProgress(ctx, taskID, "canceled", task.DownloadedBytes, task.TotalBytes, task.FileName, "", "使用者已取消任務")
	}
	return s.store.DeleteRemoteDownload(ctx, taskID, userID)
}

func (s *Service) execute(ctx context.Context, cancel context.CancelFunc, task *domain.RemoteDownloadTask, user *domain.User, drive *domain.Drive, cfg features.Settings) {
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.cancels, task.ID)
		s.mu.Unlock()
	}()

	fail := func(msg string) {
		status := "failed"
		if errors.Is(ctx.Err(), context.Canceled) {
			status = "canceled"
			msg = "使用者已取消任務"
		}
		_ = s.store.UpdateRemoteDownloadProgress(context.Background(), task.ID, status, task.DownloadedBytes, task.TotalBytes, task.FileName, "", msg)
	}

	plan, err := s.store.GetPlanByID(ctx, user.PlanID)
	if err != nil {
		fail("讀取使用者方案失敗")
		return
	}
	maxBytes := computeMaxBytes(cfg.RemoteDownload.MaxFileSizeMB, plan.MaxFileSizeGB, drive)
	if maxBytes <= 0 {
		fail("目標硬碟剩餘容量不足")
		return
	}
	// 檢查使用者本月剩餘流量額度，防止透過離線下載繞過月流量上限
	if plan.Policy.MonthlyGB > 0 {
		up, down, uErr := s.store.GetMonthlyUsage(ctx, user.ID, time.Now().UTC().Format("2006-01"))
		if uErr != nil {
			fail("讀取本月流量額度失敗")
			return
		}
		monthlyRemain := (plan.Policy.MonthlyGB << 30) - up - down
		if monthlyRemain <= 0 {
			fail("本月流量額度不足")
			return
		}
		if monthlyRemain < maxBytes {
			maxBytes = monthlyRemain
		}
	}

	client := s.buildSafeHTTPClient(cfg.RemoteDownload)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, task.URL, nil)
	if err != nil {
		fail("建立下載請求失敗: " + err.Error())
		return
	}
	req.Header.Set("User-Agent", "MyCloud-RemoteDownloader/1.7")

	resp, err := client.Do(req)
	if err != nil {
		fail("無法下載遠端檔案: " + err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fail(fmt.Sprintf("遠端伺服器回應錯誤狀態碼 %d", resp.StatusCode))
		return
	}
	if resp.ContentLength > 0 && resp.ContentLength > maxBytes {
		fail(fmt.Sprintf("遠端檔案大小（%d bytes）超過允許上限（%d bytes）", resp.ContentLength, maxBytes))
		return
	}

	// 若未指定檔名，嘗試從 Content-Disposition 解析
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, err := mime.ParseMediaType(cd); err == nil {
			if fn := sanitizeFileName(params["filename"]); fn != "" {
				task.FileName = fn
			}
		}
	}
	mimeType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if idx := strings.Index(mimeType, ";"); idx > 0 {
		mimeType = strings.TrimSpace(mimeType[:idx])
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	task.TotalBytes = resp.ContentLength
	_ = s.store.UpdateRemoteDownloadProgress(ctx, task.ID, "downloading", 0, task.TotalBytes, task.FileName, "", "")

	tmpFile, err := os.CreateTemp("", "mycloud-rdl-*")
	if err != nil {
		fail("建立暫存檔失敗: " + err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	buf := make([]byte, 256*1024)
	var written int64
	lastReport := time.Now()

	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxBytes {
				fail(fmt.Sprintf("下載資料量超過允許上限（%d bytes）", maxBytes))
				return
			}
			if _, wErr := tmpFile.Write(buf[:n]); wErr != nil {
				fail("寫入暫存檔失敗: " + wErr.Error())
				return
			}
			_, _ = hasher.Write(buf[:n])
			task.DownloadedBytes = written
			if time.Since(lastReport) >= time.Second {
				_ = s.store.UpdateRemoteDownloadProgress(ctx, task.ID, "downloading", written, task.TotalBytes, task.FileName, "", "")
				lastReport = time.Now()
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			fail("下載過程連線中斷: " + readErr.Error())
			return
		}
	}
	if err := tmpFile.Sync(); err != nil {
		fail("同步暫存檔失敗: " + err.Error())
		return
	}
	fileSHA := hex.EncodeToString(hasher.Sum(nil))
	task.TotalBytes = written
	task.DownloadedBytes = written

	// 優先檢查同節點同使用者秒傳去重
	var objectID string
	if cfg.Security.InstantUploadEnabled {
		if existingObj, found, err := s.store.FindExistingObjectBySHA256OnNode(ctx, drive.NodeID, user.ID, fileSHA, written); err == nil && found {
			objectID = existingObj
		}
	}

	if objectID == "" {
		objID, err := s.saveToNode(ctx, tmpFile, written, drive, task.FileName)
		if err != nil {
			fail("寫入儲存節點失敗: " + err.Error())
			return
		}
		objectID = objID
	}

	now := time.Now().UTC()
	fileNode := &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   drive.ID,
		ParentID:  task.ParentID,
		Name:      task.FileName,
		IsDir:     false,
		MimeType:  mimeType,
		SizeBytes: written,
		ObjectID:  objectID,
		SHA256:    fileSHA,
		CreatedBy: user.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateFile(ctx, fileNode); err != nil {
		fail("建立雲端檔案紀錄失敗: " + err.Error())
		return
	}
	_ = s.store.AddDailyUsage(ctx, user.ID, written, 0)
	_ = s.store.ReconcileDriveUsage(ctx, drive.ID)
	_ = s.store.UpdateRemoteDownloadProgress(context.Background(), task.ID, "completed", written, written, task.FileName, fileNode.ID, "")
}

func (s *Service) saveToNode(ctx context.Context, tmpFile *os.File, size int64, drive *domain.Drive, fileName string) (string, error) {
	if _, err := tmpFile.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	node, err := s.store.GetNodeByID(ctx, drive.NodeID)
	if err != nil {
		return "", err
	}
	nc, err := s.nodeRes.ClientForNode(drive.NodeID)
	if err != nil {
		return "", err
	}

	// 小檔案直接走 SaveInline（本機節點上限 64 MiB，遠端節點上限 8 MiB）
	inlineLimit := int64(8 * 1024 * 1024)
	if node.IsLocal {
		inlineLimit = 64 * 1024 * 1024
	}
	if size <= inlineLimit {
		data, err := io.ReadAll(tmpFile)
		if err != nil {
			return "", err
		}
		saved, err := nc.SaveInline(ctx, protocol.SaveInlineObjectRequest{
			DriveID: drive.ID,
			Data:    data,
		})
		if err != nil {
			return "", err
		}
		return saved.ObjectID, nil
	}

	// 大檔案改走標準 Node 分片上傳管線
	if s.signer == nil || s.nodeBaseURL == nil {
		return "", errors.New("系統未設定大檔節點上傳通道")
	}
	const chunkSize int64 = 16 * 1024 * 1024
	uploadID := uuid.NewString()
	exp := time.Now().UTC().Add(2 * time.Hour)
	if err := nc.CreateUpload(ctx, protocol.UploadRequest{
		UploadID:   uploadID,
		DriveID:    drive.ID,
		FileName:   fileName,
		TotalBytes: size,
		ChunkSize:  chunkSize,
		ExpiresAt:  exp.Unix(),
	}); err != nil {
		return "", err
	}
	nodeToken, err := s.signer.ForNode(node.ID).Sign(security.TransferClaims{
		DriveID:  drive.ID,
		NodeID:   node.ID,
		UploadID: uploadID,
		Scope:    security.ScopeUpload,
	}, 2*time.Hour)
	if err != nil {
		_ = nc.CancelJob(ctx, uploadID)
		return "", err
	}

	base := strings.TrimRight(s.nodeBaseURL(node), "/")
	httpClient := &http.Client{Timeout: 10 * time.Minute}
	totalChunks := int((size + chunkSize - 1) / chunkSize)
	for i := 0; i < totalChunks; i++ {
		offset := int64(i) * chunkSize
		partLen := min(chunkSize, size-offset)
		partBuf := make([]byte, partLen)
		if _, err := io.ReadFull(tmpFile, partBuf); err != nil {
			_ = nc.CancelJob(ctx, uploadID)
			return "", err
		}
		sum := sha256.Sum256(partBuf)
		chunkURL := fmt.Sprintf("%s/uploads/%s/chunks/%d", base, url.PathEscape(uploadID), i)
		putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, chunkURL, bytes.NewReader(partBuf))
		if err != nil {
			_ = nc.CancelJob(ctx, uploadID)
			return "", err
		}
		putReq.Header.Set("Authorization", "Bearer "+nodeToken)
		putReq.Header.Set("X-Chunk-SHA256", hex.EncodeToString(sum[:]))
		putReq.ContentLength = partLen
		putResp, err := httpClient.Do(putReq)
		if err != nil {
			_ = nc.CancelJob(ctx, uploadID)
			return "", err
		}
		_, _ = io.Copy(io.Discard, putResp.Body)
		_ = putResp.Body.Close()
		if putResp.StatusCode >= 300 {
			_ = nc.CancelJob(ctx, uploadID)
			return "", fmt.Errorf("分片 %d 上傳失敗 (HTTP %d)", i, putResp.StatusCode)
		}
	}

	// 通知 Node 合併並輪詢完成結果
	compURL := fmt.Sprintf("%s/uploads/%s/complete", base, url.PathEscape(uploadID))
	compReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, compURL, nil)
	compReq.Header.Set("Authorization", "Bearer "+nodeToken)
	compResp, err := httpClient.Do(compReq)
	if err != nil {
		return "", err
	}
	_, _ = io.Copy(io.Discard, compResp.Body)
	_ = compResp.Body.Close()
	if compResp.StatusCode >= 300 {
		return "", fmt.Errorf("節點完成合併失敗 (HTTP %d)", compResp.StatusCode)
	}

	statusURL := fmt.Sprintf("%s/uploads/%s/status", base, url.PathEscape(uploadID))
	for attempt := 0; attempt < 600; attempt++ {
		stReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, statusURL, nil)
		stReq.Header.Set("Authorization", "Bearer "+nodeToken)
		stResp, err := httpClient.Do(stReq)
		if err != nil {
			return "", err
		}
		var st struct {
			Status       string `json:"status"`
			ObjectID     string `json:"object_id"`
			ErrorMessage string `json:"error_message"`
		}
		_ = json.NewDecoder(stResp.Body).Decode(&st)
		_ = stResp.Body.Close()
		if st.Status == "completed" && st.ObjectID != "" {
			return st.ObjectID, nil
		}
		if st.Status == "failed" || st.Status == "canceled" || st.Status == "cancelled" {
			return "", errors.New("節點校驗檔案失敗: " + st.ErrorMessage)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return "", errors.New("等待節點完成整檔校驗逾時")
}

func (s *Service) buildSafeHTTPClient(policy features.RemoteDownloadSettings) *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, fmt.Errorf("無法解析主機 %s", host)
			}
			var targetIP net.IP
			for _, ipAddr := range ips {
				if policy.BlockPrivateIP && isBlockedIP(ipAddr.IP) {
					return nil, fmt.Errorf("SSRF 防護：目標位址 %s 屬於受封鎖的內網或本機網段", ipAddr.IP.String())
				}
				if targetIP == nil {
					targetIP = ipAddr.IP
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(targetIP.String(), port))
		},
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重新導向次數過多")
			}
			_, err := ValidateTargetURL(req.URL.String(), policy)
			return err
		},
	}
}

func computeMaxBytes(policyMaxMB int64, planMaxFileGB int64, drive *domain.Drive) int64 {
	avail := drive.QuotaBytes - drive.UsedBytes - drive.ReservedBytes - drive.TrashBytes - drive.VersionBytes
	if avail <= 0 {
		return 0
	}
	limit := avail
	if policyMaxMB > 0 {
		mbBytes := policyMaxMB * 1024 * 1024
		if mbBytes < limit {
			limit = mbBytes
		}
	}
	if planMaxFileGB > 0 {
		gbBytes := planMaxFileGB * 1024 * 1024 * 1024
		if gbBytes < limit {
			limit = gbBytes
		}
	}
	return limit
}

func sanitizeFileName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.ReplaceAll(name, "\\", "")
	name = strings.ReplaceAll(name, "/", "")
	name = strings.ReplaceAll(name, "..", "")
	if len(name) > 200 {
		name = name[:200]
	}
	return name
}
