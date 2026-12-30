package httpapi

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s *Server) listAnnouncements(w http.ResponseWriter, r *http.Request, uid string) {
	w.Header().Set("Cache-Control", "private, no-store")
	now := time.Now().Unix()
	list, e := s.fullStore.Announcements(r.Context(), uid, now)
	if e != nil {
		writeError(w, 500, "讀取公告失敗")
		return
	}
	writeJSON(w, 200, map[string]any{"announcements": list, "now": now})
}
func (s *Server) visibleAnnouncements(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil || u.ID == "" {
		writeError(w, 401, "請先登入")
		return
	}
	s.listAnnouncements(w, r, u.ID)
}
func (s *Server) dismissAnnouncement(w http.ResponseWriter, r *http.Request) {
	rev, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	if e := s.fullStore.DismissAnnouncement(r.Context(), auth.UserFromContext(r.Context()).ID, chi.URLParam(r, "id"), rev, time.Now().Unix()); e != nil {
		writeError(w, 409, "公告已變更或不允許關閉")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func validAnnouncement(a domain.Announcement) bool {
	return a.Title != "" && a.Body != "" && len([]rune(a.Title)) <= 100 && len([]rune(a.Body)) <= 5000 && a.Start >= 0 && a.Start < 253402300800 && (a.End == 0 || a.End > a.Start && a.End < 253402300800) &&
		slices.Contains([]string{"notice", "maintenance", "emergency", "release"}, a.Kind) &&
		(a.Scope == "all" || slices.Contains([]string{"user", "node", "plan"}, a.Scope) && len(a.Targets) > 0 && len(a.Targets) <= 500)
}
func (s *Server) manageAnnouncements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var e error
	switch r.Method {
	case "GET":
		s.listAnnouncements(w, r, "")
		return
	case "DELETE":
		rev, _ := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
		e = s.fullStore.DeleteAnnouncement(ctx, id, rev)
	default:
		var a domain.Announcement
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 131072)).Decode(&a) != nil {
			writeError(w, 400, "公告格式無效")
			return
		}
		a.Title = strings.TrimSpace(a.Title)
		a.Body = strings.TrimSpace(a.Body)
		if a.Scope == "all" {
			a.Targets = []string{}
		}
		if a.Start == 0 {
			a.Start = time.Now().Unix()
		}
		if !validAnnouncement(a) {
			writeError(w, 400, "請確認公告內容、對象與起訖時間")
			return
		}
		if r.Method == "POST" {
			id = uuid.NewString()
			a.Revision = 0
		} else if a.Revision < 1 {
			writeError(w, 400, "缺少公告版本")
			return
		}
		a.ID = id
		e = s.fullStore.SaveAnnouncement(ctx, a)
	}
	if e == domain.ErrConflict {
		writeError(w, 409, "公告已由其他管理員修改，請重新整理")
		return
	}
	if e == domain.ErrNotFound {
		writeError(w, 400, "指定對象已不存在")
		return
	}
	if e != nil {
		writeError(w, 500, "公告儲存失敗")
		return
	}
	u := auth.UserFromContext(ctx)
	_ = s.store.CreateAuditLog(ctx, &domain.AuditLog{ID: uuid.NewString(), UserID: u.ID, Username: u.Username, Action: "announcement." + strings.ToLower(r.Method), TargetType: "announcement", TargetID: id, IPAddress: s.authSvc.ClientIP(r), CreatedAt: time.Now().UTC()})
	writeJSON(w, 200, map[string]string{"id": id})
}
