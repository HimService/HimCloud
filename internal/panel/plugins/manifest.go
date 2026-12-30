package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// 支援的插件執行時期類型（預留 wasm 等未來擴充）。
const (
	RuntimeProcess = "process"
)

// 同步攔截鉤子常數。
const (
	SyncHookBeforeUpload = "before_upload"
	SyncHookBeforeShare  = "before_share"
)

// 標準插件權限能力（Capabilities）常數。
const (
	CapKVStorage               = "kv.storage"
	CapFilesMetadataRead       = "files.metadata.read"
	CapFilesContentRead        = "files.content.read"
	CapFilesTagsWrite          = "files.tags.write"
	CapFilesFTSWrite           = "files.fts.write"
	CapNotificationsSend       = "notifications.send"
	CapEventsSubscribeWildcard = "events.subscribe:*"
	CapEventsFileUploaded      = "events.subscribe:file.uploaded"
	CapEventsFileDeleted       = "events.subscribe:file.deleted"
	CapEventsShareCreated      = "events.subscribe:share.created"
	CapEventsShareRevoked      = "events.subscribe:share.revoked"
	CapEventsUserLoggedIn      = "events.subscribe:user.logged_in"
	CapInterceptBeforeUpload   = "hooks.intercept:before_upload"
	CapInterceptBeforeShare    = "hooks.intercept:before_share"
	CapWebhookInbound          = "webhook.inbound"
	CapNetworkOutbound         = "network.outbound"
)

// CapabilityMeta 描述單一權限能力的中文名稱、說明與風險等級，供管理員後台審閱。
type CapabilityMeta struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Risk        string `json:"risk"` // low | medium | high
}

var capabilityCatalog = map[string]CapabilityMeta{
	CapKVStorage: {
		ID:          CapKVStorage,
		Label:       "插件專屬儲存空間 (KV)",
		Description: "允許插件在獨立隔離的鍵值空間中讀寫自身狀態資料，無法存取核心資料表。",
		Risk:        "low",
	},
	CapFilesMetadataRead: {
		ID:          CapFilesMetadataRead,
		Label:       "讀取檔案中繼資料",
		Description: "允許插件透過 Host API 查詢檔案名稱、大小、MIME 類型與所屬硬碟 ID（不含檔案實體內容）。",
		Risk:        "medium",
	},
	CapFilesContentRead: {
		ID:          CapFilesContentRead,
		Label:       "讀取檔案實體內容（短效唯讀票券）",
		Description: "允許插件申請 60 秒短效唯讀下載網址以串流讀取檔案內容（適用於 OCR、防毒、AI 分析等）。",
		Risk:        "high",
	},
	CapFilesTagsWrite: {
		ID:          CapFilesTagsWrite,
		Label:       "寫入檔案標籤",
		Description: "允許插件為檔案新增自訂分類標籤。",
		Risk:        "medium",
	},
	CapFilesFTSWrite: {
		ID:          CapFilesFTSWrite,
		Label:       "寫入全文檢索索引 (FTS5)",
		Description: "允許插件將辨識或萃取的文字內容寫入全站全文檢索索引。",
		Risk:        "medium",
	},
	CapNotificationsSend: {
		ID:          CapNotificationsSend,
		Label:       "發送系統通知",
		Description: "允許插件透過 MyCloud 既有通知管道（SMTP / Telegram / Webhook）發送提醒。",
		Risk:        "medium",
	},
	CapEventsSubscribeWildcard: {
		ID:          CapEventsSubscribeWildcard,
		Label:       "訂閱全部系統事件",
		Description: "允許插件接收所有 Panel 領域事件（檔案上傳、刪除、分享、登入等）。",
		Risk:        "high",
	},
	CapEventsFileUploaded: {
		ID:          CapEventsFileUploaded,
		Label:       "訂閱檔案上傳完成事件",
		Description: "當檔案完成上傳與校驗時，接收事件通知。",
		Risk:        "low",
	},
	CapEventsFileDeleted: {
		ID:          CapEventsFileDeleted,
		Label:       "訂閱檔案刪除事件",
		Description: "當檔案移至垃圾桶或永久刪除時，接收事件通知。",
		Risk:        "low",
	},
	CapEventsShareCreated: {
		ID:          CapEventsShareCreated,
		Label:       "訂閱分享連結建立事件",
		Description: "當使用者建立公開分享連結時，接收事件通知。",
		Risk:        "low",
	},
	CapEventsShareRevoked: {
		ID:          CapEventsShareRevoked,
		Label:       "訂閱分享連結撤銷事件",
		Description: "當使用者撤銷公開分享連結時，接收事件通知。",
		Risk:        "low",
	},
	CapEventsUserLoggedIn: {
		ID:          CapEventsUserLoggedIn,
		Label:       "訂閱使用者登入事件",
		Description: "當使用者成功登入時，接收事件通知。",
		Risk:        "medium",
	},
	CapInterceptBeforeUpload: {
		ID:          CapInterceptBeforeUpload,
		Label:       "上傳前同步攔截檢查",
		Description: "允許插件在檔案上傳建立前進行同步審查並拒絕不合規的檔案。",
		Risk:        "high",
	},
	CapInterceptBeforeShare: {
		ID:          CapInterceptBeforeShare,
		Label:       "分享前同步攔截檢查",
		Description: "允許插件在建立公開分享連結前進行合規審查並拒絕不符合政策的分享。",
		Risk:        "high",
	},
	CapWebhookInbound: {
		ID:          CapWebhookInbound,
		Label:       "接收外部 Webhook 回呼",
		Description: "開放 /api/v1/plugins/{id}/webhook/{hook} 端點接收來自外部服務的 HTTP 回呼。",
		Risk:        "high",
	},
	CapNetworkOutbound: {
		ID:          CapNetworkOutbound,
		Label:       "對外網路請求（受 SSRF 保護）",
		Description: "允許插件透過受 SSRF 內網封鎖保護的代理發起對外 HTTP 請求。",
		Risk:        "high",
	},
}

