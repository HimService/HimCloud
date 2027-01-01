# Cloudflare 免費隧道強化指南（分段續傳下載、真實 IP 防護與專屬診斷）

本文件說明 MyCloud 針對 **Cloudflare 免費方案隧道（Cloudflare Tunnel Free）** 的兩項核心強化功能：
1. **下載端自動 HTTP Range 分段續傳**（對抗 CF 免費隧道斷線、`520/524` 逾時與短效票券過期）
2. **CF 隧道專屬診斷、真實 IP（`CF-Connecting-IP`）信任代理與 Cloudflare Turnstile 人機驗證**

---

## 1. 下載端自動 HTTP Range 分段續傳

Cloudflare 免費方案對單一 HTTP 請求有 `100 MiB` 體積上限與 `100 秒` 回應逾時限制，且邊緣節點重啟容易造成大型檔案下載中途斷線。

### 核心機制
- **共用 Go 分段下載引擎（`pkg/downloader`）**：同時服務 `mycloud-sync` 雙向同步客戶端與 Windows 原生桌面端（`desktop/app`）。
  - 預設每段 `8 MiB`（`Range: bytes=start-end`），單段逾時 `60 秒`（安全低於 CF `100 秒` 524 紅線）。
  - 寫入 `<目標檔>.mycloudpart` 暫存檔，若中斷或程式重啟自動從既有位元組斷點續傳。
  - 遭遇網路中斷、串流提早 EOF 或 CF 暫時性錯誤碼（`408 / 429 / 500 / 502 / 503 / 504 / 520~526`）自動指數退避重試，且保留斷線前已寫入的位元組進度。
  - 遭遇 `401 / 403`（短效 Signed URL 過期）或連續失敗時，自動向 Panel 重新申請新下載票券並無縫續傳。
  - 下載完成後自動進行 SHA-256 完整性校驗並原子替換目標檔案。
- **Web 瀏覽器端分段續傳（`web/src/utils/resumableDownload.ts`）**：
  - 檔案 `< 8 MiB` 維持瀏覽器原生快速下載。
  - 檔案 `≥ 8 MiB` 自動啟用 `8 MiB` 分段續傳與自動續簽票券，並於右下角下載活動列即時顯示進度與自動重試次數。
  - 超過 `256 MiB` 的大檔於支援的桌面瀏覽器優先使用 File System Access API（`showSaveFilePicker`）零記憶體串流寫入磁碟；不支援時平滑回退瀏覽器原生下載。

---

## 2. CF 隧道專屬診斷與真實 IP 防護

### 2.1 真實 IP 受信任代理（熱套用免重啟）
登入管理員後台 → **功能與限制（`/admin/features/cloudflare`）** → **Cloudflare 免費隧道防護與專屬診斷**（亦可點擊頁內 **「設定說明（Docs）」** 前往 `/docs/cloudflare`）：
- **信任本機 `cloudflared` 迴路（`127.0.0.1 / ::1`）**：當 `cloudflared` 與 MyCloud 執行於同一台主機或 Pterodactyl 容器內（Tunnel Service 指向 `127.0.0.1`）時，勾選即可立即正確還原 `CF-Connecting-IP`，不需再手動填入下方欄位。
- **信任 Cloudflare 官方邊緣 IPv4 / IPv6 網段**：若直接透過 Cloudflare Orange Cloud 代理連回主機公網 IP，可勾選此項（使用 Tunnel 時一般不需勾選）。
- **額外受信任代理 IP / CIDR**：若 `cloudflared` 位於獨立區網主機、Docker 容器或反向代理（如 Nginx / Caddy），可填入對應單機 CIDR（例如 `192.168.0.61/32`）或內網網段（例如 `172.17.0.0/16`），多筆請以逗號或空白分隔（不可使用 `127.0.0.1/::1` 這種斜線合併寫法）。

> [!NOTE]
> 所有由代理標頭提取的 IP 皆會經過嚴格的 `net.ParseIP` 格式驗證；未命中受信任代理清單時，系統一律保守忽略 `CF-Connecting-IP` 與 `X-Forwarded-For`，徹底杜絕 IP 偽造與日誌注入。

### 2.2 Cloudflare Turnstile 人機驗證
於同一設定區塊開啟 **「啟用 Turnstile」** 並填入 Cloudflare Dashboard 取得的 **Site Key（公開金鑰，`0x4AAAAAAA...`）** 與 **Secret Key（伺服器端機密金鑰，已儲存後留空即保留原值）**，可獨立勾選保護範圍：
- **保護自助註冊**（`/register`，開放註冊時強烈建議勾選）
- **保護忘記密碼**（`/forgot-password`，開放重設密碼時強烈建議勾選）
- **保護公開分享密碼頁**（`/s/:token`，建議勾選以防暴力猜密）
- **保護帳密登入（進階）**（`/login`，預設關閉，僅建議在遭遇撞庫攻擊時開啟）

### 2.3 一鍵診斷 API、草稿預覽測試（Dry-Run）與一鍵修復
- **正式環境診斷**：`GET /api/v1/admin/diagnostics/cloudflare`（需管理員 Session）。
- **草稿預覽診斷（Dry-Run）**：`POST /api/v1/admin/diagnostics/cloudflare` 傳入 `{ "cloudflare": { ... } }`，後端會在記憶體中模擬解析真實 IP 與檢查規則，**絕不污染線上設定**，並回傳 `is_draft_preview: true`。
- **前端未儲存防呆與一鍵修復**：
  - 表單有未儲存變更時，按鈕自動切換為 **「預覽診斷（未儲存草稿）」**；結果區上方顯示預覽橫幅與 **「立即儲存並套用」** 按鈕。
  - 當偵測到未受信任來源代理 IP 時，異常卡片會直接顯示 **一鍵修復按鈕**（例如一鍵加入 `192.168.0.61/32` 或勾選本機迴路），點擊後自動更新草稿並重跑預覽診斷。
- 系統自動檢查 7 大項目：
  1. 是否命中 Cloudflare 邊緣流量（`CF-Ray` / `CF-Connecting-IP`）
  2. 真實 IP 是否正確透過受信任代理還原（若未信任將回報 `fail` 並給出修復指引）
  3. HTTPS 公開網址與 `CookieSecure` 安全狀態
  4. 上傳分片大小是否安全低於 CF 免費方案 `100 MiB` 上限（紅線 `≤ 95 MiB`）
  5. Node 端 `Cache-Control: private, no-store` 與 `Accept-Ranges: bytes` 合規狀態
  6. Turnstile 人機驗證設定完整度
  7. 外部儲存節點 HTTPS 混合內容相容性

---

## 3. 常見問題（FAQ）

- **Q：為什麼我在診斷報告中看到「偵測到 Cloudflare 流量，但來源代理未在受信任代理清單內」？**  
  A：代表目前所有請求的來源 IP 都被記錄為 `cloudflared` 或反代主機 IP（如 `127.0.0.1`），若有人輸入錯誤密碼可能導致全站使用者一起觸發限流。請在 `/admin/features` 勾選「信任本機 cloudflared」或將報告中顯示的 `remote_ip` 加入「額外受信任代理」並儲存即可立即生效。
- **Q：大檔透過 CF 免費隧道下載到一半發生 `524` 或短效票券過期怎麼辦？**  
  A：`mycloud-sync`、Windows 桌面端與 Web 端分段下載皆會自動以指數退避重試，並在遇到 `401 / 403` 時自動重新申請下載票券，從原本的位元組位置繼續下載，不需要手動重來。
