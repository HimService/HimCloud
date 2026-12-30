package httpapi

import (
	"context"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
	"net/url"
	"time"
)

func (s *Server) promoteStandby(ctx context.Context, db domain.ProtectionStore, p domain.Protection) error {
	ctx, cancel := context.WithTimeout(ctx, 24*time.Hour)
	defer cancel()
	a, e := s.store.GetNodeByID(ctx, p.Source)
	if e != nil || a.MaintenanceMode || a.IsLocal || p.Kind != "standby" || p.Source == p.Target {
		return domain.ErrConflict
	}
	b, e := s.store.GetNodeByID(ctx, p.Target)
	if e != nil || b.MaintenanceMode || b.IsLocal || b.Status != domain.NodeStatusOnline || s.protectionEndpoint(b) == "" {
		return domain.ErrConflict
	}
	c, e := s.nodeMgr.ClientForNode(b.ID)
	if e != nil {
		return e
	}
	files, e := db.StandbyInventory(ctx, a.ID)
	if e != nil {
		return e
	}
	mode := "plain"
	if p.Encrypted {
		mode = "encrypted"
	}
	stats, e := c.GetStats(ctx)
	if e != nil {
		return e
	}
	remaining := stats.Capacity.AvailableBytes
	unique := map[string]bool{}
	for _, f := range files {
		if !unique[f.Object] {
			if f.Size < 0 || f.Size > remaining {
				return domain.ErrDAVQuota
			}
			remaining -= f.Size
			unique[f.Object] = true
		}
	}
	seen := map[string]string{}
	for _, f := range files {
		if _, e = s.nodeMgr.ClientForNode(a.ID); e == nil {
			return domain.ErrConflict
		}
		if !security.IsValidSHA256Hex(f.SHA) || f.Size < 0 || f.Object == "" {
			return domain.ErrConflict
		}
		if prev, ok := seen[f.Object]; ok {
			if prev != f.SHA {
				return domain.ErrConflict
			}
			continue
		}
		tok, e := s.signer.Sign(security.TransferClaims{UserID: a.ID, NodeID: b.ID, DriveID: f.Drive, Scope: "vault.restore", FileID: f.SHA, UploadID: p.Pool, VersionID: mode, MaxBytes: f.Size}, 5*time.Minute)
		if e != nil {
			return e
		}
		if e = c.PullObject(ctx, protocol.PullObjectRequest{ObjectID: f.Object, DriveID: f.Drive, ExpectedSHA256: f.SHA, SourceURL: s.protectionEndpoint(b) + "/protection/content?token=" + url.QueryEscape(tok)}); e != nil {
			return domain.ErrConflict
		}
		if e = c.VerifyObject(ctx, f.Object); e != nil {
			return e
		}
		seen[f.Object] = f.SHA
	}
	s.placementMu.Lock()
	defer s.placementMu.Unlock()
	if _, e = s.nodeMgr.ClientForNode(a.ID); e == nil {
		return domain.ErrConflict
	}
	if _, e = s.nodeMgr.ClientForNode(b.ID); e != nil {
		return e
	}
	return db.PromoteStandby(ctx, p, files)
}
