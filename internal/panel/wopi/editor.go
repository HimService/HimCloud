package wopi

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/security"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const limit = 8 << 20

type lock struct {
	key, version string
	expires      time.Time
}

func version(f *domain.FileNode) string { return fmt.Sprintf("%d-%s", f.VersionCount, f.ObjectID) }
func (h *Handler) access(r *http.Request, uid string) (*domain.FileNode, *domain.Drive) {
	ctx := r.Context()
	if len(h.signingSecret) < 16 || h.featMgr == nil || !h.featMgr.Get(ctx).Integrations.WOPIEnabled {
		return nil, nil
	}
	u, e := h.store.GetUserByID(ctx, uid)
	if e != nil || u == nil || !u.IsActive {
		return nil, nil
	}
	f, e := h.store.GetFileByID(ctx, chi.URLParam(r, "id"))
	if e != nil || f == nil || f.IsDir || f.IsTrashed || f.SizeBytes > limit {
		return nil, nil
	}
	d, e := h.store.GetDriveByID(ctx, f.DriveID)
	if e != nil || d == nil {
		return nil, nil
	}
	if u.Role != domain.RoleAdmin && d.OwnerUserID != uid {
		m, e := h.store.GetDriveMember(ctx, d.ID, uid)
		if e != nil || m == nil || !m.CanDownload || (m.Role != "admin" && m.Role != "editor") {
			return nil, nil
		}
	}
	return f, d
}
func editorURL(rd io.Reader, base, ext, source string) (string, error) {
	origin, e := url.Parse(base)
	if e != nil || origin.Scheme != "https" || origin.Host == "" || origin.User != nil {
		return "", domain.ErrForbidden
	}
	dec := xml.NewDecoder(io.LimitReader(rd, 4<<20))
	for {
		t, e := dec.Token()
		if e != nil {
			return "", e
		}
		tag, ok := t.(xml.StartElement)
		if !ok || tag.Name.Local != "action" {
			continue
		}
		a := map[string]string{}
		for _, v := range tag.Attr {
			a[v.Name.Local] = v.Value
		}
		if a["name"] != "edit" || !strings.EqualFold(a["ext"], ext) {
			continue
		}
		raw, _, _ := strings.Cut(a["urlsrc"], "<")
		dest, e := url.Parse(raw)
		if e != nil || dest.Scheme != "https" || dest.Host != origin.Host || dest.User != nil {
			return "", domain.ErrForbidden
		}
		q := dest.Query()
		q.Set("WOPISrc", source)
		dest.RawQuery = q.Encode()
		return dest.String(), nil
	}
}
func (h *Handler) Launch(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		w.WriteHeader(401)
		return
	}
	f, _ := h.access(r, u.ID)
	if f == nil {
		http.Error(w, "Office 未啟用、權限不足或超過 8 MiB", 403)
		return
	}
	base := h.featMgr.Get(r.Context()).Integrations.WOPIServerURL
	if base == "" || security.ValidateExternalURL(base, true) != nil || !strings.HasPrefix(h.PublicURL, "https://") {
		http.Error(w, "請設定 HTTPS Office 和 Panel 網址", 400)
		return
	}
	req, e := http.NewRequestWithContext(r.Context(), "GET", base+"/hosting/discovery", nil)
	if e != nil {
		w.WriteHeader(400)
		return
	}
	client := security.NewSafeHTTPClient(12*time.Second, true)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, e := client.Do(req)
	if e != nil {
		w.WriteHeader(502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		w.WriteHeader(502)
		return
	}
	action, e := editorURL(resp.Body, base, strings.TrimPrefix(path.Ext(f.Name), "."), strings.TrimRight(h.PublicURL, "/")+"/wopi/files/"+url.PathEscape(f.ID))
	if e != nil {
		http.Error(w, "找不到相容的 Office 編輯器", 422)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"url": action, "token": h.SignAccessToken(f.ID, u.ID, time.Hour), "ttl": time.Now().Add(time.Hour).UnixMilli()})
}
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid, ok := h.verifyToken(r.URL.Query().Get("access_token"), id)
	if !ok {
		w.WriteHeader(401)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	f, d := h.access(r, uid)
	if f == nil {
		w.WriteHeader(403)
		return
	}
	contents := strings.HasSuffix(r.URL.Path, "/contents")
	w.Header().Set("X-WOPI-ItemVersion", version(f))
	if r.Method == "GET" {
		if !contents {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"BaseFileName": f.Name, "OwnerId": d.OwnerUserID, "UserId": uid, "Size": f.SizeBytes, "Version": version(f), "UserCanWrite": true, "SupportsUpdate": true, "SupportsLocks": true, "SupportsGetLock": true, "UserCanNotWriteRelative": true})
			return
		}
		rd, e := h.Open(r.Context(), d, f)
		if e != nil {
			w.WriteHeader(502)
			return
		}
		defer rd.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprint(f.SizeBytes))
		io.CopyN(w, rd, f.SizeBytes)
		return
	}
	op := r.Header.Get("X-WOPI-Override")
	key := r.Header.Get("X-WOPI-Lock")
	if contents != (op == "PUT") || len(key) > 1024 {
		w.WriteHeader(400)
		return
	}
	var data []byte
	if contents {
		var e error
		data, e = io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		if e != nil {
			w.WriteHeader(413)
			return
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for id, l := range h.locks {
		if now.After(l.expires) {
			delete(h.locks, id)
		}
	}
	l := h.locks[id]
	conflict := func() { w.Header().Set("X-WOPI-Lock", l.key); w.WriteHeader(409) }
	if op == "GET_LOCK" {
		w.Header().Set("X-WOPI-Lock", l.key)
		return
	}
	if key == "" {
		conflict()
		return
	}
	if op == "LOCK" {
		old := r.Header.Get("X-WOPI-OldLock")
		if old != "" && old != l.key || old == "" && l.key != "" && key != l.key {
			conflict()
			return
		}
		if l.key == "" {
			l.version = version(f)
		}
		l.key = key
	} else if key != l.key {
		conflict()
		return
	}
	switch op {
	case "UNLOCK":
		delete(h.locks, id)
		return
	case "LOCK", "REFRESH_LOCK":
	case "PUT":
		if l.version != version(f) {
			conflict()
			return
		}
		if err := h.Save(r.Context(), d, f, uid, data); err != nil {
			if err == domain.ErrDAVQuota {
				w.WriteHeader(507)
			} else if err == domain.ErrConflict {
				conflict()
			} else {
				w.WriteHeader(500)
			}
			return
		}
		l.version = version(f)
		w.Header().Set("X-WOPI-ItemVersion", l.version)
	default:
		w.WriteHeader(501)
		return
	}
	l.expires = now.Add(30 * time.Minute)
	h.locks[id] = l
}
