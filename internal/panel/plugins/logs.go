package plugins

import (
	"sync"
	"time"
)

const defaultPluginLogCapacity = 200

// LogEntry 代表一筆收錄於記憶體緩衝區的單一插件日誌，供管理員於 /admin/plugins 即時檢視。
type LogEntry struct {
	Timestamp time.Time      `json:"timestamp"`
	Level     string         `json:"level"`  // debug | info | warn | error
	Source    string         `json:"source"` // host.log | stderr | lifecycle
	Message   string         `json:"message"`
	Fields    map[string]any `json:"fields,omitempty"`
}

// LogBuffer 為執行緒安全的環形日誌緩衝區，避免長時間執行導致記憶體無限膨脹。
type LogBuffer struct {
	mu      sync.RWMutex
	cap     int
	entries []LogEntry
}

// NewLogBuffer 建立指定容量的插件日誌緩衝區。
func NewLogBuffer(capacity int) *LogBuffer {
	if capacity <= 0 {
		capacity = defaultPluginLogCapacity
	}
	return &LogBuffer{
		cap:     capacity,
		entries: make([]LogEntry, 0, capacity),
	}
}

// Append 寫入一筆日誌，超過容量時自動淘汰最舊紀錄。
func (b *LogBuffer) Append(entry LogEntry) {
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.entries) >= b.cap {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
		return
	}
	b.entries = append(b.entries, entry)
}

// List 回傳最近的 limit 筆日誌（由舊到新排序）。
func (b *LogBuffer) List(limit int) []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	n := len(b.entries)
	if n == 0 {
		return []LogEntry{}
	}
	if limit <= 0 || limit > n {
		limit = n
	}
	start := n - limit
	out := make([]LogEntry, limit)
	copy(out, b.entries[start:])
	return out
}

// Clear 清空緩衝區。
func (b *LogBuffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.entries = b.entries[:0]
}
