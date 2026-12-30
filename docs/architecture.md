# MyCloud 系統架構設計文件（V2.0）

## 1. 專案定位與核心設計原則
MyCloud 是一套可自行架設、支援多節點管理、可分配儲存空間的分散式雲端硬碟系統。
- **控制面與資料面分離**：Panel 負責認證、權限、配額、中繼資料、分享與節點調度；Node 負責實際檔案儲存、分片寫入、整檔校驗與串流下載。Panel 絕不經手大型檔案資料流。
- **單一程式碼、三種模式**：支援 `all-in-one`、`panel`、`node` 三種模式，並提供獨立執行檔（`mycloud`、`mycloud-panel`、`mycloud-node`）與跨平台雙向同步客戶端（`mycloud-sync`）。
- **All-in-One 無縫擴充**：單機部署即內建 `LocalNodeClient`，同時開放 `/ws/node/v1` 允許日後直接掛載外部 Node（`RemoteNodeClient`），無須重裝或遷移資料庫。
- **零 CGO 跨平台編譯**：全面採用 `CGO_ENABLED=0` 與 Pure Go SQLite（`modernc.org/sqlite`），支援 Windows AMD64、Linux AMD64、Linux ARM64。

---

## 2. 系統架構圖

```mermaid
flowchart TB
    Browser["瀏覽器 (Vue 3 + Web Worker + IndexedDB)"]
    Clients["桌面端 (Wails v2) / 手機端 (Capacitor) / CLI Sync / WebDAV / S3"]
    CF["Cloudflare Tunnel / HTTPS"]

    subgraph Server["MyCloud Server (All-in-One 或獨立 Panel)"]
        HTTP["統一 HTTP Server (Chi)"]
        Panel["Panel 核心<br/>Auth (TOTP/OIDC/Passkey) / Drives / Files / FTS & Tags / Shares / Admin"]
        Features["治理與進階模組<br/>Features / Invites / Redeem / Mailer / Notifier / RemoteDL+Aria2 / ClamAV / Integrity / Replication"]
        Plugins["Panel 插件系統<br/>EventBus + JSON-RPC 2.0 子行程 + PermissionGuard"]
        Interop["互通協議<br/>WebDAV (/webdav/*) / S3 SigV4 (/s3/*) / WOPI (/wopi/*) / Prometheus (/metrics)"]
        Sched["背景排程器<br/>過期暫存回收 / 依方案垃圾桶清理 / 跨節點遷移 / 備份保險庫"]
        Hub["Node WSS Hub (/ws/node/v1)"]
        PanelDB[("panel.db (SQLite v1~v8)<br/>支援 Repository 抽象切換 PostgreSQL")]
        LocalNode["內建 Node (All-in-One)<br/>Storage Crypto / LocalFS & External S3 / FFmpeg 縮圖"]
        LocalNodeDB[("node.db (SQLite)")]
        LocalStorage[("storage/<br/>objects / uploads / previews / versions / trash")]
    end

    subgraph ExtNode["外部 MyCloud Node (家用 NAS / 異地主機)"]
        RemoteNode["Node 服務"]
        RemoteNodeDB[("node.db (SQLite)")]
        RemoteStorage[("Remote Storage")]
    end

    Browser -->|HTTPS| CF --> HTTP
    Clients -->|Bearer API Key / Basic Auth / SigV4| CF
    HTTP -->|/api/v1/*| Panel
    HTTP -->|/webdav/* & /s3/* & /wopi/*| Interop
    HTTP -->|/node/api/v1/*| LocalNode
    Panel --> Features
    Panel --> Plugins
    Panel --> PanelDB
    Sched --> PanelDB
    Panel -->|LocalNodeClient| LocalNode
    LocalNode --> LocalNodeDB
    LocalNode --> LocalStorage
    Panel -->|RemoteNodeClient| Hub
    RemoteNode -->|主動 WSS 回連| Hub
    RemoteNode -->|storage.pull_object 跨節點串流| LocalNode
    RemoteNode --> RemoteNodeDB
    RemoteNode --> RemoteStorage
```

---

## 3. 路由規劃（All-in-One 共用單一 HTTP Server）

