package httpapi

import (
	"context"
	"encoding/json"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"net/http"
	"slices"
	"strings"
	"time"
)

func validPolicy(p domain.Policy) bool {
	return slices.Contains([]string{"", "space", "load", "latency", "balanced"}, p.Strategy) && p.Reserve >= 0 && p.Reserve < 100 && min(p.MaxMembers, p.MaxShared, p.MaxShares, p.Downloads) >= 0 && p.MonthlyGB >= 0 && p.MonthlyGB < 1<<33
}
func score(n domain.Node, p domain.Policy, quota, latency int64) (float64, bool) {
	if n.Status != domain.NodeStatusOnline || n.MaintenanceMode || !n.AllowNewDrives || n.StorageLimitBytes <= 0 || n.Stats == nil || len(p.Nodes) > 0 && !slices.Contains(p.Nodes, n.ID) || strings.TrimSpace(p.Region) != "" && !strings.EqualFold(strings.TrimSpace(p.Region), n.Region) {
		return 0, false
	}
	cap := n.StorageLimitBytes
	free := min(cap-n.StorageReservedBytes-n.StorageUsedBytes, n.Stats.Capacity.AvailableBytes)
	if p.Strict {
		free = min(free, cap-n.StorageReservedBytes-n.StorageAllocBytes)
	}
	free -= cap / 100 * int64(p.Reserve)
	if free < quota {
		return 0, false
	}
	load := float64(n.Stats.ActiveUploads + n.Stats.ActiveDownloads)
	switch p.Strategy {
	case "latency":
		return -float64(latency), true
	case "load":
		return -load, true
	case "balanced":
		return float64(free) / float64(cap) / (1 + load), true
	}
	return float64(free), true
}
func (s *Server) place(ctx context.Context, planID, manual string, gb int64) string {
	if gb <= 0 || gb >= 1<<33 {
		return ""
	}
	plan, err := s.store.GetPlanByID(ctx, planID)
	if err != nil {
		return ""
	}
	ns, err := s.store.ListNodes(ctx)
	if err != nil {
		return ""
	}
	p := plan.Policy
	labels, e := s.labels(ctx)
	if e != nil {
		return ""
	}
	type result struct {
		id    string
		value float64
		ok    bool
	}
	results := make(chan result, len(ns))
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	count := 0
	for _, n := range s.nodeMgr.EnrichNodes(ctx, ns) {
		label := labels[n.ID]
		if p.Group != "" && p.Group != label.Group || p.Medium != "" && p.Medium != label.Medium {
			continue
		}
		if manual != "" && manual != n.ID || n.Status != domain.NodeStatusOnline || !n.AllowNewDrives || n.MaintenanceMode {
			continue
		}
		count++
		go func(n domain.Node) {
			st, ms, err := s.nodeMgr.MeasureNodeLatency(ctx, n.ID)
			n.Stats = &st
			value, ok := score(n, p, gb<<30, ms)
			results <- result{n.ID, value, ok && err == nil}
		}(n)
	}
	var best result
	for i := 0; i < count; i++ {
		select {
		case t := <-results:
			if t.ok && (!best.ok || t.value > best.value || t.value == best.value && t.id < best.id) {
				best = t
			}
		case <-ctx.Done():
			return best.id
		}
	}
	return best.id
}
func (s *Server) withinTraffic(ctx context.Context, u *domain.User, p domain.Policy, size int64) bool {
	if p.MonthlyGB == 0 {
		return true
	}
	up, down, err := s.fullStore.GetMonthlyUsage(ctx, u.ID, time.Now().UTC().Format("2006-01"))
	return err == nil && size <= (p.MonthlyGB<<30)-up-down
}

type nodeLabel struct {
	Group  string
	Medium string
}

func (s *Server) labels(ctx context.Context) (map[string]nodeLabel, error) {
	m := map[string]nodeLabel{}
	v, ok, err := s.store.GetSetting(ctx, "placement_labels")
	if err == nil && ok {
		err = json.Unmarshal([]byte(v), &m)
	}
	return m, err
}
func (s *Server) nodeLabels(w http.ResponseWriter, r *http.Request) {
	m, e := s.labels(r.Context())
	if e != nil {
		writeError(w, 500, "群組讀取失敗")
		return
	}
	if r.Method == "PUT" {
		var next map[string]nodeLabel
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1048576)).Decode(&next) != nil || next == nil {
			writeError(w, 400, "群組格式錯誤")
			return
		}
		for _, l := range next {
			if len(l.Group) > 128 || !slices.Contains([]string{"", "HDD", "SSD", "NVMe"}, l.Medium) {
				writeError(w, 400, "群組名稱或媒體類型無效")
				return
			}
		}
		b, _ := json.Marshal(next)
		if s.store.SetSetting(r.Context(), "placement_labels", string(b)) != nil {
			writeError(w, 500, "無法儲存群組")
			return
		}
		m = next
	}
	writeJSON(w, 200, map[string]any{"labels": m})
}
