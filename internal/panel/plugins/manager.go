package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/eventbus"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/internal/shared/version"
)

// 插件生命週期狀態常數。
const (
	StatusDisabled      = "disabled"       // 預設狀態：已掃描但未啟用
	StatusRunning       = "running"        // 已啟用且行程正常執行中
	StatusNeedsApproval = "needs_approval" // 插件新增了未核准的權限，須管理員重新審閱
	StatusError         = "error"          // 啟動失敗或連續崩潰熔斷
	StatusInvalid       = "invalid"        // plugin.json 格式錯誤或缺少執行檔
)

const defaultSyncInterceptTimeout = 2 * time.Second

// PluginStats 記錄單一插件的執行健康與流量統計，供管理員後台即時檢視。
type PluginStats struct {
	EventsDispatched int64      `json:"events_dispatched"`
	ActionsInvoked   int64      `json:"actions_invoked"`
	InterceptsRun    int64      `json:"intercepts_run"`
	WebhooksHandled  int64      `json:"webhooks_handled"`
	ErrorsCount      int64      `json:"errors_count"`
	LastPingMs       int64      `json:"last_ping_ms"`
	StartedAt        *time.Time `json:"started_at,omitempty"`
}

// PluginView 為回傳給管理員後台的插件完整檢視模型。
type PluginView struct {
	ID                   string           `json:"id"`
	Name                 string           `json:"name"`
	Version              string           `json:"version"`
	Description          string           `json:"description,omitempty"`
	Author               string           `json:"author,omitempty"`
	Homepage             string           `json:"homepage,omitempty"`
	Runtime              string           `json:"runtime"`
	Dir                  string           `json:"dir"`
	Enabled              bool             `json:"enabled"`
	Status               string           `json:"status"`
	LastError            string           `json:"last_error,omitempty"`
	Capabilities         []CapabilityMeta `json:"capabilities"`
	ApprovedCapabilities []string         `json:"approved_capabilities"`
	PendingCapabilities  []CapabilityMeta `json:"pending_capabilities"`
	Extensions           ExtensionsSpec   `json:"extensions"`
	ConfigSchema         map[string]any   `json:"config_schema,omitempty"`
	Config               map[string]any   `json:"config"`
	Stats                PluginStats      `json:"stats"`
	UpdatedAt            *time.Time       `json:"updated_at,omitempty"`
}