| 路由前綴 | 用途 | 認證方式 |
| :--- | :--- | :--- |
| `/` | Vue 3 前端 SPA（含 `/s/:token`、`/request/:token`、`/register`、`/forgot-password`、`/remote-downloads`） | 公開／登入 |
| `/health` | 基礎健康檢查 | 公開 |
| `/metrics` | Prometheus 監控指標（受管理後台開關與可選 Bearer Token 保護） | 公開／Bearer Token |
| `/api/v1/public/features` | 查詢公開功能開關狀態（註冊、邀請碼、忘記密碼、離線下載等） | 公開 |
| `/api/v1/setup/*` | 初次安裝精靈（僅在無管理員時可用） | 公開（一次性） |
| `/api/v1/auth/*` | 登入、登出、自助註冊、忘記／重設密碼、TOTP 2FA 與備用救援碼、OIDC SSO、Passkey / WebAuthn | Session Cookie + CSRF |
| `/api/v1/branding`, `/api/v1/announcements*` | 站點品牌設定與系統公告檢視／關閉 | 公開／登入 |
| `/api/v1/public/shares/*` | 公開分享資訊、密碼驗證、預覽與下載票券 | 公開／分享密碼 |
| `/api/v1/public/requests/*` | 檔案收集連結資訊與匿名分片上傳建立 | 公開／收集密碼 |
| `/api/v1/drives/*`, `/api/v1/files/*`, `/api/v1/tags`, `/api/v1/uploads/*`, `/api/v1/shares/*`, `/api/v1/remote-downloads/*`, `/api/v1/redeem` | 雲端硬碟、檔案管理、全文檢索（FTS）、標籤、線上編輯、批次打包、分片上傳、離線下載（含批次）、兌換碼、共用成員與分享 | Session Cookie + CSRF 或 `Bearer mc_...` API Key（含 Scope 檢查） |
| `/api/v1/plugins/*` | 插件前端 UI 擴充槽、Sandboxed 預覽器靜態資源、檔案自訂動作與外部 Webhook 閘道 | Session Cookie / API Key（Webhook 公開） |
| `/api/v1/me/*`, `/api/v1/api-keys`, `/api/v1/usage/monthly` | 個人資料、偏好設定、裝置管理、操作紀錄、API Key 管理（Scopes / 到期日）與本月流量 | Session Cookie / API Key（敏感項限 Session） |
| `/api/v1/events` | SSE 即時事件推播（上傳完成、校驗進度、節點上下線） | Session Cookie |
| `/api/v1/admin/*` | 管理員總覽、節點編輯／指標／維護／Drain、使用者與硬碟分配、方案、品牌／公告、功能開關／邀請碼／兌換碼／SMTP、Bit-Rot 巡檢／孤兒 GC、備份保險庫、插件管理、回復原廠 | Admin Role + Session + CSRF |
| `/wopi/files/{id}` | WOPI Office 線上協作介面（受後台 `wopi_enabled` 開關控管） | WOPI Access Token |
| `/node/api/v1/*` | Node 分片上傳、狀態查詢、`202` 完成校驗、Range 下載、ZIP 列表、圖片與 FFmpeg 影片縮圖 | Upload Bearer Token / Signed URL |
| `/ws/node/v1` | 外部 Node 主動回連控制通道（WSS） | Enrollment Token / Node Secret |
| `/webdav/{driveId}/*` | WebDAV 完整讀寫掛載（`OPTIONS`/`PROPFIND`/`GET`/`HEAD`/`PUT`/`MKCOL`/`DELETE`/`MOVE`/`COPY`/`LOCK`/`UNLOCK`） | Basic Auth（密碼為具 `webdav` Scope 之 API Key） |
| `/s3/{bucket}/*` | S3 相容介面（支援 AWS SigV4 與 `Bearer mc_...` API Key） | AWS SigV4 / `Bearer mc_...`（具 `s3` Scope） |

---

## 4. 專案目錄結構

