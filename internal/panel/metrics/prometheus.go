package metrics

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// Collector 負責追蹤 Panel 執行期指標並輸出標準 Prometheus text exposition format（純 Go，零外部依賴）。
type Collector struct {
	store     domain.FullStore
	featMgr   *features.Manager
	startTime time.Time

	httpRequestsTotal atomic.Int64
	httpErrorsTotal   atomic.Int64
	instantUploads    atomic.Int64
}

// NewCollector 建立 Prometheus 指標收集器。
func NewCollector(store domain.FullStore, featMgr *features.Manager) *Collector {
	return &Collector{
		store:     store,
		featMgr:   featMgr,
		startTime: time.Now().UTC(),
	}
}

// RecordHTTPRequest 記錄每一次 HTTP 請求與 5xx 錯誤次數。
func (c *Collector) RecordHTTPRequest(status int) {
	if c == nil {
		return
	}
	c.httpRequestsTotal.Add(1)
	if status >= 500 {
		c.httpErrorsTotal.Add(1)
	}
}

// RecordInstantUpload 記錄一次同節點 SHA-256 秒傳命中。
func (c *Collector) RecordInstantUpload() {
	if c == nil {
		return
	}
	c.instantUploads.Add(1)
}

// ServeHTTP 處理 GET /metrics 請求（受管理員功能開關與可選 Bearer Token 保護）。
func (c *Collector) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c.featMgr != nil {
		cfg := c.featMgr.Get(r.Context()).Metrics
		if !cfg.Enabled {
			http.Error(w, "Prometheus /metrics 端點尚未在管理後台啟用", http.StatusNotFound)
			return
		}
		if cfg.BearerToken != "" {
			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			token := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
			if !strings.HasPrefix(authHeader, "Bearer ") || !security.ConstantTimeEqual(token, cfg.BearerToken) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="MyCloud Metrics"`)
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
		}
	}

	var b strings.Builder
	writeGauge := func(name, help string, val float64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %g\n", name, help, name, name, val)
	}
	writeCounter := func(name, help string, val int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s counter\n%s %d\n", name, help, name, name, val)
	}

	writeGauge("mycloud_uptime_seconds", "MyCloud Panel 持續運行秒數", time.Since(c.startTime).Seconds())
	writeCounter("mycloud_http_requests_total", "Panel 累計處理 HTTP 請求總數", c.httpRequestsTotal.Load())
	writeCounter("mycloud_http_errors_5xx_total", "Panel 累計 5xx 伺服器錯誤總數", c.httpErrorsTotal.Load())
	writeCounter("mycloud_instant_uploads_total", "同節點 SHA-256 秒傳去重命中總數", c.instantUploads.Load())

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	writeGauge("mycloud_process_goroutines", "目前執行中的 Goroutine 數量", float64(runtime.NumGoroutine()))
	writeGauge("mycloud_process_memory_alloc_bytes", "目前 Go Heap 已配置記憶體位元組數", float64(mem.Alloc))

	if c.store != nil {
		ctx := r.Context()
		if users, err := c.store.ListUsers(ctx); err == nil {
			writeGauge("mycloud_users_total", "系統註冊使用者總數", float64(len(users)))
		}
		if nodes, err := c.store.ListNodes(ctx); err == nil {
			var online int
			var phys, used, alloc int64
			for _, n := range nodes {
				if n.Status == domain.NodeStatusOnline {
					online++
				}
				phys += n.StorageLimitBytes
				used += n.StorageUsedBytes
				alloc += n.StorageAllocBytes
			}
			writeGauge("mycloud_nodes_total", "已註冊儲存節點總數", float64(len(nodes)))
			writeGauge("mycloud_nodes_online", "目前在線儲存節點數", float64(online))
			writeGauge("mycloud_storage_physical_bytes", "所有節點實體容量上限總和（bytes）", float64(phys))
			writeGauge("mycloud_storage_used_bytes", "所有節點已使用容量總和（bytes）", float64(used))
			writeGauge("mycloud_storage_allocated_bytes", "所有節點已分配配額總和（bytes）", float64(alloc))
		}
		if drives, err := c.store.ListAllDrives(ctx); err == nil {
			writeGauge("mycloud_drives_total", "雲端硬碟總數", float64(len(drives)))
		}
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}
