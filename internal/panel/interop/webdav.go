package interop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	maxWebDAVLocalPutBytes  = 64 * 1024 * 1024
	maxWebDAVRemotePutBytes = 8 * 1024 * 1024
)

// WebDAVHandler 提供完整 WebDAV 介面（OPTIONS/PROPFIND/GET/HEAD/PUT/MKCOL/DELETE/MOVE/COPY/LOCK/UNLOCK），
// 支援 Windows 檔案總管、macOS Finder、rclone 等相容客戶端以 Basic Auth（帳號 + API Key）掛載與讀寫。
type WebDAVHandler struct {
	store        domain.FullStore
	signer       *security.TokenSigner
	nodeResolver NodeClientResolver
	featMgr      *features.Manager
	nodeBaseURL  func(node *domain.Node) string
}

// NewWebDAVHandler 建立 WebDAV 處理器。
func NewWebDAVHandler(store domain.FullStore, signer *security.TokenSigner, nodeBaseURL func(node *domain.Node) string) *WebDAVHandler {
	return &WebDAVHandler{
		store:       store,
		signer:      signer,
		nodeBaseURL: nodeBaseURL,
	}
}

// SetNodeResolver 注入節點客戶端解析器，啟用 WebDAV PUT 檔案寫入能力。
func (h *WebDAVHandler) SetNodeResolver(r NodeClientResolver) {
	h.nodeResolver = r
}

// SetFeatureManager 注入管理員功能開關管理器。
func (h *WebDAVHandler) SetFeatureManager(m *features.Manager) {
	h.featMgr = m
}

func (h *WebDAVHandler) authenticate(r *http.Request) (*domain.User, *domain.APIKey, bool) {
	_, password, ok := r.BasicAuth()
	if !ok || !strings.HasPrefix(password, "mc_") {
		return nil, nil, false
	}
	apiKey, err := h.store.GetAPIKeyByHash(r.Context(), security.SHA256Hex(password))
	if err != nil || apiKey.IsExpired(time.Now().UTC()) || !apiKey.HasScope("webdav") {
		return nil, nil, false
	}
	user, err := h.store.GetUserByID(r.Context(), apiKey.UserID)
	if err != nil || !user.IsActive {
		return nil, nil, false
	}
	p, err := h.store.GetPlanByID(r.Context(), user.PlanID)
	if err != nil || p.Policy.DisableDAV {
		return nil, nil, false
	}
	_ = h.store.TouchAPIKey(r.Context(), apiKey.ID, time.Now().UTC())
	return user, apiKey, true
}

