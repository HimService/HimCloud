package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/notifier"
	"github.com/mycloud/mycloud/internal/panel/replication"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"time"
)

func (s *Server) handleProtection(w http.ResponseWriter, r *http.Request) {
	db, ok := s.store.(domain.ProtectionStore)
	if !ok {
		writeError(w, 503, "目前的資料庫不支援備援")
		return
	}
	ctx := r.Context()
	actor := auth.UserFromContext(ctx)
	if !s.protectionAllowed(ctx, actor, "view") {
		writeError(w, 403, "需要備援檢視權限")
		return
	}
	pairs, e := db.ProtectionList(ctx)
	if e != nil {
		writeError(w, 500, "無法讀取備援")
		return
	}
	if r.Method == "GET" {
		events, err := db.ProtectionEvents(ctx)
		if err != nil {
			writeError(w, 500, "無法讀取演練紀錄")
			return
		}
		writeJSON(w, 200, map[string]any{"pairs": pairs, "events": events})
		return
	}
	var req struct {
		Action         string
		Snapshot, File string
		Pair           domain.Protection
	}
	req.Pair.Encrypted = true
	req.Pair.Degrade = true
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
		writeError(w, 400, "請求格式錯誤")
		return
	}
	p := req.Pair
	permission := map[string]string{"history": "view", "files": "view", "restore": "restore", "sync": "backup", "verify": "drill", "drill": "drill", "update": "configure", "bind": "configure", "remove": "configure"}[req.Action]
	if permission == "" || !s.protectionAllowed(ctx, actor, permission) {
		writeError(w, 403, "沒有此備援操作權限")
		return
	}
	if permission != "view" {
		if e = s.store.CreateAuditLog(ctx, &domain.AuditLog{ID: uuid.NewString(), UserID: actor.ID, Action: "protection.request." + req.Action, TargetType: "node", TargetID: p.Target, Detail: p.Source, CreatedAt: time.Now().UTC()}); e != nil {
			writeError(w, 500, "無法記錄操作")
			return
		}
	}
	switch req.Action {
	case "history", "files", "restore":
		for _, pair := range pairs {
			if pair.Source != p.Source || pair.Target != p.Target {
				continue
			}
			if req.Action == "history" {
				snaps, err := db.ProtectionSnapshots(ctx, pair)
				if err != nil {
					writeError(w, 500, "無法載入快照")
					return
				}
				writeJSON(w, 200, map[string]any{"snapshots": snaps})
				return
			}
			files, err := db.ProtectionRead(ctx, pair, req.Snapshot)
			if err != nil {
				writeError(w, 404, "快照不存在")
				return
			}
			if req.Action == "files" {
				writeJSON(w, 200, map[string]any{"files": files})
				return
			}
			for _, file := range files {
				if file.ID == req.File && !file.Folder {
					s.restoreProtected(w, r, pair, file)
					return
				}
			}
		}
		writeError(w, 404, "找不到指定的備援資料")
		return
	case "bind", "update":
		if p.Mode != "performance" && !(p.Kind == "standby" && p.Mode == "strict") {
			writeError(w, 409, "嚴謹模式僅限專屬熱備援")
			return
		}
		if req.Action == "bind" {
			e = db.ProtectionBind(ctx, p)
		} else {
			e = db.ProtectionUpdate(ctx, p)
		}
	case "remove":
		e = db.ProtectionRemove(ctx, p.Source, p.Target)
	case "sync", "verify", "drill":
		for _, pair := range pairs {
			if pair.Source == p.Source && pair.Target == p.Target {
				if e = db.ProtectionStart(ctx, pair); e == nil {
					go s.protect(context.WithoutCancel(ctx), db, pair, req.Action)
					writeJSON(w, 202, map[string]bool{"accepted": true})
					return
				}
				break
			}
		}
		writeError(w, 409, "任務執行中或找不到關係")
		return
	default:
		writeError(w, 400, "未知操作")
		return
	}
	if e != nil {
		writeError(w, 409, "請確認配對、容量、既有資料及任務狀態，已有快照的關係不能直接解除")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) RunProtection(ctx context.Context) {
	db, ok := s.store.(domain.ProtectionStore)
	if !ok {
		return
	}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	lost := map[[2]string]time.Time{}
	offline := map[[2]string]bool{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			pairs, e := db.ProtectionList(ctx)
			if e != nil {
				continue
			}
			sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].Priority > pairs[j].Priority })
			used := map[string]bool{}
			for _, p := range pairs {
				if p.State == "running" {
					used[p.Target] = true
				}
			}
			for _, p := range pairs {
				if p.State == "promoted" {
					continue
				}
				if used[p.Target] {
					continue
				}
				key := [2]string{p.Source, p.Target}
				if p.Kind == "standby" && os.Getenv("MYCLOUD_AUTO_STANDBY") == p.Source+":"+p.Target {
					if _, err := s.nodeMgr.ClientForNode(p.Source); err != nil {
						if lost[key].IsZero() {
							lost[key] = now
						}
						if now.Sub(lost[key]) >= 2*time.Minute && p.LastCopy > 0 {
							lost[key] = now
							if err := s.promoteStandby(ctx, db, p); err != nil {
								s.logger.Warn("standby promotion deferred", "source", p.Source, "error", err)
							} else {
								s.logger.Info("standby promoted", "target", p.Target)
							}
						}
						continue
					}
					delete(lost, key)
				}
				_, connErr := s.nodeMgr.ClientForNode(p.Target)
				nowOffline := connErr != nil
				changed := offline[key] != nowOffline
				offline[key] = nowOffline
				action := "sync"
				if !changed && !nowOffline && p.DrillDays > 0 && p.LastCopy > 0 && now.Unix()-p.LastDrill >= int64(p.DrillDays)*86400 && p.State != "failed" {
					action = "drill"
				}
				interval := p.Interval
				if p.State == "failed" {
					interval = 30
				}
				last := p.LastCopy
				if p.State == "failed" {
					last = p.Finished
				}
				if !changed && action == "sync" && now.Unix()-last < int64(interval) {
					continue
				}
				if db.ProtectionStart(ctx, p) == nil {
					used[p.Target] = true
					go s.protect(ctx, db, p, action)
				}
			}
		}
	}
}
func (s *Server) protect(ctx context.Context, db domain.ProtectionStore, p domain.Protection, action string) {
	ctx, cancel := context.WithTimeout(ctx, 24*time.Hour)
	defer cancel()
	var n int64
	var snapshot []domain.ProtectedFile
	run := func() error {
		a, e := s.store.GetNodeByID(ctx, p.Source)
		if e != nil {
			return errors.New("無法讀取來源")
		}
		c, e := s.nodeMgr.ClientForNode(p.Target)
		if e != nil {
			return errors.New("備援節點未連線")
		}
		vault, ok := c.(protocol.VaultClient)
		if !ok {
			return errors.New("備援節點不支援此協定")
		}
		verify := action != "sync"
		var files []domain.ProtectedFile
		if verify {
			files, e = db.ProtectionHistory(ctx, p)
			if e == nil && files == nil {
				return errors.New("尚無快照")
			}
		} else {
			if a.Status != domain.NodeStatusOnline || a.MaintenanceMode {
				return errors.New("來源離線或維護中")
			}
			files, e = db.ProtectionFiles(ctx, p.Source)
		}
		if e != nil {
			return errors.New("無法讀取檔案清單")
		}
		base := s.protectionEndpoint(a)
		if !verify && base == "" {
			return errors.New("來源節點缺少有效的 HTTPS 通道")
		}
		objects := files
		if p.Kind == "standby" && !verify {
			all, err := db.StandbyInventory(ctx, p.Source)
			if err != nil {
				return err
			}
			objects = append(slices.Clone(files), all...)
		}
		if !verify {
			stale, e := db.ProtectionExpired(ctx, p, objects)
			if e != nil {
				return errors.New("無法確認快照引用")
			}
			for _, digest := range stale {
				_, e = vault.Vault(ctx, protocol.VaultRequest{Source: p.Source, Pool: p.Pool, Digest: digest, Encrypted: p.Encrypted, VerifyOnly: true, Prune: true})
				if e != nil || db.ProtectionRelease(ctx, p, digest) != nil {
					return errors.New("無法回收過期快照空間")
				}
			}
		}
		seen := map[string]bool{}
		for _, f := range objects {
			if f.Folder {
				continue
			}
			if len(f.SHA) != 64 || f.Object == "" || f.Size < 0 {
				return errors.New("來源檔案缺少完整校驗資訊")
			}
			if seen[f.SHA] {
				continue
			}
			seen[f.SHA] = true
			if !verify {
				if e = db.ProtectionReserve(ctx, p, f); e != nil {
					return errors.New("備援預留容量不足，已保留現有資料")
				}
			}
			hour := time.Now().Hour()
			mbps := p.Mbps
			if (p.StartHour < p.EndHour && hour >= p.StartHour && hour < p.EndHour) || (p.StartHour > p.EndHour && (hour >= p.StartHour || hour < p.EndHour)) {
				mbps = p.WindowMbps
			}
			req := protocol.VaultRequest{Source: p.Source, Pool: p.Pool, Digest: f.SHA, Size: f.Size, Encrypted: p.Encrypted, Mbps: mbps, VerifyOnly: verify, RestoreTest: action == "drill"}
			if !verify {
				token, e := s.signer.Sign(security.TransferClaims{NodeID: a.ID, DriveID: f.Drive, FileID: f.Object, Scope: security.ScopeDownload}, 30*time.Minute)
				if e != nil {
					return errors.New("無法簽發傳輸授權")
				}
				req.URL = base + "/files/" + url.PathEscape(f.Object) + "/content?token=" + url.QueryEscape(token)
			}
			count, e := vault.Vault(ctx, req)
			n += count
			if e != nil {
				return errors.New("節點傳輸或驗證失敗，請檢查 HTTPS、版本、容量及備援金鑰")
			}
		}
		if !verify {
			snapshot = files
		} else if action == "drill" && p.Kind == "standby" {
			return replication.Drill(p.Source, p.Target)
		}
		return nil
	}
	detail := ""
	if e := run(); e != nil {
		detail = e.Error()
	}
	if s.notifierSvc != nil && ((detail != "" && p.State != "failed") || (detail == "" && p.State == "failed")) {
		title := "備援恢復"
		if detail != "" {
			title = "備援失敗"
		}
		msg := p.Source + " → " + p.Target + " " + detail
		if e := s.notifierSvc.Notify(ctx, notifier.Event{Type: "protection", Title: title, Message: msg, Email: os.Getenv("MYCLOUD_PROTECTION_EMAIL")}); e != nil {
			s.logger.Warn("protection notification failed", "target", p.Target)
		}
		if s.broker != nil {
			users, _ := s.store.ListUsers(ctx)
			for i := range users {
				u := &users[i]
				if s.protectionAllowed(ctx, u, "view") {
					s.broker.PublishToUser(u.ID, "protection.status", map[string]string{"title": title, "message": msg})
				}
			}
		}
	}
	p.State = action
	finish, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if e := db.ProtectionFinish(finish, p, snapshot, detail, n); e != nil {
		_ = db.ProtectionFinish(finish, p, nil, "儲存快照失敗", n)
	}
}
func (s *Server) restoreProtected(w http.ResponseWriter, r *http.Request, p domain.Protection, f domain.ProtectedFile) {
	ctx := r.Context()
	admin := auth.UserFromContext(ctx)
	if admin == nil || (admin.Role != domain.RoleAdmin && admin.ID != f.Owner) {
		writeError(w, 403, "僅限管理員")
		return
	}
	a, e := s.store.GetNodeByID(ctx, p.Source)
	if e != nil || a.Status != domain.NodeStatusOnline || a.MaintenanceMode {
		writeError(w, 409, "主節點未就緒")
		return
	}
	b, e := s.store.GetNodeByID(ctx, p.Target)
	if e != nil || b.Status != domain.NodeStatusOnline || s.protectionEndpoint(b) == "" {
		writeError(w, 409, "備援節點需要可連線的 HTTPS 位址")
		return
	}
	d, e := s.extStore.GetDriveByID(ctx, f.Drive)
	if e != nil || d.NodeID != a.ID || d.OwnerUserID != f.Owner || f.Shared || d.IsShared || f.Size < 0 || len(f.SHA) != 64 || d.QuotaBytes-d.UsedBytes-d.ReservedBytes-d.TrashBytes-d.VersionBytes < f.Size {
		writeError(w, 409, "原私人硬碟不存在、已遷移或容量不足")
		return
	}
	c, e := s.nodeMgr.ClientForNode(a.ID)
	if e != nil {
		writeError(w, 409, "主節點未連線")
		return
	}
	mode := "plain"
	if p.Encrypted {
		mode = "encrypted"
	}
	tok, e := s.signer.Sign(security.TransferClaims{UserID: p.Source, NodeID: b.ID, DriveID: f.Drive, Scope: "vault.restore", FileID: f.SHA, UploadID: p.Pool, VersionID: mode, MaxBytes: f.Size}, 5*time.Minute)
	if e != nil {
		writeError(w, 500, "無法簽發復原授權")
		return
	}
	id := uuid.NewString()
	e = c.PullObject(ctx, protocol.PullObjectRequest{ObjectID: id, DriveID: d.ID, ExpectedSHA256: f.SHA, SourceURL: s.protectionEndpoint(b) + "/protection/content?token=" + url.QueryEscape(tok)})
	if e != nil {
		writeError(w, 502, "復原傳輸或校驗失敗")
		return
	}
	now := time.Now().UTC()
	file := &domain.FileNode{ID: uuid.NewString(), Name: "復原-" + id[:8] + "-" + f.Name, DriveID: d.ID, ObjectID: id, SizeBytes: f.Size, SHA256: f.SHA, MimeType: f.Mime, VersionCount: 1, CreatedBy: admin.ID, CreatedAt: now, UpdatedAt: now}
	s.placementMu.Lock()
	defer s.placementMu.Unlock()
	latest, e := s.extStore.GetDriveByID(ctx, d.ID)
	if e != nil || latest.NodeID != a.ID || latest.OwnerUserID != d.OwnerUserID || latest.IsShared || latest.QuotaBytes-latest.UsedBytes-latest.ReservedBytes-latest.TrashBytes-latest.VersionBytes < f.Size || s.extStore.CreateFile(ctx, file) != nil {
		_ = c.DeleteObject(ctx, id)
		writeError(w, 409, "無法在原硬碟建立復原副本")
		return
	}
	_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{ID: uuid.NewString(), UserID: admin.ID, Action: "protection.restore", TargetType: "file", TargetID: file.ID, Detail: f.ID, CreatedAt: now})
	writeJSON(w, 200, map[string]any{"file": file})
}
func (s *Server) personalHistory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := auth.UserFromContext(ctx)
	db, ok := s.store.(domain.ProtectionStore)
	if !ok || u == nil {
		writeError(w, 403, "未授權")
		return
	}
	plan, e := s.store.GetPlanByID(ctx, u.PlanID)
	if e != nil || !plan.Policy.History {
		if r.Method == "GET" {
			writeJSON(w, 200, map[string]bool{"enabled": false})
			return
		}
		writeError(w, 403, "方案未開放歷史復原")
		return
	}
	if r.Method == "GET" {
		items, e := db.PersonalVersions(ctx, u.ID)
		if e != nil {
			writeError(w, 500, "無法載入歷史版本")
			return
		}
		writeJSON(w, 200, map[string]any{"enabled": true, "items": items})
		return
	}
	var req struct{ Snapshot, File string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req) != nil {
		writeError(w, 400, "請求無效")
		return
	}
	a, b, e := db.ProtectionPairForSnapshot(ctx, req.Snapshot)
	if e == nil {
		pairs, _ := db.ProtectionList(ctx)
		for _, p := range pairs {
			if p.Source == a && p.Target == b {
				files, _ := db.ProtectionRead(ctx, p, req.Snapshot)
				for _, f := range files {
					if f.ID == req.File && !f.Folder && !f.Shared && f.Owner == u.ID {
						s.restoreProtected(w, r, p, f)
						return
					}
				}
			}
		}
	}
	writeError(w, 404, "找不到可復原版本")
}