```text
mycloud/
├── cmd/
│   ├── mycloud/          # 統一進入點 (all-in-one | panel | node | -factory-reset -yes)
│   ├── panel/            # 獨立 Panel 執行檔進入點
│   ├── node/             # 獨立 Node 執行檔進入點
│   └── mycloud-sync/     # 跨平台桌面雙向同步客戶端
├── internal/
│   ├── app/              # 三模式組裝、安全關機與徹底回復原廠設定 (FactoryReset)
│   ├── shared/
│   │   ├── config/       # YAML + 環境變數設定載入
│   │   ├── database/     # Pure Go SQLite (WAL / BusyTimeout / Tx / Migrations)
│   │   ├── logging/      # slog 結構化日誌與敏感 Token 查詢參數遮蔽
│   │   ├── pluginrpc/    # Panel <-> Plugin NDJSON JSON-RPC 2.0 協議
│   │   ├── protocol/     # Panel <-> Node WSS 協議、NodeClient 介面、7 項容量模型
│   │   ├── security/     # Argon2id、HMAC-SHA256 傳輸憑證、RFC 6238 TOTP 2FA、SSRF 防護
│   │   └── version/      # 全系統單一版本號來源
│   ├── panel/
│   │   ├── domain/       # 核心模型與 Repository 抽象介面 (FullStore，含 v1~v7 模型)
│   │   ├── repository/
│   │   │   ├── sqlite/   # SQLite 實作 (v1～v8 Migrations、FTS、標籤、公告、插件、兌換碼)
│   │   │   └── postgres/ # PostgreSQL 擴充抽象入口
│   │   ├── auth/         # 認證、Session、CSRF、API Key、2FA 救援碼、OIDC SSO、Passkey/WebAuthn
│   │   ├── features/     # 管理員功能開關與限制策略中心
│   │   ├── mailer/       # 純 Go SMTP / STARTTLS / SMTPS 外寄郵件服務
│   │   ├── notifier/     # 多管道通知中心與配額告警服務
│   │   ├── remotedl/     # 離線下載背景引擎（含批次與 Aria2 整合、SSRF 防護）
│   │   ├── redeem/       # 空間／方案兌換碼服務
│   │   ├── integrity/    # Bit-Rot 完整性巡檢與孤兒物件 GC 排程服務
│   │   ├── replication/  # 跨節點資料複本同步服務
│   │   ├── scanner/      # ClamAV 病毒掃描整合
│   │   ├── wopi/         # WOPI Office 線上協作介面
│   │   ├── eventbus/     # Panel 內部領域事件匯流排
│   │   ├── plugins/      # Panel 插件管理器（ProcessRuntime / PermissionGuard / 同步攔截 / 排程 / 壓縮包安裝 / 日誌緩衝）
│   │   ├── metrics/      # 純 Go Prometheus /metrics 指標收集器
│   │   ├── automation/   # 備份保險庫（熱備份／全量備份／驗證／還原）、Discord Webhook、Cloudflare Auto Tunnel
│   │   ├── events/       # SSE 即時推播 Broker
│   │   ├── interop/      # WebDAV (PUT/MOVE/COPY/LOCK) 與 S3 相容處理器（含 AWS SigV4）
│   │   ├── nodes/        # Node WSS Hub、Local/Remote Client 路由、即時指標與心跳監控
│   │   ├── scheduler/    # 背景排程（過期暫存回收、依方案天數清理垃圾桶、跨節點遷移）
│   │   └── http/         # Chi 路由與 REST Handlers
│   └── node/
│       ├── db/           # Node 獨立 SQLite (node.db) 與分片／指令冪等紀錄
│       ├── storage/      # WriteAt 零雙倍空間暫存、靜態加密 (crypto)、完整性校驗、LocalFS / External S3 後端
│       ├── ratelimit/    # 純 Go Token Bucket 串流限速器與帳號限速
│       ├── preview/      # ZIP 免下載目錄讀取、純 Go JPEG 縮圖與 FFmpeg 影片縮圖快取
│       ├── control/      # 獨立 Node WSS 主動回連（指數退避、心跳、指令執行）
│       └── service/      # Node 傳輸 HTTP API、批次封裝下載與背景整檔 SHA-256 校驗 Worker 池
├── web/                  # Vue 3 + TypeScript + Tailwind CSS v4 + Pinia + Web Worker + IndexedDB + E2EE
├── desktop/              # Windows 原生桌面客戶端（desktop/app: Wails v2 + Go 原生同步引擎 + Vue 3）
├── mobile/               # 跨平台手機 App（Capacitor 6 + Vue 3 + TypeScript + Tailwind v4 + PWA）
├── plugins/              # Panel 插件目錄（含官方範例 example-event-logger）
├── deploy/
│   ├── docker/           # entrypoint.sh（含 cloudflared 啟動與 SIGTERM 安全關機）
│   ├── pterodactyl/      # All-in-One / Panel / Node 三種 Egg JSON
│   └── linux/            # systemd 服務檔
├── tests/                # 端對端整合測試
├── docs/                 # architecture.md、openapi.yaml、plugins.md、mobile.md
├── config.example.yaml          # All-in-One 單機整合設定檔範本
├── config.panel.example.yaml    # 純 Panel 設定檔範本（不含 node 區塊）
├── config.node.example.yaml     # 獨立 Node 極簡啟動設定檔範本
├── Dockerfile
├── docker-compose.yml
└── README.md
```

---

## 5. 關鍵資料安全與可靠性設計
- **控制平面驅動之節點綁定與設定同步（Single Source of Truth）**：
  - 所有節點的業務與資料面設定（名稱、地區、對外網址、容量上限、保留空間、單節點 `transfer_mode`）統一存於 `panel.db`；獨立 Node 本機僅保留控制面連線參數（`panel_url`、`panel_via_cloudflare`、`panel_proxy_url`、`panel_tls_insecure`、`panel_ca_cert`、`panel_extra_headers`）、一次性 `enrollment_token`（30 分鐘 TTL）與實體路徑。
  - 首次綁定成功後，Panel 下發長期 `node_secret`、節點專屬衍生簽章金鑰與完整 `NodeConfigSnapshot` 持久化至 `node.db`；後續重啟採「`node.db` 憑證優先」與 Offline-First 載入，不受殘留舊 Token 影響；後台更新節點設定時透過 WSS `node.sync_config` 即時熱套用（`storage.Manager` 以 `atomic.Int64` 保護並套用本機保留空間底線）。
  - 憑證輪替或停用外部節點時，Panel 立即強制中斷舊 WSS 連線。