// DescribeCapabilities 將權限 ID 清單轉換為附帶中文說明與風險等級的清單，供管理員審閱。
func DescribeCapabilities(caps []string) []CapabilityMeta {
	out := make([]CapabilityMeta, 0, len(caps))
	for _, c := range caps {
		if meta, ok := capabilityCatalog[c]; ok {
			out = append(out, meta)
		} else {
			out = append(out, CapabilityMeta{
				ID:          c,
				Label:       c,
				Description: "自訂或未登錄的擴充權限，請謹慎確認插件來源。",
				Risk:        "high",
			})
		}
	}
	return out
}

// FileActionSpec 描述插件宣告的前端檔案自訂動作（支援可選的動態輸入表單 Schema）。
type FileActionSpec struct {
	ID           string         `json:"id"`
	Label        string         `json:"label"`
	Description  string         `json:"description,omitempty"`
	MimePatterns []string       `json:"mime_patterns,omitempty"`
	InputSchema  map[string]any `json:"input_schema,omitempty"`
}

// PreviewerSpec 描述插件提供的 Sandboxed Iframe 第三方檔案預覽器。
type PreviewerSpec struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Entry        string   `json:"entry"` // 插件目錄內相對路徑，例如 ui/preview.html
	MimePatterns []string `json:"mime_patterns,omitempty"`
	Extensions   []string `json:"extensions,omitempty"`
}

// ScheduleSpec 描述插件宣告的定時排程任務（支援 "@every 5m"、"HH:MM" 每日定時）。
type ScheduleSpec struct {
	ID       string `json:"id"`
	Schedule string `json:"schedule"`
	Label    string `json:"label,omitempty"`
}

// ExtensionsSpec 描述插件向 MyCloud 註冊的擴充點清單。
type ExtensionsSpec struct {
	Hooks       []string         `json:"hooks,omitempty"`
	SyncHooks   []string         `json:"sync_hooks,omitempty"`
	FileActions []FileActionSpec `json:"file_actions,omitempty"`
	Previewers  []PreviewerSpec  `json:"previewers,omitempty"`
	Schedules   []ScheduleSpec   `json:"schedules,omitempty"`
	Webhooks    []string         `json:"webhooks,omitempty"`
}