// Multiple administrators require explicit grants. A sole administrator
// remains the installation owner until the operator assigns a root ID.
func (s *Server) protectionAllowed(ctx context.Context, u *domain.User, permission string) bool {
	if u == nil || !u.IsActive || u.Role != domain.RoleAdmin {
		return false
	}
	root := os.Getenv("MYCLOUD_PROTECTION_ROOT")
	if root != "" && u.ID == root {
		return true
	}
	if root == "" {
		users, e := s.store.ListUsers(ctx)
		if e != nil {
			return false
		}
		count := 0
		for _, v := range users {
			if v.Role == domain.RoleAdmin && v.IsActive {
				count++
			}
		}
		if count == 1 {
			return true
		}
	}
	var grants map[string][]string
	if json.Unmarshal([]byte(os.Getenv("MYCLOUD_PROTECTION_GRANTS")), &grants) != nil {
		return root == "" && permission == "view" && os.Getenv("MYCLOUD_PROTECTION_GRANTS") == ""
	}
	return slices.Contains(grants[u.ID], permission)
}

// The operator can pin transfer traffic to a private HTTPS endpoint. An
// invalid pin fails closed and is never included in an API response.
func (s *Server) protectionEndpoint(n *domain.Node) string {
	raw := os.Getenv("MYCLOUD_PROTECTION_ENDPOINTS")
	overrides := map[string]string{}
	if raw != "" && json.Unmarshal([]byte(raw), &overrides) != nil {
		return ""
	}
	address, pinned := overrides[n.ID]
	if !pinned {
		address = n.PublicURL
		if n.IsLocal {
			address = s.cfg.App.PublicURL
		}
	}
	endpoint, e := url.Parse(strings.TrimRight(address, "/"))
	if e != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.ForceQuery {
		return ""
	}
	return endpoint.String() + "/node/api/v1"
}
