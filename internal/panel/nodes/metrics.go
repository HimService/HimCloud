package nodes

import (
	"context"
	"fmt"
	"time"

	"github.com/mycloud/mycloud/internal/shared/protocol"
)

const (
	maxMetricsHistoryPerNode  = 60
	diskAlertThresholdPercent = 90.0
	alertCooldownDuration     = 10 * time.Minute
)

// NodeMetricPoint 記錄單一時間點的節點即時資源採樣，存於記憶體環形緩衝區以避免拖垮 SQLite。
type NodeMetricPoint struct {
	Timestamp         time.Time `json:"timestamp"`
	CPUPercent        float64   `json:"cpu_percent"`
	MemoryUsedBytes   uint64    `json:"memory_used_bytes"`
	MemoryMaxBytes    uint64    `json:"memory_max_bytes"`
	StorageUsedBytes  int64     `json:"storage_used_bytes"`
	StorageLimitBytes int64     `json:"storage_limit_bytes"`
	ActiveUploads     int       `json:"active_uploads"`
	ActiveDownloads   int       `json:"active_downloads"`
	LatencyMs         int64     `json:"latency_ms"`
}

// SetAlertHandler 註冊節點告警通知回呼（例如 Discord Webhook）。
func (m *Manager) SetAlertHandler(fn func(ctx context.Context, title, description string) error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onAlert = fn
}

// RecordMetrics 寫入最新統計、保留最近 60 筆時序資料，並在磁碟使用率超過 90% 時觸發告警。
func (m *Manager) RecordMetrics(ctx context.Context, nodeID, nodeName string, storageLimitBytes int64, stats protocol.NodeStats, latencyMs int64) {
	now := time.Now().UTC()
	stats.NodeID = nodeID
	if stats.ReportedAt.IsZero() {
		stats.ReportedAt = now
	}

	effectiveLimit := storageLimitBytes
	if effectiveLimit <= 0 && stats.Capacity.PhysicalBytes > 0 {
		effectiveLimit = stats.Capacity.PhysicalBytes
	}

	point := NodeMetricPoint{
		Timestamp:         now,
		CPUPercent:        stats.CPUPercent,
		MemoryUsedBytes:   stats.MemoryUsedBytes,
		MemoryMaxBytes:    stats.MemoryMaxBytes,
		StorageUsedBytes:  stats.Capacity.UsedBytes,
		StorageLimitBytes: effectiveLimit,
		ActiveUploads:     stats.ActiveUploads,
		ActiveDownloads:   stats.ActiveDownloads,
		LatencyMs:         latencyMs,
	}

	m.mu.Lock()
	m.latestStats[nodeID] = stats
	hist := append(m.metricsHistory[nodeID], point)
	if len(hist) > maxMetricsHistoryPerNode {
		hist = hist[len(hist)-maxMetricsHistoryPerNode:]
	}
	m.metricsHistory[nodeID] = hist
	m.mu.Unlock()

	if effectiveLimit > 0 {
		usagePct := (float64(stats.Capacity.UsedBytes) / float64(effectiveLimit)) * 100
		if usagePct >= diskAlertThresholdPercent {
			label := nodeName
			if label == "" {
				label = nodeID
			}
			m.emitAlert(
				ctx,
				"disk:"+nodeID,
				"MyCloud 節點磁碟容量告警",
				fmt.Sprintf("節點 **%s** 磁碟使用率已達 **%.1f%%**（已用 %d MB / 上限 %d MB），建議儘速擴容或開啟維護模式排空遷移。",
					label, usagePct, stats.Capacity.UsedBytes/(1024*1024), effectiveLimit/(1024*1024)),
			)
		}
	}
}

// GetMetricsHistory 回傳指定節點最近 60 筆時序監控資料的副本。
func (m *Manager) GetMetricsHistory(nodeID string) []NodeMetricPoint {
	m.mu.RLock()
	defer m.mu.RUnlock()
	src := m.metricsHistory[nodeID]
	if len(src) == 0 {
		return []NodeMetricPoint{}
	}
	out := make([]NodeMetricPoint, len(src))
	copy(out, src)
	return out
}

// GetLatestStats 回傳指定節點的最新即時統計資訊。
func (m *Manager) GetLatestStats(nodeID string) (protocol.NodeStats, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	st, ok := m.latestStats[nodeID]
	return st, ok
}

// MeasureNodeLatency 透過 GetStats 即時量測 Panel 與指定節點的往返延遲（毫秒）。
func (m *Manager) MeasureNodeLatency(ctx context.Context, nodeID string) (protocol.NodeStats, int64, error) {
	nc, err := m.ClientForNode(nodeID)
	if err != nil {
		return protocol.NodeStats{}, -1, err
	}
	start := time.Now()
	stats, err := nc.GetStats(ctx)
	if err != nil {
		return protocol.NodeStats{}, -1, err
	}
	return stats, time.Since(start).Milliseconds(), nil
}

// emitAlert 具備冷卻時間保護的告警發送器，避免同一異常在短時間內重複洗版。
func (m *Manager) emitAlert(ctx context.Context, key, title, description string) {
	now := time.Now().UTC()
	m.mu.Lock()
	handler := m.onAlert
	if handler == nil {
		m.mu.Unlock()
		return
	}
	if last, ok := m.alertCooldowns[key]; ok && now.Sub(last) < alertCooldownDuration {
		m.mu.Unlock()
		return
	}
	m.alertCooldowns[key] = now
	m.mu.Unlock()

	go func() {
		alertCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := handler(alertCtx, title, description); err != nil {
			m.logger.Warn("發送節點告警通知失敗", "key", key, "error", err)
		}
	}()
}
