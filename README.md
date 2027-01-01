# MyCloud v2.0

> [!NOTE]
> **版本與更名公告**：原 **HimCloud v1**（已歸檔於 [`V1`](https://github.com/HimService/HimCloud/tree/V1) 分支）已停止維護，不再提供支援；自 **v2.0** 起，原 **HimCloud** 正式更名為 **MyCloud** 並以全新架構重寫。

**MyCloud**（原 HimCloud v2）是一套可自行架設、支援多節點管理、可自由分配儲存空間與額度的分散式雲端硬碟系統。  
架構借鑑 Pterodactyl 的 Panel + Wings 控制面／資料面分離設計，並針對 **Pterodactyl 容器環境** 與 **Cloudflare Tunnel 免費方案** 進行原生最佳化，同時提供 **Web SPA、Windows 原生桌面端（Wails v2）、跨平台手機 App（Capacitor + Vue 3 / PWA）與 CLI 雙向同步客戶端**。

---

## 核心特色總覽

- **三種執行模式（Windows / Linux / Pterodactyl 皆支援獨立啟動）**：
  - `all-in-one`：單機快速部署（內建本機節點，且日後仍可直接掛載外部 Node）。
  - `panel`：獨立中央管理面板（不經手大檔流量，所有節點設定皆存於 `panel.db`）。
  - `node`：獨立儲存節點（透過 WS/WSS 主動回連 Panel，僅需提供 Panel 端點與一次性綁定密鑰，啟動後自動同步完整設定寫入 `node.db`，支援 Cloudflare、HTTP/SOCKS5 代理、靜態加密、外部 S3/R2 後端與自簽憑證）。
- **大檔分片傳輸與斷點續傳**：
  - Web Worker 分片 SHA-256（HTTPS 原生硬體加速 + 非 HTTPS 純 JS 自動降級），並支援**同節點 SHA-256 秒傳與去重**（免重複傳輸相同檔案）。
  - Node 端單一 `.upload` 暫存檔 `WriteAt()` 零雙倍空間寫入（含 per-upload 寫入鎖相容 Windows / exFAT）。
  - IndexedDB 跨重新整理斷點續傳 + `202 Accepted` 非同步背景分片複驗與整檔 SHA-256 + SSE 即時進度。
  - 短效 Signed URL + HTTP Range (`206 Partial Content`) 零整檔記憶體串流下載與影音預覽，支援 FFmpeg 影片縮圖生成與多檔打包下載。
- **完整雲端硬碟與協作體驗**：
  - 我的硬碟、相簿媒體庫、全文檢索（FTS）與檔案標籤、最近使用、已加星號、傳輸中心、垃圾桶與公開分享頁**全面支援線上預覽**（圖片、影片、音樂、PDF、ZIP 免下載內容列表、純文字／程式碼線上編輯並自動存為新版本）。
  - 支援 **WOPI Office 線上協作**、整個資料夾上傳、E2EE 瀏覽器端 AES-GCM-256 加密上傳、批次刪除、鍵盤快捷鍵（`Ctrl+A`、`F2`、`Delete`、`Space`、`Esc`）。
  - 公開分享連結（密碼、到期日、次數限制、線上預覽、一鍵複製、浮水印保護）、匿名檔案收集連結 (`/request/:token`)、共用硬碟成員權限、空間／方案兌換碼 (`/api/v1/redeem`)。
- **現代化身分驗證與資料防護**：
  - Argon2id 密碼雜湊、TOTP 2FA（含 8 組一次性備用救援碼）、**OIDC 單一登入（SSO）**、**Passkey / WebAuthn 無密碼登入**與已登入裝置管理。
  - 支援 **ClamAV 病毒掃描**、**Bit-Rot 檔案完整性巡檢**、**孤兒物件垃圾回收（Orphan GC）**與跨節點資料複本（Replication）。
- **Pterodactyl 級管理員面板與插件系統**：
  - 編輯已建立節點、即時效能監控指標、節點維護模式、**節點安全排空（Node Drain）**與憑證輪替。
  - 編輯已建立使用者、即時檢視額度並分發指定節點新硬碟、完整儲存方案 CRUD、**品牌自訂（Logo / 名稱）與系統公告管理**。
  - **備份保險庫（Backup Vault）**：Panel 熱備份、全量備份、完整性驗證、自動保留策略與還原。
  - **Panel 插件平台（`/admin/plugins`）**：基於零 CGO 獨立子行程 + NDJSON JSON-RPC 2.0，預設停用並需管理員審閱權限後才啟用；支援事件訂閱、同步攔截鉤子（`before_upload` / `before_share`）、檔案右鍵動作與 Sandboxed Iframe 預覽器、短效唯讀檔案讀取與 FTS5/通知/SSRF 代理 Host API、Cron 排程、外部 Webhook、`.zip` 上傳安裝／卸載、後台即時日誌檢視與官方 Go / Python 零依賴 SDK。
  - **管理員功能開關與限制中心（`/admin/features`）**：即時控管自助註冊與邀請碼、離線下載（含批次與 Aria2 整合、SSRF 內網防護）、SMTP 外寄郵件與忘記密碼、通知與配額告警、同節點秒傳、WebDAV/S3（含 AWS SigV4）與 **Prometheus `/metrics` 監控端點**。
- **多端客戶端生態**：
  - **Windows 原生桌面端（`desktop/app`）**：Wails v2 + Go 原生引擎，支援系統匣背景常駐、多伺服器管理、Windows Credential Manager 安全金鑰、原生雙向同步、Quick Look 預覽與 WebDAV 磁碟掛載。
  - **跨平台手機 App（`mobile/`）**：Capacitor + Vue 3 + TypeScript，支援多伺服器與 2FA 登入、觸控檔案瀏覽與線上預覽、分片 SHA-256 秒傳、手機相簿去重備份（含僅 Wi-Fi 模式）與 PWA / Android / iOS 原生封裝。
  - **CLI 雙向同步（`mycloud-sync`）**：支援 `.mycloudignore` 與 `-watch` 即時監聽。

---

## 節點備援與歷史版本

從「管理後台 → 節點管理 → 節點備援」新增配對。一般備援可多對多，專屬熱備為一對一。使用者可依方案在個人設定復原私人硬碟的歷史副本。預設由原主節點提供流量。單一 Panel 可選擇啟用一組外部熱備的單向自動接管，交還仍限演練。

[接管條件、離線整機還原、Android 背景備份與 Office 設定](docs/local-verification.md)

- [部署、權限、操作與排錯](docs/protection.md)
- [備援 API、狀態與復原範例](docs/protection-api.md)，登入後也可開啟 /docs/api 的「節點備援與歷史版本」
- [OpenAPI 規格](docs/openapi.yaml)

## 快速開始

### 方式 1：Docker Compose 一鍵部署（最推薦，無須本機安裝 Go / Node.js）
```bash
git clone https://github.com/HimService/HimCloud.git mycloud
cd mycloud
docker compose up -d --build
```
等待建置完成後，開啟 `http://localhost:8080` 即可透過初始化安裝精靈建立首位管理員。

---

### 方式 2：從原始碼編譯與啟動（Windows / Linux）

> [!IMPORTANT]
> 本儲存庫僅包含乾淨原廠原始碼，**不包含**預先編譯的執行檔與前端靜態檔（`web/dist`）。  
> 首次從原始碼啟動前，請先確認已安裝 **Go 1.26+** 與 **Node.js 20+（含 pnpm）**，並先建置前端再編譯後端（若直接從 GitHub Releases 下載打包好的發佈版，則可直接略過編譯步驟）。

#### 步驟 1：建置前端（`web/dist`）
```bash
cd web
corepack enable
pnpm install --frozen-lockfile
pnpm run build
cd ..
```

#### 步驟 2：編譯後端（零 CGO）
- **Windows (PowerShell)**：
```powershell
$env:CGO_ENABLED = "0"
go build -o dist/mycloud.exe ./cmd/mycloud
go build -o dist/mycloud-panel.exe ./cmd/panel
go build -o dist/mycloud-node.exe ./cmd/node
go build -o dist/mycloud-sync.exe ./cmd/mycloud-sync
```
- **Linux / macOS**：
```bash
CGO_ENABLED=0 go build -o dist/mycloud ./cmd/mycloud
CGO_ENABLED=0 go build -o dist/mycloud-panel ./cmd/panel
CGO_ENABLED=0 go build -o dist/mycloud-node ./cmd/node
CGO_ENABLED=0 go build -o dist/mycloud-sync ./cmd/mycloud-sync
```

#### 步驟 3A：All-in-One 單機快速啟動
```powershell
# Windows
.\dist\mycloud.exe all-in-one

# Linux / macOS
./dist/mycloud all-in-one
```
開啟 `http://localhost:8080` 即可透過初始化安裝精靈建立首位管理員。

#### 步驟 3B：獨立啟動 Panel 與 Node 並自動綁定（推薦多節點架構）
1. **終端機 1 — 啟動獨立 Panel**：
```powershell
# Windows (PowerShell)
$env:APP_PORT = "8080"
.\dist\mycloud-panel.exe
```
（Linux 請改用 `APP_PORT=8080 ./dist/mycloud-panel`，或複製 `config.panel.example.yaml` 以 `mycloud panel -config config.panel.yaml` 啟動）

2. 開啟 `http://localhost:8080` 完成初始化，前往「管理員面板 → 節點管理 → 新增外部節點」，設定節點名稱、地區、對外網址、資料面傳輸模式與容量上限，系統將彈出**30 分鐘有效的一次性綁定密鑰**，並提供 `node.yaml` / Docker 環境變數一鍵複製。

3. **終端機 2 — 啟動獨立 Node 並主動回連 Panel**（不需重複填寫節點名稱、地區或容量上限）：
```powershell
# Windows (PowerShell)
$env:APP_PORT = "8081"
$env:PANEL_URL = "http://localhost:8080"       # 支援 http:// 或 https://
$env:PANEL_VIA_CLOUDFLARE = "false"            # 若連線至 Panel 經過 Cloudflare 請設為 true
$env:NODE_ENROLLMENT_TOKEN = "<貼上剛剛產生的一次性密鑰>"
$env:NODE_DB_PATH = "data-node1/node.db"
$env:STORAGE_PATH = "storage-node1"
.\dist\mycloud-node.exe
```
（也可複製 [config.node.example.yaml](config.node.example.yaml) 以 `-config config.node.yaml` 啟動；首次綁定成功後，長期憑證、節點專屬衍生簽章金鑰與完整設定會自動寫入 `node.db`。之後重啟即使環境變數中仍殘留舊密鑰，也會自動優先使用 `node.db` 憑證；日後在 Panel 修改節點設定亦會透過 WSS 即時熱推送至 Node。）

---

## 徹底回復原廠設定（Factory Reset）
會徹底清除所有資料庫（含 `-wal` / `-shm` / `-journal`）、備份檔與實體儲存物件，**不留任何殘留**：

- **命令列（三模式皆支援）**：
```powershell
# All-in-One 回復原廠
.\dist\mycloud-windows-amd64.exe all-in-one -factory-reset -yes

# 獨立 Panel 回復原廠
.\dist\mycloud-panel-windows-amd64.exe -factory-reset -yes

# 獨立 Node 回復原廠
.\dist\mycloud-node-windows-amd64.exe -factory-reset -yes
```
- **網頁後台**：登入管理員 →「系統總覽」最下方「危險區域：回復原廠設定」→ 輸入大寫 `RESET` 確認。

---

## 桌面同步、離線下載、WebDAV、S3 與 Prometheus 監控

### 1. API Key 細粒度權限
至「個人設定」建立個人 **API Key** (`mc_...`)，可指定：
- **權限範圍（Scopes）**：`read`、`write`、`sync`、`webdav`、`s3`（全不勾選代表全權，向下相容舊金鑰）。
- **有效天數**：可設定自動到期天數（`0` 為永不過期），並支援綁定特定硬碟 ID。

### 2. 雙向桌面同步程式（`mycloud-sync`）
支援遞迴雙向同步、三向衝突保護、`.mycloudignore` 排除規則（可於同步根目錄建立 `.mycloudignore`，語法類似 `.gitignore`）以及 `-watch` 即時檔案變更監聽模式：
```powershell
# 傳統定期輪詢同步
.\dist\mycloud-sync-windows-amd64.exe -panel http://localhost:8080 -key mc_你的金鑰 -drive <硬碟ID> -dir C:\Users\你\MyCloudSync

# 啟用即時檔案變更監聽模式（防抖動觸發 + 自動讀取 .mycloudignore）
.\dist\mycloud-sync-windows-amd64.exe -panel http://localhost:8080 -key mc_你的金鑰 -drive <硬碟ID> -dir C:\Users\你\MyCloudSync -watch
```

### 3. WebDAV 完整讀寫掛載 & S3 相容介面
- **WebDAV 掛載**：網址 `http://localhost:8080/webdav/<硬碟ID>/`（Basic Auth 密碼填具備 `webdav` 權限的 `mc_...` API Key），支援 `OPTIONS / PROPFIND / GET / HEAD / PUT / MKCOL / DELETE / MOVE / COPY / LOCK / UNLOCK` 與共用硬碟成員權限。
- **S3 相容備份**：`PUT http://localhost:8080/s3/<硬碟ID>/<檔名>`（Header `Authorization: Bearer mc_...`，需具備 `s3` 權限）。

### 4. 管理員功能開關與限制中心（`/admin/features`）
登入管理員後台 →「功能與限制」即可即時控管（無需重啟服務）：
- **自助註冊與邀請碼**：開關自助註冊、強制邀請碼、指定預設方案、自動建立預設硬碟、Email 網域白／黑名單，以及邀請碼簽發／次數上限／到期日／撤銷。
- **離線下載（`/remote-downloads`）**：開關離線下載、單檔大小上限（MiB）、每人同時任務上限、逾時秒數、網域白／黑名單，以及預設啟用的 **SSRF 內網與本機 IP 封鎖**。
- **SMTP 外寄郵件與忘記密碼**：設定 SMTP 主機（STARTTLS / SMTPS）、發送測試郵件，並開關 `/forgot-password` 一次性郵件重設密碼功能。
- **協議與安全開關**：即時切換同節點 SHA-256 秒傳去重、WebDAV 與 S3 全域開關。
- **Prometheus 監控（`GET /metrics`）**：啟用後輸出標準 Prometheus text format（節點在線數、總實體／已用／已分配容量、HTTP 請求與 5xx 計數、秒傳命中數、Goroutine 與記憶體指標），支援設定 `Authorization: Bearer <token>` 保護。

---

## 常見問題（FAQ）

- **忘記 2FA 手機驗證器怎麼辦？**  
  啟用 TOTP 2FA 時系統會產生 **8 組一次性備用救援碼**（亦可於「個人設定」隨時重新產生），於 `/login/2fa` 直接輸入任一組救援碼即可登入並自動消耗該組救援碼。
- **為什麼登入頁看不到「註冊」或「忘記密碼」按鈕？**  
  出於安全預設，自助註冊與忘記密碼預設為關閉；請管理員至 `/admin/features` 開啟對應開關（忘記密碼需同時啟用並設定 SMTP）。
- **離線下載被拒顯示 SSRF 或網域限制？**  
  系統預設封鎖內網 IP（`127.0.0.1`、`10.x`、`192.168.x`、`169.254.x`）與黑名單網域；若為內網自架環境需下載區域網路資源，請管理員於 `/admin/features` 調整「封鎖內網 IP」或網域白名單。

---

## Pterodactyl 與 Docker 部署

### Pterodactyl 面板部署（推薦）
MyCloud 原生相容 Pterodactyl 容器環境並內建 `cloudflared`（無須特權容器或 Docker Socket），匯入 `deploy/pterodactyl/` 內對應的 Egg JSON 即可部署：
- [egg-mycloud.json](deploy/pterodactyl/egg-mycloud.json)：All-in-One 單機整合版（Panel + 本機 Node + Cloudflared）
- [egg-mycloud-panel.json](deploy/pterodactyl/egg-mycloud-panel.json)：獨立 Panel 控制平面
- [egg-mycloud-node.json](deploy/pterodactyl/egg-mycloud-node.json)：獨立儲存節點（主動 WSS 回連 Panel）

完整步驟（映像建置、Egg 匯入、All-in-One 與 Panel+Node 分離設定、Cloudflare Tunnel 整合、環境變數與常見排錯）請參閱：**[Pterodactyl 面板部署教學](docs/pterodactyl.md)**。

### Docker Compose 部署
```bash
docker compose up -d --build
```

---

## 開發、測試與跨平台編譯

### 建置前端（使用 pnpm）
```powershell
cd web
pnpm.cmd install
pnpm.cmd run build
```

### 執行全套自動化測試
```powershell
$env:CGO_ENABLED = "0"
go test -v ./...
```

### 跨平台零 CGO 編譯
```powershell
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"; $env:GOARCH = "amd64"
go build -o dist/mycloud-windows-amd64.exe ./cmd/mycloud
go build -o dist/mycloud-panel-windows-amd64.exe ./cmd/panel
go build -o dist/mycloud-node-windows-amd64.exe ./cmd/node
go build -o dist/mycloud-sync-windows-amd64.exe ./cmd/mycloud-sync

$env:GOOS = "linux"; $env:GOARCH = "amd64"
go build -o dist/mycloud-linux-amd64 ./cmd/mycloud
go build -o dist/mycloud-sync-linux-amd64 ./cmd/mycloud-sync

$env:GOOS = "linux"; $env:GOARCH = "arm64"
go build -o dist/mycloud-linux-arm64 ./cmd/mycloud
```

---

## 相關文件
- Cloudflare 免費隧道強化指南（分段續傳與真實 IP 診斷）：[docs/cloudflare-tunnel.md](docs/cloudflare-tunnel.md)
- Pterodactyl 面板部署教學：[docs/pterodactyl.md](docs/pterodactyl.md)
- 系統架構文件：[docs/architecture.md](docs/architecture.md)
- 對外開發者 Application API 指南：[docs/application-api.md](docs/application-api.md)（網頁版互動文件：`/docs/developer`）
- Panel 插件系統開發與管理指南：[docs/plugins.md](docs/plugins.md)
- 跨平台手機 App 開發與打包指南：[docs/mobile.md](docs/mobile.md)（另見 [mobile/README.md](mobile/README.md)）
- Windows 原生桌面客戶端指南：[desktop/app/README.md](desktop/app/README.md)
- OpenAPI 3.1 API 規格：[docs/openapi.yaml](docs/openapi.yaml)
- 範例設定檔（All-in-One 單機整合）：[config.example.yaml](config.example.yaml)
- 範例設定檔（純 Panel 控制平面）：[config.panel.example.yaml](config.panel.example.yaml)
- 範例設定檔（獨立 Node 極簡啟動）：[config.node.example.yaml](config.node.example.yaml)