// UIFileAction 為提供給前端 UI 擴充槽的已啟用插件動作項目。
type UIFileAction struct {
	PluginID     string         `json:"plugin_id"`
	PluginName   string         `json:"plugin_name"`
	ActionID     string         `json:"action_id"`
	Label        string         `json:"label"`
	Description  string         `json:"description,omitempty"`
	MimePatterns []string       `json:"mime_patterns,omitempty"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
}

// UIPreviewer 為提供給前端 FilePreviewModal 的已啟用第三方 Sandboxed Iframe 預覽器。
type UIPreviewer struct {
	PluginID     string   `json:"plugin_id"`
	PluginName   string   `json:"plugin_name"`
	PreviewerID  string   `json:"previewer_id"`
	Label        string   `json:"label"`
	EntryURL     string   `json:"entry_url"`
	MimePatterns []string `json:"mime_patterns,omitempty"`
	Extensions   []string `json:"extensions,omitempty"`
}

type managedPlugin struct {
	id                   string
	dir                  string
	manifest             *Manifest
	manifestErr          string
	enabled              bool
	status               string
	lastError            string
	approvedCapabilities []string
	config               map[string]any
	updatedAt            time.Time
	rt                   Runtime
	logs                 *LogBuffer
	stats                PluginStats
	crashCount           int
	lastCrashAt          time.Time
}

// Manager 統一管理 Panel 插件的掃描、權限審閱、生命週期、設定熱更新、事件派發、同步攔截與排程。
type Manager struct {
	cfg            config.PluginsConfig
	store          domain.FullStore
	bus            *eventbus.Bus
	guard          *PermissionGuard
	logger         *slog.Logger
	runtimeFactory RuntimeFactory

	mu          sync.RWMutex
	plugins     map[string]*managedPlugin
	unsubEvents func()
	schedCancel context.CancelFunc
	closed      bool
}

// NewManager 建立 Panel 插件管理器。
func NewManager(cfg config.PluginsConfig, store domain.FullStore, bus *eventbus.Bus, logger *slog.Logger) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Dir == "" {
		cfg.Dir = config.DefaultPluginsDir
	}
	if cfg.CallTimeoutSec <= 0 {
		cfg.CallTimeoutSec = config.DefaultPluginTimeoutSec
	}
	if cfg.MaxRestarts <= 0 {
		cfg.MaxRestarts = config.DefaultPluginMaxRestarts
	}

	m := &Manager{
		cfg:     cfg,
		store:   store,
		bus:     bus,
		guard:   NewPermissionGuard(store, logger),
		logger:  logger,
		plugins: make(map[string]*managedPlugin),
	}
	m.guard.SetHostServices(HostServices{
		OnLog: func(pluginID, level, message string, fields map[string]any) {
			m.appendLog(pluginID, level, "host.log", message, fields)
		},
	})
	m.runtimeFactory = func(opts RuntimeOptions) (Runtime, error) {
		return NewProcessRuntime(opts, logger)
	}
	return m
}

// SetHostServices 由 Panel Server 注入進階 Host 服務（短效下載票券、通知發送），並自動保留日誌收錄回呼。
func (m *Manager) SetHostServices(svc HostServices) {
	origOnLog := svc.OnLog
	svc.OnLog = func(pluginID, level, message string, fields map[string]any) {
		m.appendLog(pluginID, level, "host.log", message, fields)
		if origOnLog != nil {
			origOnLog(pluginID, level, message, fields)
		}
	}
	m.guard.SetHostServices(svc)
}

// SetRuntimeFactory 允許測試或未來進階擴充替換底層插件執行環境工廠。
func (m *Manager) SetRuntimeFactory(factory RuntimeFactory) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if factory != nil {
		m.runtimeFactory = factory
	}
}

// Enabled 回報系統設定是否啟用插件子系統。
func (m *Manager) Enabled() bool {
	return m.cfg.Enabled
}

// PluginsDir 回傳目前設定的插件掃描目錄。
func (m *Manager) PluginsDir() string {
	return m.cfg.Dir
}

// Start 初始化插件系統：確保目錄存在、掃描插件、訂閱事件匯流排、啟動排程器，並僅啟動管理員已核准且啟用的插件。
func (m *Manager) Start(ctx context.Context) error {
	if !m.cfg.Enabled {
		m.logger.Info("Panel 插件系統已於設定檔停用")
		return nil
	}
	if err := os.MkdirAll(m.cfg.Dir, 0o755); err != nil {
		return fmt.Errorf("建立插件目錄 %s 失敗: %w", m.cfg.Dir, err)
	}
	if err := m.Rescan(ctx); err != nil {
		return err
	}
	if m.bus != nil {
		m.unsubEvents = m.bus.Subscribe(eventbus.TopicWildcard, m.handleDomainEvent)
	}
	schedCtx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.schedCancel = cancel
	m.mu.Unlock()
	go m.runSchedulerLoop(schedCtx)
	return nil
}

// Rescan 重新掃描 plugins/ 目錄，將新發現的插件以「預設停用」載入清單，並同步啟動已啟用且權限完備的插件。
func (m *Manager) Rescan(ctx context.Context) error {
	if !m.cfg.Enabled {
		return nil
	}
	if err := os.MkdirAll(m.cfg.Dir, 0o755); err != nil {
		return fmt.Errorf("建立插件目錄 %s 失敗: %w", m.cfg.Dir, err)
	}

	entries, err := os.ReadDir(m.cfg.Dir)
	if err != nil {
		return fmt.Errorf("掃描插件目錄失敗: %w", err)
	}

	records, err := m.store.ListPluginRecords(ctx)
	if err != nil {
		return fmt.Errorf("讀取插件資料庫紀錄失敗: %w", err)
	}
	recMap := make(map[string]domain.PluginRecord, len(records))
	for _, r := range records {
		recMap[r.ID] = r
	}

	discovered := make(map[string]*managedPlugin)
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		pluginDir := filepath.Join(m.cfg.Dir, entry.Name())
		manifestPath := filepath.Join(pluginDir, "plugin.json")
		if _, statErr := os.Stat(manifestPath); os.IsNotExist(statErr) {
			continue
		}

		manifest, mErr := LoadManifest(pluginDir)
		if mErr != nil {
			fallbackID := entry.Name()
			discovered[fallbackID] = &managedPlugin{
				id:          fallbackID,
				dir:         pluginDir,
				manifestErr: mErr.Error(),
				status:      StatusInvalid,
				lastError:   mErr.Error(),
				config:      map[string]any{},
				logs:        NewLogBuffer(defaultPluginLogCapacity),
			}
			continue
		}

		mp := &managedPlugin{
			id:                   manifest.ID,
			dir:                  pluginDir,
			manifest:             manifest,
			enabled:              false, // 安全預設：新發現的插件永遠預設停用
			status:               StatusDisabled,
			approvedCapabilities: []string{},
			config:               defaultConfigFromSchema(manifest.ConfigSchema),
			logs:                 NewLogBuffer(defaultPluginLogCapacity),
		}

		if rec, ok := recMap[manifest.ID]; ok {
			mp.enabled = rec.Enabled
			mp.approvedCapabilities = append([]string(nil), rec.ApprovedCapabilities...)
			mp.lastError = rec.LastError
			mp.updatedAt = rec.UpdatedAt
			if strings.TrimSpace(rec.ConfigJSON) != "" {
				var parsed map[string]any
				if err := json.Unmarshal([]byte(rec.ConfigJSON), &parsed); err == nil && parsed != nil {
					for k, v := range parsed {
						mp.config[k] = v
					}
				}
			}
		} else {
			now := time.Now().UTC()
			mp.updatedAt = now
			cfgBytes, _ := json.Marshal(mp.config)
			_ = m.store.UpsertPluginRecord(ctx, &domain.PluginRecord{
				ID:                   mp.id,
				Enabled:              false,
				ConfigJSON:           string(cfgBytes),
				ApprovedCapabilities: []string{},
				UpdatedAt:            now,
			})
		}

		discovered[manifest.ID] = mp
	}

	m.mu.Lock()
	var toStop []Runtime
	for id, old := range m.plugins {
		if _, exists := discovered[id]; !exists {
			if old.rt != nil {
				toStop = append(toStop, old.rt)
			}
			delete(m.plugins, id)
		}
	}
	var toStart []string
	for id, mp := range discovered {
		if existing, ok := m.plugins[id]; ok {
			if existing.logs != nil {
				mp.logs = existing.logs
			}
			if existing.rt != nil && existing.rt.Alive() {
				if mp.manifest != nil && mp.enabled && len(computePendingCapabilities(mp.manifest.Capabilities, mp.approvedCapabilities)) == 0 {
					mp.rt = existing.rt
					mp.status = StatusRunning
					mp.stats = existing.stats
					mp.crashCount = existing.crashCount
				} else {
					toStop = append(toStop, existing.rt)
				}
			}
		}
		m.plugins[id] = mp
		if mp.manifest != nil && mp.enabled && mp.rt == nil {
			toStart = append(toStart, id)
		}
	}
	m.mu.Unlock()

	for _, rt := range toStop {
		_ = rt.Stop(ctx)
	}

	for _, id := range toStart {
		if err := m.startPluginByID(ctx, id); err != nil {
			m.logger.Warn("自動啟動已啟用插件失敗", "plugin_id", id, "error", err)
		}
	}
	return nil
}

// Enable 由管理員明確確認權限後啟用指定插件。
func (m *Manager) Enable(ctx context.Context, pluginID string, approveCapabilities []string) (*PluginView, error) {
	if !m.cfg.Enabled {
		return nil, errors.New("插件系統目前未啟用")
	}

	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	if mp.manifest == nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("插件 Manifest 無效，無法啟用: %s", mp.manifestErr)
	}

	approved := normalizeStringSet(approveCapabilities)
	pending := computePendingCapabilities(mp.manifest.Capabilities, approved)
	if len(pending) > 0 {
		m.mu.Unlock()
		return nil, fmt.Errorf("啟用前必須先核准所有宣告權限，尚缺: %s", strings.Join(pending, ", "))
	}

	mp.enabled = true
	mp.approvedCapabilities = approved
	mp.lastError = ""
	mp.crashCount = 0
	mp.updatedAt = time.Now().UTC()
	cfgBytes, _ := json.Marshal(mp.config)
	rec := &domain.PluginRecord{
		ID:                   mp.id,
		Enabled:              true,
		ConfigJSON:           string(cfgBytes),
		ApprovedCapabilities: approved,
		LastError:            "",
		UpdatedAt:            mp.updatedAt,
	}
	m.mu.Unlock()

	if err := m.store.UpsertPluginRecord(ctx, rec); err != nil {
		return nil, fmt.Errorf("儲存插件啟用狀態失敗: %w", err)
	}

	if err := m.startPluginByID(ctx, pluginID); err != nil {
		return m.Get(ctx, pluginID), err
	}
	return m.Get(ctx, pluginID), nil
}

// Disable 停用插件並安全終止其子行程。
func (m *Manager) Disable(ctx context.Context, pluginID string) (*PluginView, error) {
	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	rt := mp.rt
	mp.rt = nil
	mp.enabled = false
	mp.status = StatusDisabled
	mp.lastError = ""
	mp.stats.StartedAt = nil
	mp.updatedAt = time.Now().UTC()
	cfgBytes, _ := json.Marshal(mp.config)
	rec := &domain.PluginRecord{
		ID:                   mp.id,
		Enabled:              false,
		ConfigJSON:           string(cfgBytes),
		ApprovedCapabilities: mp.approvedCapabilities,
		LastError:            "",
		UpdatedAt:            mp.updatedAt,
	}
	m.mu.Unlock()

	if rt != nil {
		_ = rt.Stop(ctx)
	}
	m.appendLog(pluginID, "info", "lifecycle", "插件已由管理員停用", nil)
	if err := m.store.UpsertPluginRecord(ctx, rec); err != nil {
		return nil, fmt.Errorf("儲存插件停用狀態失敗: %w", err)
	}
	return m.Get(ctx, pluginID), nil
}

// UpdateConfig 更新插件設定並持久化至資料庫；若插件正在執行中，透過 plugin.config_update 即時熱推送。
func (m *Manager) UpdateConfig(ctx context.Context, pluginID string, newConfig map[string]any) (*PluginView, error) {
	if newConfig == nil {
		newConfig = map[string]any{}
	}

	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	merged := make(map[string]any, len(newConfig))
	for k, v := range newConfig {
		merged[k] = v
	}
	mp.config = merged
	mp.updatedAt = time.Now().UTC()
	rt := mp.rt
	cfgBytes, err := json.Marshal(merged)
	if err != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("序列化插件設定失敗: %w", err)
	}
	rec := &domain.PluginRecord{
		ID:                   mp.id,
		Enabled:              mp.enabled,
		ConfigJSON:           string(cfgBytes),
		ApprovedCapabilities: mp.approvedCapabilities,
		LastError:            mp.lastError,
		UpdatedAt:            mp.updatedAt,
	}
	m.mu.Unlock()

	if err := m.store.UpsertPluginRecord(ctx, rec); err != nil {
		return nil, fmt.Errorf("儲存插件設定失敗: %w", err)
	}

	if rt != nil && rt.Alive() {
		callCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
		defer cancel()
		if err := rt.Call(callCtx, pluginrpc.MethodPluginConfigUpdate, pluginrpc.ConfigUpdateParams{
			Config: merged,
		}, nil); err != nil {
			m.recordPluginError(pluginID)
			m.appendLog(pluginID, "warn", "lifecycle", "設定熱推送失敗: "+err.Error(), nil)
			m.logger.Warn("插件設定熱推送失敗（設定已保存，將於重啟後套用）", "plugin_id", pluginID, "error", err)
		} else {
			m.appendLog(pluginID, "info", "lifecycle", "已完成插件設定熱更新", nil)
		}
	}
	return m.Get(ctx, pluginID), nil
}

// Reload 重新載入指定插件的 plugin.json，若已啟用則重啟子行程。
func (m *Manager) Reload(ctx context.Context, pluginID string) (*PluginView, error) {
	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	rt := mp.rt
	mp.rt = nil
	pluginDir := mp.dir
	m.mu.Unlock()

	if rt != nil {
		_ = rt.Stop(ctx)
	}

	manifest, mErr := LoadManifest(pluginDir)
	m.mu.Lock()
	if mErr != nil {
		mp.manifest = nil
		mp.manifestErr = mErr.Error()
		mp.status = StatusInvalid
		mp.lastError = mErr.Error()
		m.mu.Unlock()
		return m.Get(ctx, pluginID), mErr
	}
	mp.manifest = manifest
	mp.manifestErr = ""
	shouldStart := mp.enabled
	if !shouldStart {
		mp.status = StatusDisabled
	}
	m.mu.Unlock()

	if shouldStart {
		if err := m.startPluginByID(ctx, pluginID); err != nil {
			return m.Get(ctx, pluginID), err
		}
	}
	return m.Get(ctx, pluginID), nil
}

// Ping 探測執行中插件的健康狀態與 RPC 往返延遲（毫秒）。
func (m *Manager) Ping(ctx context.Context, pluginID string) (int64, error) {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	if !ok || mp.rt == nil || !mp.rt.Alive() {
		m.mu.RUnlock()
		return 0, fmt.Errorf("插件 %s 目前未處於執行中狀態", pluginID)
	}
	rt := mp.rt
	m.mu.RUnlock()

	start := time.Now()
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := rt.Call(callCtx, pluginrpc.MethodPluginPing, map[string]any{}, nil); err != nil {
		m.recordPluginError(pluginID)
		return 0, err
	}
	ms := time.Since(start).Milliseconds()
	m.mu.Lock()
	if cur, exists := m.plugins[pluginID]; exists {
		cur.stats.LastPingMs = ms
	}
	m.mu.Unlock()
	return ms, nil
}

// GetLogs 回傳指定插件最近的記憶體日誌緩衝清單。
func (m *Manager) GetLogs(pluginID string, limit int) []LogEntry {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	m.mu.RUnlock()
	if !ok || mp.logs == nil {
		return []LogEntry{}
	}
	return mp.logs.List(limit)
}

// List 回傳所有已發現插件的完整檢視清單（依 ID 排序）。
func (m *Manager) List(_ context.Context) []PluginView {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]PluginView, 0, len(m.plugins))
	for _, mp := range m.plugins {
		out = append(out, m.buildViewLocked(mp))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// Get 回傳單一插件檢視模型，若不存在則回傳 nil。
func (m *Manager) Get(_ context.Context, pluginID string) *PluginView {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		return nil
	}
	v := m.buildViewLocked(mp)
	return &v
}

// ListUIActions 回傳所有「執行中」插件宣告的檔案自訂動作，供前端 UI 擴充槽掛載。
func (m *Manager) ListUIActions() []UIFileAction {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]UIFileAction, 0)
	for _, mp := range m.plugins {
		if mp.status != StatusRunning || mp.manifest == nil || mp.rt == nil || !mp.rt.Alive() {
			continue
		}
		for _, act := range mp.manifest.Extensions.FileActions {
			out = append(out, UIFileAction{
				PluginID:     mp.id,
				PluginName:   mp.manifest.Name,
				ActionID:     act.ID,
				Label:        act.Label,
				Description:  act.Description,
				MimePatterns: act.MimePatterns,
				InputSchema:  act.InputSchema,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].PluginID == out[j].PluginID {
			return out[i].ActionID < out[j].ActionID
		}
		return out[i].PluginID < out[j].PluginID
	})
	return out
}

// ListUIPreviewers 回傳所有「執行中」插件宣告的第三方 Sandboxed Iframe 預覽器。
func (m *Manager) ListUIPreviewers() []UIPreviewer {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]UIPreviewer, 0)
	for _, mp := range m.plugins {
		if mp.status != StatusRunning || mp.manifest == nil || mp.rt == nil || !mp.rt.Alive() {
			continue
		}
		for _, pv := range mp.manifest.Extensions.Previewers {
			entry := strings.TrimLeft(strings.ReplaceAll(pv.Entry, "\\", "/"), "/")
			if entry == "" {
				continue
			}
			out = append(out, UIPreviewer{
				PluginID:     mp.id,
				PluginName:   mp.manifest.Name,
				PreviewerID:  pv.ID,
				Label:        pv.Label,
				EntryURL:     fmt.Sprintf("/api/v1/plugins/%s/assets/%s", mp.id, entry),
				MimePatterns: pv.MimePatterns,
				Extensions:   pv.Extensions,
			})
		}
	}
	return out
}

// ResolveAssetPath 驗證並解析已啟用插件的靜態前端資源路徑（嚴格防路徑穿越）。
func (m *Manager) ResolveAssetPath(pluginID, relPath string) (string, error) {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	if !ok || mp.status != StatusRunning || mp.manifest == nil {
		m.mu.RUnlock()
		return "", fmt.Errorf("插件 %s 未啟用或不存在", pluginID)
	}
	dir := mp.dir
	m.mu.RUnlock()

	return resolveSafeSubpath(dir, relPath, "插件靜態資源")
}

// InterceptSync 執行同步攔截鉤子（如 before_upload / before_share）。
// 為防慢速插件拖慢主流程，每個插件強制 2 秒逾時，逾時或通訊失敗預設採 Fail-Open 並記錄告警。
func (m *Manager) InterceptSync(ctx context.Context, hook, actorID string, payload map[string]any) (bool, string) {
	if !m.cfg.Enabled {
		return true, ""
	}
	requiredCap := "hooks.intercept:" + hook

	type target struct {
		id string
		rt Runtime
	}
	m.mu.RLock()
	var targets []target
	for _, mp := range m.plugins {
		if mp.status != StatusRunning || mp.manifest == nil || mp.rt == nil || !mp.rt.Alive() {
			continue
		}
		if !containsString(mp.manifest.Extensions.SyncHooks, hook) {
			continue
		}
		if !HasCapability(mp.approvedCapabilities, requiredCap) {
			continue
		}
		targets = append(targets, target{id: mp.id, rt: mp.rt})
	}
	m.mu.RUnlock()

	for _, t := range targets {
		callCtx, cancel := context.WithTimeout(ctx, defaultSyncInterceptTimeout)
		var res pluginrpc.InterceptResult
		err := t.rt.Call(callCtx, pluginrpc.MethodHookIntercept, pluginrpc.InterceptParams{
			Hook:    hook,
			ActorID: actorID,
			Payload: payload,
		}, &res)
		cancel()

		m.mu.Lock()
		if cur, ok := m.plugins[t.id]; ok {
			cur.stats.InterceptsRun++
		}
		m.mu.Unlock()

		if err != nil {
			m.recordPluginError(t.id)
			m.appendLog(t.id, "warn", "lifecycle", fmt.Sprintf("同步攔截鉤子 %s 逾時或失敗（已採 Fail-Open 放行）: %v", hook, err), nil)
			continue
		}
		if !res.Allow {
			reason := strings.TrimSpace(res.Reason)
			if reason == "" {
				reason = fmt.Sprintf("操作已被插件 %s 攔截拒絕", t.id)
			}
			m.appendLog(t.id, "info", "lifecycle", fmt.Sprintf("同步攔截鉤子 %s 拒絕操作: %s", hook, reason), nil)
			return false, reason
		}
	}
	return true, ""
}

// DispatchWebhook 將外部 Webhook 請求轉發給已宣告且具備 webhook.inbound 權限的執行中插件。
func (m *Manager) DispatchWebhook(ctx context.Context, pluginID string, params pluginrpc.WebhookReceiveParams) (*pluginrpc.WebhookReceiveResult, error) {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	if !ok || mp.manifest == nil {
		m.mu.RUnlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	if mp.status != StatusRunning || mp.rt == nil || !mp.rt.Alive() {
		m.mu.RUnlock()
		return nil, fmt.Errorf("插件 %s 目前未處於執行中狀態", pluginID)
	}
	if !HasCapability(mp.approvedCapabilities, CapWebhookInbound) {
		m.mu.RUnlock()
		return nil, errors.New("此插件未獲核准 webhook.inbound 權限")
	}
	if !containsString(mp.manifest.Extensions.Webhooks, params.Hook) && !containsString(mp.manifest.Extensions.Webhooks, "*") {
		m.mu.RUnlock()
		return nil, fmt.Errorf("插件 %s 未宣告 Webhook 端點: %s", pluginID, params.Hook)
	}
	rt := mp.rt
	m.mu.RUnlock()

	callCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
	defer cancel()
	var res pluginrpc.WebhookReceiveResult
	if err := rt.Call(callCtx, pluginrpc.MethodWebhookReceive, params, &res); err != nil {
		m.recordPluginError(pluginID)
		return nil, err
	}
	m.mu.Lock()
	if cur, exists := m.plugins[pluginID]; exists {
		cur.stats.WebhooksHandled++
	}
	m.mu.Unlock()
	return &res, nil
}

// InvokeFileAction 呼叫執行中插件的自訂動作（action.invoke）。
func (m *Manager) InvokeFileAction(ctx context.Context, pluginID string, params pluginrpc.ActionInvokeParams) (*pluginrpc.ActionInvokeResult, error) {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	if !ok || mp.manifest == nil {
		m.mu.RUnlock()
		return nil, fmt.Errorf("找不到插件: %s", pluginID)
	}
	if mp.status != StatusRunning || mp.rt == nil || !mp.rt.Alive() {
		m.mu.RUnlock()
		return nil, fmt.Errorf("插件 %s 目前未在執行中", pluginID)
	}
	actionAllowed := false
	for _, a := range mp.manifest.Extensions.FileActions {
		if a.ID == params.ActionID {
			actionAllowed = true
			break
		}
	}
	rt := mp.rt
	m.mu.RUnlock()

	if !actionAllowed {
		return nil, fmt.Errorf("插件 %s 未宣告動作 %s", pluginID, params.ActionID)
	}

	callCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
	defer cancel()
	var res pluginrpc.ActionInvokeResult
	if err := rt.Call(callCtx, pluginrpc.MethodActionInvoke, params, &res); err != nil {
		m.recordPluginError(pluginID)
		return nil, err
	}
	m.mu.Lock()
	if cur, exists := m.plugins[pluginID]; exists {
		cur.stats.ActionsInvoked++
	}
	m.mu.Unlock()
	return &res, nil
}

// Close 安全關閉所有執行中插件、停止排程器並取消事件訂閱。
func (m *Manager) Close() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	unsub := m.unsubEvents
	m.unsubEvents = nil
	schedCancel := m.schedCancel
	m.schedCancel = nil
	runtimes := make([]Runtime, 0, len(m.plugins))
	for _, mp := range m.plugins {
		if mp.rt != nil {
			runtimes = append(runtimes, mp.rt)
			mp.rt = nil
		}
	}
	m.mu.Unlock()

	if schedCancel != nil {
		schedCancel()
	}
	if unsub != nil {
		unsub()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, rt := range runtimes {
		_ = rt.Stop(ctx)
	}
}

func (m *Manager) startPluginByID(ctx context.Context, pluginID string) error {
	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok || mp.manifest == nil {
		m.mu.Unlock()
		return fmt.Errorf("找不到有效插件: %s", pluginID)
	}

	pending := computePendingCapabilities(mp.manifest.Capabilities, mp.approvedCapabilities)
	if len(pending) > 0 {
		mp.status = StatusNeedsApproval
		mp.lastError = "插件新增了未核准的權限，請管理員重新審閱並啟用: " + strings.Join(pending, ", ")
		m.mu.Unlock()
		m.persistError(ctx, pluginID, mp.lastError)
		return errors.New(mp.lastError)
	}

	if mp.rt != nil && mp.rt.Alive() {
		mp.status = StatusRunning
		m.mu.Unlock()
		return nil
	}

	factory := m.runtimeFactory
	approvedSnapshot := append([]string(nil), mp.approvedCapabilities...)
	cfgSnapshot := cloneMap(mp.config)
	opts := RuntimeOptions{
		PluginID:  mp.id,
		PluginDir: mp.dir,
		Manifest:  mp.manifest,
		Config:    cfgSnapshot,
		Callback: func(cbCtx context.Context, method string, params json.RawMessage) (any, error) {
			return m.guard.HandleCallback(cbCtx, mp.id, approvedSnapshot, method, params)
		},
		OnStderr: func(line string) {
			m.appendLog(mp.id, "warn", "stderr", line, nil)
		},
		OnExit: func(exitErr error) {
			m.handleUnexpectedExit(mp.id, exitErr)
		},
	}
	m.mu.Unlock()

	rt, err := factory(opts)
	if err != nil {
		m.markPluginError(ctx, pluginID, err.Error())
		return err
	}
	if err := rt.Start(ctx); err != nil {
		m.markPluginError(ctx, pluginID, err.Error())
		return err
	}

	initCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
	defer cancel()
	var initRes pluginrpc.InitResult
	if err := rt.Call(initCtx, pluginrpc.MethodPluginInit, pluginrpc.InitParams{
		PluginID:       pluginID,
		MyCloudVersion: version.Version,
		Config:         cfgSnapshot,
	}, &initRes); err != nil {
		_ = rt.Stop(context.Background())
		m.markPluginError(ctx, pluginID, "初始化握手失敗: "+err.Error())
		return fmt.Errorf("插件 %s 初始化握手失敗: %w", pluginID, err)
	}
	if !initRes.Ready {
		_ = rt.Stop(context.Background())
		errMsg := "插件回報尚未就緒 (ready=false)"
		m.markPluginError(ctx, pluginID, errMsg)
		return errors.New(errMsg)
	}

	now := time.Now().UTC()
	m.mu.Lock()
	if cur, exists := m.plugins[pluginID]; exists {
		cur.rt = rt
		cur.status = StatusRunning
		cur.lastError = ""
		cur.stats.StartedAt = &now
	}
	m.mu.Unlock()
	m.persistError(ctx, pluginID, "")
	m.appendLog(pluginID, "info", "lifecycle", fmt.Sprintf("插件已啟動 (v%s)", opts.Manifest.Version), nil)
	m.logger.Info("插件已啟動", "plugin_id", pluginID, "version", opts.Manifest.Version)
	return nil
}

func (m *Manager) handleUnexpectedExit(pluginID string, exitErr error) {
	errMsg := "插件行程意外終止"
	if exitErr != nil {
		errMsg = fmt.Sprintf("插件行程意外終止: %v", exitErr)
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	mp, ok := m.plugins[pluginID]
	if !ok || !mp.enabled {
		m.mu.Unlock()
		return
	}
	mp.rt = nil
	now := time.Now().UTC()
	if now.Sub(mp.lastCrashAt) > 5*time.Minute {
		mp.crashCount = 0
	}
	mp.crashCount++
	mp.lastCrashAt = now
	mp.status = StatusError
	mp.lastError = errMsg
	mp.stats.ErrorsCount++
	mp.stats.StartedAt = nil
	crashes := mp.crashCount
	maxRestarts := m.cfg.MaxRestarts
	m.mu.Unlock()

	m.appendLog(pluginID, "error", "lifecycle", errMsg, map[string]any{"crash_count": crashes})
	m.persistError(context.Background(), pluginID, errMsg)
	m.logger.Error("插件異常退出", "plugin_id", pluginID, "crash_count", crashes, "max_restarts", maxRestarts, "error", errMsg)

	if crashes >= maxRestarts {
		m.appendLog(pluginID, "error", "lifecycle", "連續崩潰次數達上限，已觸發熔斷停止自動重啟", nil)
		m.logger.Error("插件連續崩潰次數達上限，已觸發熔斷停止自動重啟", "plugin_id", pluginID)
		return
	}

	backoff := time.Duration(crashes*2) * time.Second
	time.AfterFunc(backoff, func() {
		m.mu.RLock()
		shouldRetry := !m.closed
		if mpCur, exists := m.plugins[pluginID]; exists && mpCur.enabled && mpCur.rt == nil {
			shouldRetry = shouldRetry && true
		} else {
			shouldRetry = false
		}
		m.mu.RUnlock()
		if shouldRetry {
			_ = m.startPluginByID(context.Background(), pluginID)
		}
	})
}

func (m *Manager) handleDomainEvent(ctx context.Context, ev eventbus.Event) {
	requiredCap := "events.subscribe:" + ev.Topic

	type target struct {
		id string
		rt Runtime
	}
	m.mu.RLock()
	targets := make([]target, 0)
	for _, mp := range m.plugins {
		if mp.status != StatusRunning || mp.manifest == nil || mp.rt == nil || !mp.rt.Alive() {
			continue
		}
		if !hookMatches(mp.manifest.Extensions.Hooks, ev.Topic) {
			continue
		}
		if !HasCapability(mp.approvedCapabilities, requiredCap) {
			continue
		}
		targets = append(targets, target{id: mp.id, rt: mp.rt})
	}
	m.mu.RUnlock()

	params := pluginrpc.EventParams{
		Topic:      ev.Topic,
		EventID:    ev.ID,
		ActorID:    ev.ActorID,
		ResourceID: ev.ResourceID,
		Timestamp:  ev.Timestamp.Unix(),
		Payload:    ev.Payload,
	}

	for _, t := range targets {
		callCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
		if err := t.rt.Call(callCtx, pluginrpc.MethodEventDispatch, params, nil); err != nil {
			m.recordPluginError(t.id)
			m.appendLog(t.id, "warn", "lifecycle", fmt.Sprintf("派發事件 %s 失敗: %v", ev.Topic, err), nil)
			m.logger.Warn("派發領域事件至插件失敗",
				"plugin_id", t.id,
				"topic", ev.Topic,
				"event_id", ev.ID,
				"error", err,
			)
		} else {
			m.mu.Lock()
			if cur, exists := m.plugins[t.id]; exists {
				cur.stats.EventsDispatched++
			}
			m.mu.Unlock()
		}
		cancel()
	}
}

func (m *Manager) appendLog(pluginID, level, source, message string, fields map[string]any) {
	m.mu.RLock()
	mp, ok := m.plugins[pluginID]
	m.mu.RUnlock()
	if !ok || mp.logs == nil {
		return
	}
	mp.logs.Append(LogEntry{
		Timestamp: time.Now().UTC(),
		Level:     level,
		Source:    source,
		Message:   message,
		Fields:    fields,
	})
}

func (m *Manager) recordPluginError(pluginID string) {
	m.mu.Lock()
	if cur, exists := m.plugins[pluginID]; exists {
		cur.stats.ErrorsCount++
	}
	m.mu.Unlock()
}

func (m *Manager) markPluginError(ctx context.Context, pluginID, errMsg string) {
	m.mu.Lock()
	if mp, ok := m.plugins[pluginID]; ok {
		mp.status = StatusError
		mp.lastError = errMsg
		mp.stats.ErrorsCount++
	}
	m.mu.Unlock()
	m.appendLog(pluginID, "error", "lifecycle", errMsg, nil)
	m.persistError(ctx, pluginID, errMsg)
}

func (m *Manager) persistError(ctx context.Context, pluginID, errMsg string) {
	rec, err := m.store.GetPluginRecord(ctx, pluginID)
	if err != nil || rec == nil {
		return
	}
	rec.LastError = errMsg
	rec.UpdatedAt = time.Now().UTC()
	_ = m.store.UpsertPluginRecord(ctx, rec)
}

func (m *Manager) buildViewLocked(mp *managedPlugin) PluginView {
	view := PluginView{
		ID:                   mp.id,
		Name:                 mp.id,
		Dir:                  mp.dir,
		Enabled:              mp.enabled,
		Status:               mp.status,
		LastError:            mp.lastError,
		Capabilities:         []CapabilityMeta{},
		ApprovedCapabilities: append([]string(nil), mp.approvedCapabilities...),
		PendingCapabilities:  []CapabilityMeta{},
		Config:               cloneMap(mp.config),
		Stats:                mp.stats,
	}
	if !mp.updatedAt.IsZero() {
		ts := mp.updatedAt
		view.UpdatedAt = &ts
	}
	if mp.manifest != nil {
		view.Name = mp.manifest.Name
		view.Version = mp.manifest.Version
		view.Description = mp.manifest.Description
		view.Author = mp.manifest.Author
		view.Homepage = mp.manifest.Homepage
		view.Runtime = mp.manifest.Runtime
		view.Capabilities = DescribeCapabilities(mp.manifest.Capabilities)
		pending := computePendingCapabilities(mp.manifest.Capabilities, mp.approvedCapabilities)
		view.PendingCapabilities = DescribeCapabilities(pending)
		view.Extensions = mp.manifest.Extensions
		view.ConfigSchema = mp.manifest.ConfigSchema
	}
	return view
}

func (m *Manager) callTimeout() time.Duration {
	return time.Duration(m.cfg.CallTimeoutSec) * time.Second
}

func computePendingCapabilities(declared, approved []string) []string {
	if len(declared) == 0 {
		return []string{}
	}
	approvedSet := make(map[string]struct{}, len(approved))
	for _, a := range approved {
		approvedSet[a] = struct{}{}
	}
	pending := make([]string, 0)
	for _, c := range declared {
		if _, ok := approvedSet[c]; !ok {
			pending = append(pending, c)
		}
	}
	return pending
}

func hookMatches(hooks []string, topic string) bool {
	for _, h := range hooks {
		if h == topic || h == eventbus.TopicWildcard {
			return true
		}
	}
	return false
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func defaultConfigFromSchema(schema map[string]any) map[string]any {
	out := map[string]any{}
	if schema == nil {
		return out
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		return out
	}
	for k, rawProp := range props {
		if propMap, ok := rawProp.(map[string]any); ok {
			if def, hasDef := propMap["default"]; hasDef {
				out[k] = def
			}
		}
	}
	return out
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
