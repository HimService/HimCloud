package httpapi

import (
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"testing"
)

func TestPlacementRules(t *testing.T) {
	n := domain.Node{ID: "a", Region: "TW", Status: domain.NodeStatusOnline, AllowNewDrives: true, StorageLimitBytes: 1000, StorageAllocBytes: 950, Stats: &protocol.NodeStats{ActiveUploads: 2, Capacity: protocol.CapacityBreakdown{AvailableBytes: 800}}}
	for _, p := range []domain.Policy{{Strict: true}, {Region: "JP"}, {Nodes: []string{"b"}}, {Reserve: 71}} {
		if _, ok := score(n, p, 100, 9); ok {
			t.Fatal(p)
		}
	}
	for strategy, want := range map[string]float64{"latency": -9, "load": -2, "space": 700} {
		if v, ok := score(n, domain.Policy{Strategy: strategy, Reserve: 10}, 100, 9); !ok || v != want {
			t.Fatal(strategy, v)
		}
	}
	n.MaintenanceMode = true
	if _, ok := score(n, domain.Policy{}, 100, 9); ok {
		t.Fatal("maintenance")
	}
}