// ServeHTTP 處理 /webdav/{driveId}/* 請求。
func (h *WebDAVHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.featMgr != nil && !h.featMgr.Get(r.Context()).Security.WebDAVEnabled {
		http.Error(w, "管理員目前已停用 WebDAV 服務", http.StatusForbidden)
		return
	}

	if r.Method == http.MethodOptions {
		w.Header().Set("DAV", "1, 2")
		w.Header().Set("MS-Author-Via", "DAV")
		w.Header().Set("Allow", "OPTIONS, PROPFIND, GET, HEAD, PUT, MKCOL, DELETE, MOVE, COPY, LOCK, UNLOCK")
		w.WriteHeader(http.StatusOK)
		return
	}

	user, apiKey, ok := h.authenticate(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Basic realm="MyCloud WebDAV (Password = API Key)"`)
		http.Error(w, "請使用帳號與具備 webdav 權限的個人 API Key 登入", http.StatusUnauthorized)
		return
	}

	driveID := chi.URLParam(r, "driveId")
	if !apiKey.AllowsDrive(driveID) {
		http.Error(w, "此 API Key 無權存取指定硬碟", http.StatusForbidden)
		return
	}
	drive, err := h.store.GetDriveByID(r.Context(), driveID)
	if err != nil {
		http.Error(w, "找不到指定硬碟", http.StatusNotFound)
		return
	}
	canWrite := drive.OwnerUserID == user.ID || user.Role == domain.RoleAdmin
	canRead := canWrite
	if !canRead {
		if member, mErr := h.store.GetDriveMember(r.Context(), drive.ID, user.ID); mErr == nil && member != nil {
			canRead = true
			canWrite = member.Role == "owner" || member.Role == "admin" || member.Role == "editor"
		}
	}
	if !canRead {
		http.Error(w, "無權存取此硬碟", http.StatusForbidden)
		return
	}

	relPath := strings.Trim(chi.URLParam(r, "*"), "/")
	switch r.Method {
	case "PROPFIND":
		h.handlePropfind(w, r, drive, relPath)
	case http.MethodGet, http.MethodHead:
		h.handleGet(w, r, user, drive, relPath)
	case http.MethodPut:
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handlePut(w, r, user, drive, relPath)
	case "MKCOL":
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handleMkcol(w, r, user, drive, relPath)
	case http.MethodDelete:
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handleDelete(w, r, drive, relPath)
	case "MOVE":
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handleMoveOrCopy(w, r, user, drive, relPath, false)
	case "COPY":
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handleMoveOrCopy(w, r, user, drive, relPath, true)
	case "LOCK":
		if !canWrite {
			http.Error(w, "此硬碟為唯讀權限", http.StatusForbidden)
			return
		}
		h.handleLock(w, r)
	case "UNLOCK":
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "不支援的 WebDAV 方法", http.StatusMethodNotAllowed)
	}
}

func (h *WebDAVHandler) resolvePath(r *http.Request, driveID, relPath string) (*domain.FileNode, string, error) {
	if relPath == "" {
		return nil, "", nil
	}
	parts := strings.Split(relPath, "/")
	parentID := ""
	var current *domain.FileNode
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		list, err := h.store.ListFiles(r.Context(), driveID, parentID, false)
		if err != nil {
			return nil, "", err
		}
		var found *domain.FileNode
		for i := range list {
			if list[i].Name == seg {
				found = &list[i]
				break
			}
		}
		if found == nil {
			return nil, parentID, domain.ErrNotFound
		}
		current = found
		parentID = found.ID
	}
	return current, parentID, nil
}

func splitParentAndName(relPath string) (string, string) {
	clean := strings.Trim(relPath, "/")
	idx := strings.LastIndex(clean, "/")
	if idx < 0 {
		return "", clean
	}
	return clean[:idx], clean[idx+1:]
}

func escapeWebDAVPath(relPath string) string {
	clean := strings.Trim(relPath, "/")
	if clean == "" {
		return ""
	}
	parts := strings.Split(clean, "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	return strings.Join(escaped, "/")
}

func (h *WebDAVHandler) handlePropfind(w http.ResponseWriter, r *http.Request, drive *domain.Drive, relPath string) {
	target, parentID, err := h.resolvePath(r, drive.ID, relPath)
	if err != nil {
		http.Error(w, "找不到路徑", http.StatusNotFound)
		return
	}

	type davResp struct {
		Href        string
		DisplayName string
		ContentLen  int64
		ModTime     time.Time
		IsDir       bool
		Status      string
	}

	escapedRel := escapeWebDAVPath(relPath)
	baseHref := "/webdav/" + url.PathEscape(drive.ID) + "/"
	if escapedRel != "" {
		baseHref += escapedRel + "/"
	}

	depth := strings.TrimSpace(r.Header.Get("Depth"))
	var entries []davResp
	if target == nil || target.IsDir {
		mod := drive.UpdatedAt
		disp := drive.Name
		if target != nil {
			mod = target.UpdatedAt
			disp = target.Name
		}
		entries = append(entries, davResp{
			Href:        baseHref,
			DisplayName: disp,
			ModTime:     mod,
			IsDir:       true,
			Status:      "HTTP/1.1 200 OK",
		})
		if depth != "0" {
			children, _ := h.store.ListFiles(r.Context(), drive.ID, parentID, false)
			for _, c := range children {
				href := baseHref + url.PathEscape(c.Name)
				if c.IsDir {
					href += "/"
				}
				entries = append(entries, davResp{
					Href:        href,
					DisplayName: c.Name,
					ContentLen:  c.SizeBytes,
					ModTime:     c.UpdatedAt,
					IsDir:       c.IsDir,
					Status:      "HTTP/1.1 200 OK",
				})
			}
		}
	} else {
		entries = append(entries, davResp{
			Href:        "/webdav/" + url.PathEscape(drive.ID) + "/" + escapedRel,
			DisplayName: target.Name,
			ContentLen:  target.SizeBytes,
			ModTime:     target.UpdatedAt,
			Status:      "HTTP/1.1 200 OK",
		})
	}

	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, e := range entries {
		resType := ""
		if e.IsDir {
			resType = "<D:collection/>"
		}
		lastMod := e.ModTime.UTC().Format(http.TimeFormat)
		b.WriteString(fmt.Sprintf(
			`<D:response><D:href>%s</D:href><D:propstat><D:prop><D:displayname>%s</D:displayname><D:resourcetype>%s</D:resourcetype><D:getcontentlength>%d</D:getcontentlength><D:getlastmodified>%s</D:getlastmodified></D:prop><D:status>%s</D:status></D:propstat></D:response>`,
			escapeXML(e.Href), escapeXML(e.DisplayName), resType, e.ContentLen, lastMod, e.Status))
	}
	b.WriteString(`</D:multistatus>`)

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(b.String()))
}

func (h *WebDAVHandler) handleGet(w http.ResponseWriter, r *http.Request, user *domain.User, drive *domain.Drive, relPath string) {
	target, _, err := h.resolvePath(r, drive.ID, relPath)
	if err != nil || target == nil || target.IsDir {
		http.Error(w, "找不到檔案", http.StatusNotFound)
		return
	}
	node, err := h.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		http.Error(w, "找不到節點", http.StatusServiceUnavailable)
		return
	}
	plan, e := h.store.GetPlanByID(r.Context(), user.PlanID)
	if e != nil {
		http.Error(w, "方案讀取失敗", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodHead && h.store.AddDailyUsage(r.Context(), user.ID, 0, target.SizeBytes) != nil {
		http.Error(w, "本月流量不足或無法記錄用量", http.StatusForbidden)
		return
	}
	token, err := h.signer.Sign(security.TransferClaims{
		UserID:         user.ID,
		MaxFiles:       plan.Policy.Downloads,
		MaxBytesPerSec: int64(plan.MaxDownloadMBps) << 20,
		DriveID:        drive.ID,
		NodeID:         node.ID,
		FileID:         target.ObjectID,
		Scope:          security.ScopeDownload,
	}, 10*time.Minute)
	if err != nil {
		http.Error(w, "簽發憑證失敗", http.StatusInternalServerError)
		return
	}
	redirectURL := fmt.Sprintf("%s/files/%s/content?token=%s&filename=%s",
		h.nodeBaseURL(node), url.PathEscape(target.ObjectID), url.QueryEscape(token), url.QueryEscape(target.Name))
	http.Redirect(w, r, redirectURL, http.StatusTemporaryRedirect)
}

func (h *WebDAVHandler) handlePut(w http.ResponseWriter, r *http.Request, user *domain.User, drive *domain.Drive, relPath string) {
	if h.nodeResolver == nil {
		http.Error(w, "儲存節點服務未就緒", http.StatusServiceUnavailable)
		return
	}
	parentPath, name := splitParentAndName(relPath)
	if name == "" || name == "." || name == ".." {
		http.Error(w, "無效的檔案名稱", http.StatusBadRequest)
		return
	}
	_, parentID, err := h.resolvePath(r, drive.ID, parentPath)
	if err != nil {
		http.Error(w, "上層目錄不存在", http.StatusConflict)
		return
	}
	node, err := h.store.GetNodeByID(r.Context(), drive.NodeID)
	if err != nil {
		http.Error(w, "找不到硬碟對應的儲存節點", http.StatusServiceUnavailable)
		return
	}
	nc, err := h.nodeResolver.ClientForNode(drive.NodeID)
	if err != nil {
		http.Error(w, "目標儲存節點目前離線", http.StatusServiceUnavailable)
		return
	}
	plan, err := h.store.GetPlanByID(r.Context(), user.PlanID)
	if err != nil {
		http.Error(w, "讀取方案失敗", http.StatusServiceUnavailable)
		return
	}

	maxBytes := int64(maxWebDAVRemotePutBytes)
	if node.IsLocal {
		maxBytes = int64(maxWebDAVLocalPutBytes)
	}
	if plan.MaxFileSizeGB > 0 && plan.MaxFileSizeGB<<30 < maxBytes {
		maxBytes = plan.MaxFileSizeGB << 30
	}
	avail := drive.QuotaBytes - drive.UsedBytes - drive.ReservedBytes - drive.TrashBytes - drive.VersionBytes
	if avail <= 0 {
		http.Error(w, "硬碟剩餘容量不足", http.StatusInsufficientStorage)
		return
	}
	if avail < maxBytes {
		maxBytes = avail
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		http.Error(w, fmt.Sprintf("檔案過大或超過硬碟可用上限（單次 WebDAV PUT 上限 %d MiB）", maxBytes/(1024*1024)), http.StatusRequestEntityTooLarge)
		return
	}

	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	// 支援同節點同使用者秒傳去重
	var objectID string
	if h.featMgr == nil || h.featMgr.Get(r.Context()).Security.InstantUploadEnabled {
		if existingObj, found, err := h.store.FindExistingObjectBySHA256OnNode(r.Context(), drive.NodeID, user.ID, shaHex, int64(len(data))); err == nil && found {
			objectID = existingObj
		}
	}
	if objectID == "" {
		saved, err := nc.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
			DriveID: drive.ID,
			Data:    data,
		})
		if err != nil {
			http.Error(w, "儲存檔案失敗", http.StatusInternalServerError)
			return
		}
		objectID = saved.ObjectID
	}

	// 若同名檔案已存在則存為新版本，否則新建
	existing, _, existErr := h.resolvePath(r, drive.ID, relPath)
	if existErr == nil && existing != nil && !existing.IsDir {
		if _, err := h.store.ReplaceFileWithNewVersion(r.Context(), existing.ID, objectID, shaHex, int64(len(data)), user.ID); err != nil {
			http.Error(w, "更新檔案版本失敗", http.StatusInternalServerError)
			return
		}
		_ = h.store.AddDailyUsage(r.Context(), user.ID, int64(len(data)), 0)
		_ = h.store.ReconcileDriveUsage(r.Context(), drive.ID)
		w.Header().Set("ETag", `"`+shaHex+`"`)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	mimeType := strings.TrimSpace(r.Header.Get("Content-Type"))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	now := time.Now().UTC()
	if err := h.store.CreateFile(r.Context(), &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   drive.ID,
		ParentID:  parentID,
		Name:      name,
		IsDir:     false,
		MimeType:  mimeType,
		SizeBytes: int64(len(data)),
		ObjectID:  objectID,
		SHA256:    shaHex,
		CreatedBy: user.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		http.Error(w, "建立檔案紀錄失敗", http.StatusConflict)
		return
	}
	_ = h.store.AddDailyUsage(r.Context(), user.ID, int64(len(data)), 0)
	_ = h.store.ReconcileDriveUsage(r.Context(), drive.ID)
	w.Header().Set("ETag", `"`+shaHex+`"`)
	w.WriteHeader(http.StatusCreated)
}

func (h *WebDAVHandler) handleMoveOrCopy(w http.ResponseWriter, r *http.Request, user *domain.User, drive *domain.Drive, relPath string, isCopy bool) {
	src, _, err := h.resolvePath(r, drive.ID, relPath)
	if err != nil || src == nil {
		http.Error(w, "來源檔案或目錄不存在", http.StatusNotFound)
		return
	}
	destHeader := strings.TrimSpace(r.Header.Get("Destination"))
	if destHeader == "" {
		http.Error(w, "缺少 Destination 標頭", http.StatusBadRequest)
		return
	}
	destURL, err := url.Parse(destHeader)
	if err != nil {
		http.Error(w, "無效的 Destination 標頭", http.StatusBadRequest)
		return
	}
	prefix := "/webdav/" + drive.ID
	destPath := path.Clean(destURL.Path)
	if destPath != prefix && !strings.HasPrefix(destPath, prefix+"/") {
		http.Error(w, "不支援跨硬碟移動或複製", http.StatusBadGateway)
		return
	}
	destRel := strings.Trim(strings.TrimPrefix(destPath, prefix), "/")
	destParentPath, destName := splitParentAndName(destRel)
	if destName == "" {
		http.Error(w, "無效的目標名稱", http.StatusBadRequest)
		return
	}
	_, destParentID, err := h.resolvePath(r, drive.ID, destParentPath)
	if err != nil {
		http.Error(w, "目標上層目錄不存在", http.StatusConflict)
		return
	}

	depth := strings.ToLower(strings.TrimSpace(r.Header.Get("Depth")))
	if depth != "" && depth != "infinity" && !(isCopy && depth == "0") {
		http.Error(w, "Invalid Depth", 400)
		return
	}
	if destName == "." || destName == ".." || strings.ContainsAny(destName, "\\\x00") {
		http.Error(w, "Invalid name", 400)
		return
	}
	replaced, err := h.store.DAVTransfer(r.Context(), *src, destParentID, destName, user.ID, isCopy, depth == "0", !strings.EqualFold(strings.TrimSpace(r.Header.Get("Overwrite")), "F"))
	switch err {
	case domain.ErrDAVPrecondition:
		http.Error(w, "Destination exists", 412)
	case domain.ErrConflict, domain.ErrNotFound:
		http.Error(w, "Invalid or stale path", 409)
	case domain.ErrDAVQuota:
		http.Error(w, "Insufficient storage", 507)
	case nil:
		if replaced {
			w.WriteHeader(204)
		} else {
			w.WriteHeader(201)
		}
	default:
		http.Error(w, "Transfer failed", 500)
	}
}

func (h *WebDAVHandler) handleLock(w http.ResponseWriter, r *http.Request) {
	token := "opaquelocktoken:" + uuid.NewString()
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Lock-Token", "<"+token+">")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `%s<D:prop xmlns:D="DAV:"><D:lockdiscovery><D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:timeout>Second-600</D:timeout><D:locktoken><D:href>%s</D:href></D:locktoken></D:activelock></D:lockdiscovery></D:prop>`, xml.Header, token)
}

func (h *WebDAVHandler) handleMkcol(w http.ResponseWriter, r *http.Request, user *domain.User, drive *domain.Drive, relPath string) {
	if relPath == "" {
		http.Error(w, "無效目錄名稱", http.StatusBadRequest)
		return
	}
	parentPath, name := splitParentAndName(relPath)
	_, parentID, err := h.resolvePath(r, drive.ID, parentPath)
	if err != nil {
		http.Error(w, "上層目錄不存在", http.StatusConflict)
		return
	}
	now := time.Now().UTC()
	if err := h.store.CreateFile(r.Context(), &domain.FileNode{
		ID:        uuid.NewString(),
		DriveID:   drive.ID,
		ParentID:  parentID,
		Name:      name,
		IsDir:     true,
		CreatedBy: user.ID,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		http.Error(w, "建立目錄失敗或已存在", http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *WebDAVHandler) handleDelete(w http.ResponseWriter, r *http.Request, drive *domain.Drive, relPath string) {
	target, _, err := h.resolvePath(r, drive.ID, relPath)
	if err != nil || target == nil {
		http.Error(w, "找不到目標", http.StatusNotFound)
		return
	}
	_ = h.store.TrashFile(r.Context(), target.ID, true)
	w.WriteHeader(http.StatusNoContent)
}

func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
