# MyCloud Panel 插件系統指南

MyCloud Panel 插件系統採用**獨立子行程 + NDJSON JSON-RPC 2.0（over stdio）**設計，具備以下特性：

- **零 CGO & 跨平台**：原生支援 Windows / Linux (amd64 / arm64) 與 Docker / Pterodactyl 容器。
- **行程隔離與熔斷**：插件異常崩潰不會拖垮 MyCloud 主程式；連續崩潰達上限（預設 5 次）自動熔斷。
- **預設停用與最小權限原則**：無論手動放入 `plugins/` 或從後台上傳 `.zip` 安裝包，新插件一律預設為**停用**，必須由管理員在 `/admin/plugins` 審閱權限並明確核准後才會啟動。
- **多語言官方 SDK**：內建零依賴 **Go SDK**（`pkg/pluginsdk`）與 **Python SDK**（`sdk/python/mycloud_plugin.py`）。

---

## 1. 設定方式（YAML / 環境變數）

```yaml
plugins:
  enabled: true
  dir: "plugins"        # 插件掃描根目錄
  call_timeout_sec: 15  # 單次 RPC 呼叫逾時秒數
  max_restarts: 5       # 5 分鐘內連續崩潰熔斷上限
```

環境變數覆寫：`PLUGINS_ENABLED`、`PLUGINS_DIR`、`PLUGINS_CALL_TIMEOUT_SEC`、`PLUGINS_MAX_RESTARTS`。

---

## 2. 管理員操作指南（`/admin/plugins`）

1. **安裝插件**：點擊右上角「**上傳安裝 (.zip)**」（支援 `.zip` / `.mcplugin`，內建 Zip Slip 防護與 50 MiB 上限），或將插件資料夾放入 `plugins/` 後點擊「**重新掃描插件目錄**」。
2. **審閱權限並啟用**：點擊「**審閱權限並啟用**」，檢視每項權限與風險分級（低／中／高），勾選確認後啟動。
3. **設定熱更新**：點擊「**設定**」編輯表單（依 `config_schema` 動態渲染），儲存後透過 `plugin.config_update` 即時生效。
4. **即時日誌與健康探測**：點擊「**日誌**」檢視該插件最近 200 筆結構化日誌（支援每 3 秒自動刷新）；點擊「**探測**」驗證 RPC 延遲。
5. **徹底卸載**：點擊垃圾桶按鈕即可停用行程、移除插件目錄並清空專屬 `plugin_kv` 資料。

---

## 3. `plugin.json` 完整能力宣告

```json
{
  "id": "com.example.smart-ocr",
  "name": "智慧 OCR 與合規插件",
  "version": "1.0.0",
  "runtime": "process",
  "entrypoint": {
    "windows_amd64": "bin/plugin-windows-amd64.exe",
    "linux_amd64": "bin/plugin-linux-amd64",
    "linux_arm64": "bin/plugin-linux-arm64"
  },
  "capabilities": [
    "events.subscribe:file.uploaded",
    "hooks.intercept:before_upload",
    "files.content.read",
    "files.fts.write",
    "files.tags.write",
    "notifications.send",
    "webhook.inbound",
    "network.outbound",
    "kv.storage"
  ],
  "extensions": {
    "hooks": ["file.uploaded"],
    "sync_hooks": ["before_upload"],
    "file_actions": [
      { "id": "ocr", "label": "重新執行 OCR", "mime_patterns": ["image/*", "application/pdf"] }
    ],
    "previewers": [
      { "id": "cad", "label": "CAD 預覽器", "entry": "ui/preview.html", "extensions": [".stl", ".glb"] }
    ],
    "schedules": [
      { "id": "daily_digest", "schedule": "09:00", "label": "每日摘要" },
      { "id": "health_sync", "schedule": "@every 15m", "label": "定期同步" }
    ],
    "webhooks": ["callback"]
  }
}
```

### 權限能力一覽（`capabilities`）

| 權限 ID | 說明 | 風險 |
| :--- | :--- | :---: |
| `kv.storage` | 讀寫插件隔離 KV（`plugin_kv`） | 低 |
| `files.metadata.read` | 透過 `host.file.get_metadata` 查詢檔案中繼資料 | 中 |
| `files.content.read` | 透過 `host.file.get_download_url` 取得 60 秒短效唯讀 Node 下載網址 | 高 |
| `files.tags.write` | 透過 `host.file.add_tag` 為檔案新增標籤 | 中 |
| `files.fts.write` | 透過 `host.file.index_text` 寫入全站 FTS5 全文檢索索引 | 中 |
| `notifications.send` | 透過 `host.notify` 發送 SMTP / Telegram / Webhook 通知 | 中 |
| `events.subscribe:<topic>` | 訂閱指定領域事件（`file.uploaded`、`file.deleted`、`share.created`、`share.revoked`、`user.logged_in` 或 `*`） | 低~高 |
| `hooks.intercept:before_upload` | 上傳前同步審查（強制 2 秒逾時 Fail-Open，拒絕時回傳 403） | 高 |
| `hooks.intercept:before_share` | 建立分享前同步合規審查 | 高 |
| `webhook.inbound` | 開放 `/api/v1/plugins/{id}/webhook/{hook}` 接收外部回呼 | 高 |
| `network.outbound` | 透過受 SSRF 防護的 `host.http.fetch` 發起外部 HTTP 請求 | 高 |

---

## 4. 使用官方 SDK 快速開發

### Go SDK（`pkg/pluginsdk`）
```go
package main

import (
	"strings"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/pkg/pluginsdk"
)

func main() {
	app := pluginsdk.New("1.0.0")

	// 上傳前同步攔截：禁止上傳 .exe
	app.OnIntercept("before_upload", func(req pluginrpc.InterceptParams) (pluginrpc.InterceptResult, error) {
		name, _ := req.Payload["file_name"].(string)
		if strings.HasSuffix(strings.ToLower(name), ".exe") {
			return pluginrpc.InterceptResult{Allow: false, Reason: "系統政策禁止上傳 .exe 檔案"}, nil
		}
		return pluginrpc.InterceptResult{Allow: true}, nil
	})

	_ = app.Run()
}
```

### Python SDK（`sdk/python/mycloud_plugin.py`）
```python
from mycloud_plugin import MyCloudPlugin

app = MyCloudPlugin(version="1.0.0")

@app.on_event
def handle_event(ev):
    if ev["topic"] == "file.uploaded":
        file_id = ev["resource_id"]
        dl = app.file_get_download_url(file_id)  # 60 秒短效唯讀網址
        app.log("info", f"準備分析檔案 {file_id}", {"expires_in": dl["expires_in"]})

app.run()
```

---

## 5. 前端 UI 擴充槽整合說明

- **檔案右鍵選單動作（`file_actions`）**：硬碟瀏覽頁自動載入 `/api/v1/plugins/ui-manifest`，凡符合檔案 MIME 的已啟用插件動作會自動顯示於檔案右鍵選單中。
- **Sandboxed Iframe 預覽器（`previewers`）**：當檔案格式不屬於內建預覽類型時，`FilePreviewModal` 會自動匹配已啟用插件的預覽器，以 `<iframe sandbox="allow-scripts">` 載入 `/api/v1/plugins/{id}/assets/<entry>`，並透過 `postMessage({ type: "mycloud:preview", file, url })` 傳遞唯讀預覽網址。