- **Per-Node 衍生傳輸簽章金鑰隔離**：Panel 以 `HMAC-SHA256(master_signing_secret, "mycloud:node-signing:" + node_id)` 為每台節點衍生專屬簽章密鑰，單一外部節點 `node.db` 外洩不會影響其他節點，無法跨節點偽造上傳／下載憑證。
- **7 項容量隔離**：`Physical`、`Allocated`、`Used`、`Reserved`、`Trash`、`Version`、`Available`。上傳建立時於單一交易鎖定 `ReservedBytes`，背景排程器定時回收過期上傳與暫存檔。
- **WriteAt 零雙倍空間與 Windows/exFAT 防護**：所有分片直接寫入同一個 `.upload` 暫存檔，並以 per-upload `sync.Mutex` 序列化同檔磁碟寫入，兼顧 4 並行網路傳輸與跨檔案系統（含不支援稀疏檔的 exFAT）資料一致性。
- **背景整檔複驗（避開 Cloudflare 120s 逾時）**：`POST /complete` 立即回傳 `202 Accepted`，背景依序複驗每片 SHA-256 並計算整檔 SHA-256，Node 重啟自動恢復中斷的校驗工作。
- **節點離線安全保護**：永久刪除與垃圾桶自動清理時，若目標 Node 離線或刪除失敗，會中止資料庫刪除，避免產生孤兒物件或誤判檔案消失。
- **徹底回復原廠設定**：支援 CLI `-factory-reset -yes` 與管理員後台 `RESET` 雙重確認，先關閉 SQLite 連線後一併清除 `.db`、`-wal`、`-shm`、`-journal`、`data/`、`backups/` 與 `storage/`，不留殘留。
- **管理員功能開關與 SSRF 防護**：自助註冊、邀請碼、忘記密碼、離線下載與 Prometheus `/metrics` 預設保守關閉，皆由管理員於 `/admin/features` 即時開關與設定上限；離線下載在自訂 `DialContext` 解析 DNS 後即時阻擋內網／本機迴路 IP，並於每次 HTTP Redirect 重新驗證目標主機，杜絕 SSRF 與 DNS Rebinding。
- **帳號與金鑰細粒度防護**：啟用 TOTP 2FA 時核發 8 組一次性備用救援碼（資料庫僅存 SHA-256 雜湊）；API Key 支援 `read / write / sync / webdav / s3` 權限範圍、綁定指定硬碟與自動過期；忘記密碼重設成功後自動撤銷該帳號所有既有 Session。
- **同節點 SHA-256 秒傳去重與方案差異化清理**：上傳建立或離線下載／WebDAV 寫入前，若同節點已有完全一致的 `SHA-256` 與大小物件，直接複用既有 `object_id` 並受引用計數保護；排程器依每位使用者所屬 `Plan.TrashRetentionDays` 差異化清理過期垃圾桶。

## 6. 節點備援與歷史版本

Panel 管理配對、容量和快照清單，備援 Node 保存檔案內容。兩者都要保留。備援目的端不接受一般硬碟配置，業務容量統計排除備援目的端。

| 資料流 | 控制與傳輸 |
| --- | --- |
| 一般備份、效能模式 | Panel 透過節點控制通道下達 protection.vault.v1。目的端持短期授權，使用 HTTPS Range 從來源拉取缺少的 4 MiB 分塊並驗證整檔。 |
| 嚴謹模式 | 新建標準分塊上傳由來源 Node 送到專屬備援，取得分塊及整檔確認。離線降級在建立上傳時判斷。其他入口仍靠排程。 |
| 單檔復原 | Panel 核對快照、原硬碟與擁有者，原主節點以短期授權拉取備援內容，檢查 SHA-256 後新增檔案副本。 |
| 演練 | 目的端驗證最近快照並試寫暫存檔。專屬熱備另外模擬租約、鎖定、交還與永久提升，正式寫入路由保持不變。 |

SQLite 遷移 11 在 Panel 新增 protection、protection_runs、protection_events、protection_objects、protection_snapshots 與容量檢查。Node 遷移 3 保存嚴謹上傳工作所需的鏡像授權網址。這些網址含權杖，不應寫入公開日誌。

節點備援和既有備份中心使用各自的 API。請參閱[節點備援操作](protection.md)與[請求格式](protection-api.md)。