// Manifest 為插件目錄中 plugin.json 的完整宣告格式。
type Manifest struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Version           string            `json:"version"`
	Description       string            `json:"description,omitempty"`
	Author            string            `json:"author,omitempty"`
	Homepage          string            `json:"homepage,omitempty"`
	MinMyCloudVersion string            `json:"min_mycloud_version,omitempty"`
	Runtime           string            `json:"runtime"`
	Entrypoint        map[string]string `json:"entrypoint"`
	Args              []string          `json:"args,omitempty"`
	Capabilities      []string          `json:"capabilities,omitempty"`
	Extensions        ExtensionsSpec    `json:"extensions,omitempty"`
	ConfigSchema      map[string]any    `json:"config_schema,omitempty"`
}

var validPluginIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

// LoadManifest 從插件目錄讀取並嚴格驗證 plugin.json。
func LoadManifest(pluginDir string) (*Manifest, error) {
	manifestPath := filepath.Join(pluginDir, "plugin.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("讀取 plugin.json 失敗: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("解析 plugin.json 失敗: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate 驗證 Manifest 欄位合法性，避免無效 ID、未支援 Runtime 或空名稱。
func (m *Manifest) Validate() error {
	m.ID = strings.TrimSpace(m.ID)
	m.Name = strings.TrimSpace(m.Name)
	m.Version = strings.TrimSpace(m.Version)
	m.Runtime = strings.ToLower(strings.TrimSpace(m.Runtime))
	if m.Runtime == "" {
		m.Runtime = RuntimeProcess
	}

	if !validPluginIDPattern.MatchString(m.ID) {
		return fmt.Errorf("無效的插件 ID %q（僅允許小寫英數字、點、底線與連字號，長度 2~64）", m.ID)
	}
	if m.Name == "" {
		return errors.New("plugin.json 缺少 name 欄位")
	}
	if m.Version == "" {
		return errors.New("plugin.json 缺少 version 欄位")
	}
	if m.Runtime != RuntimeProcess {
		return fmt.Errorf("目前不支援的插件 Runtime: %q（目前支援: %s）", m.Runtime, RuntimeProcess)
	}
	if len(m.Entrypoint) == 0 {
		return errors.New("plugin.json 缺少 entrypoint 設定")
	}

	m.Capabilities = normalizeStringSet(m.Capabilities)
	m.Extensions.Hooks = normalizeStringSet(m.Extensions.Hooks)
	m.Extensions.SyncHooks = normalizeStringSet(m.Extensions.SyncHooks)
	m.Extensions.Webhooks = normalizeStringSet(m.Extensions.Webhooks)
	return nil
}

// ResolveEntrypoint 依據目前作業系統與 CPU 架構解析執行檔絕對路徑，並防範路徑穿越攻擊。
func (m *Manifest) ResolveEntrypoint(pluginDir string) (string, error) {
	candidates := []string{
		runtime.GOOS + "_" + runtime.GOARCH,
		runtime.GOOS,
		"default",
	}
	var rel string
	for _, key := range candidates {
		if v := strings.TrimSpace(m.Entrypoint[key]); v != "" {
			rel = v
			break
		}
	}
	if rel == "" {
		return "", fmt.Errorf("插件 %s 未提供適用於 %s/%s 的 entrypoint", m.ID, runtime.GOOS, runtime.GOARCH)
	}
	return resolveSafeSubpath(pluginDir, rel, fmt.Sprintf("插件 %s entrypoint", m.ID))
}

// resolveSafeSubpath 解析插件目錄內的相對路徑並防範任何 ../ 路徑穿越。
func resolveSafeSubpath(pluginDir, rel, label string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", fmt.Errorf("%s 不可為空", label)
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("%s 不得為絕對路徑: %s", label, rel)
	}
	absDir, err := filepath.Abs(pluginDir)
	if err != nil {
		return "", err
	}
	absTarget, err := filepath.Abs(filepath.Join(absDir, rel))
	if err != nil {
		return "", err
	}
	relCheck, err := filepath.Rel(absDir, absTarget)
	if err != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
		return "", fmt.Errorf("%s 超出插件目錄範圍: %s", label, rel)
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return "", fmt.Errorf("找不到 %s (%s): %w", label, rel, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s 不可為目錄: %s", label, rel)
	}
	return absTarget, nil
}

func normalizeStringSet(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; !ok {
			seen[trimmed] = struct{}{}
			out = append(out, trimmed)
		}
	}
	sort.Strings(out)
	return out
}
