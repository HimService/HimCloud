package httpapi

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/wopi"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

func (s *Server) bindOffice(r chi.Router, h *wopi.Handler) {
	h.PublicURL = s.cfg.App.PublicURL
	h.Open = s.buildBackupObjectFetcher()
	h.Save = func(ctx context.Context, d *domain.Drive, f *domain.FileNode, user string, data []byte) error {
		c, e := s.nodeMgr.ClientForNode(d.NodeID)
		if e != nil {
			return e
		}
		obj, e := c.SaveInline(ctx, protocol.SaveInlineObjectRequest{DriveID: d.ID, Data: data})
		if e != nil {
			return e
		}
		if e = s.fullStore.SaveOfficeVersion(ctx, f, d.NodeID, obj.ObjectID, obj.SHA256, int64(len(data)), user); e != nil {
			_ = c.DeleteObject(ctx, obj.ObjectID)
			return e
		}
		f.VersionCount++
		f.ObjectID = obj.ObjectID
		f.SHA256 = obj.SHA256
		f.SizeBytes = int64(len(data))
		if db, ok := s.store.(domain.ProtectionStore); ok {
			_ = db.ProtectionChanged(ctx, d.ID)
		}
		return nil
	}
	r.Get("/wopi/files/{id}", h.ServeHTTP)
	r.Post("/wopi/files/{id}", h.ServeHTTP)
	r.Get("/wopi/files/{id}/contents", h.ServeHTTP)
	r.Post("/wopi/files/{id}/contents", h.ServeHTTP)
}
