# Pterodactyl 面板部署教學

本文件說明如何在 **Pterodactyl Panel + Wings** 環境中部署 **MyCloud v2.0**。  
MyCloud 官方 Docker 映像已針對 Pterodactyl 容器環境原生最佳化：
- 以非 root 的 `container` 使用者執行，無須特權容器或 Docker Socket。
- 內建固定版本 `cloudflared`（Cloudflare Tunnel），支援無公網 IP、免開防火牆埠直接發布 HTTPS 服務。
- 啟動腳本會自動於 `/home/container` 建立標準目錄，升級映像不會覆蓋資料庫與使用者檔案。

---

## 1. 部署架構選擇

MyCloud 提供三份官方 Egg JSON（位於 `deploy/pterodactyl/`），請依需求選擇：

| 模式 | 對應 Egg 檔案 | 適用場景 |
| :--- | :--- | :--- |
| **All-in-One 單機整合**（推薦新手） | `deploy/pterodactyl/egg-mycloud.json` | 單一容器同時包含 Panel、內建儲存節點、SQLite 與 `cloudflared`。日後仍可直接掛載外部 Node 擴充容量，無須重裝。 |
| **獨立 Panel（控制平面）** | `deploy/pterodactyl/egg-mycloud-panel.json` | 僅負責身分驗證、權限、中繼資料、分享與 WSS 節點調度，不經手大檔流量。適合搭配多台外部儲存節點。 |
| **獨立 Node（儲存節點）** | `deploy/pterodactyl/egg-mycloud-node.json` | 僅負責檔案分片寫入、校驗與串流下載。透過 WS/WSS 主動回連 Panel，可部署於任意 Pterodactyl 節點或異地主機。 |

```mermaid
flowchart LR
    User["使用者瀏覽器 / 客戶端"] -->|HTTPS| CF["Cloudflare Tunnel / 反向代理"]
    subgraph Ptero["Pterodactyl Wings"]
        Panel["MyCloud Panel 容器<br/>(egg-mycloud-panel.json)"]
        Node1["MyCloud Node 容器 A<br/>(egg-mycloud-node.json)"]
        Node2["MyCloud Node 容器 B<br/>(egg-mycloud-node.json)"]
    end
    CF --> Panel
    CF --> Node1
    CF --> Node2
    Node1 -.->|主動 WSS 回連 /ws/node/v1| Panel
    Node2 -.->|主動 WSS 回連 /ws/node/v1| Panel
```

---

## 2. 前置準備

### 2.1 確認 Docker 映像檔來源
三份官方 Egg 預設使用的映像檔名稱為：
```text
ghcr.io/himservice/himcloud:latest
```
本儲存庫已內建 GitHub Actions（`.github/workflows/docker-publish.yml`），推送至 `main` 或建立版本 Tag 時會自動建置並發佈支援 `linux/amd64` 與 `linux/arm64` 的映像至 GHCR（請確認倉庫管理員已在 GitHub Packages 將該套件設為 **Public**）。

若您是從原始碼自建或使用私人映像庫，也可自行建置並推送（或於 Wings 主機本機建置）：

```bash
# 在專案根目錄建置映像（支援 linux/amd64 與 linux/arm64）
docker build -t ghcr.io/himservice/himcloud:latest .

# 若需推送至自己的容器倉庫（例如 GHCR 或 Docker Hub）
docker tag ghcr.io/himservice/himcloud:latest ghcr.io/<你的帳號>/mycloud:latest
docker push ghcr.io/<你的帳號>/mycloud:latest
```
> **提示**：若使用自訂映像位址，匯入 Egg 後請至 Pterodactyl 管理後台該 Egg 的 **Docker Images** 欄位修改為您的映像位址；若僅在 Wings 主機本機建置，請確認 Wings 設定允許使用本機映像或將映像推送至 Registry。

### 2.2 準備 Cloudflare Tunnel（推薦，選填）
若希望不開放伺服器對外連接埠、直接透過 Cloudflare 提供免費 HTTPS：
1. 登入 [Cloudflare Zero Trust Dashboard](https://one.dash.cloudflare.com/)。
2. 前往 **Networks → Tunnels → Create a tunnel**，選擇 **Cloudflared** 並命名（例如 `mycloud-panel`）。
3. 複製安裝指令中的 **Tunnel Token**（`eyJhIjoi...` 長字串，請妥善保管）。
4. 在 **Public Hostname** 分頁新增路由：
   - **Subdomain / Domain**：例如 `drive.example.com`
   - **Service Type**：`HTTP`
   - **URL**：`127.0.0.1:8080`（需與容器內的 `APP_PORT` 一致）

---

## 3. 匯入 Pterodactyl Egg

1. 以管理員身分登入 **Pterodactyl Panel**，點擊右上角齒輪進入 **Admin Area**。
2. 左側選單前往 **Nests**，建議新建一個名為 `MyCloud` 的 Nest（或使用既有的自訂 Nest）。
3. 點擊右上角 **Import Egg**：
   - 選擇 `deploy/pterodactyl/` 目錄下對應的 `.json` 檔案（可依需求匯入 `egg-mycloud.json`、`egg-mycloud-panel.json` 或 `egg-mycloud-node.json`）。
   - **Associated Nest** 選擇剛剛建立的 `MyCloud`。
   - 點擊 **Import** 完成匯入。
4. 匯入後可點進該 Egg 確認 **Docker Images** 是否符合您要使用的映像位址。

---

## 4. 方案一：部署 All-in-One 單機整合版

適合單機快速上線，單一容器即可提供完整雲端硬碟服務。

### 步驟 1：建立伺服器
1. 在 Pterodactyl Admin Area 前往 **Servers → Create New**。
2. 填寫基本資訊與指派 **Allocation**（連接埠）。
3. **Resource Management（建議最低配置）**：
   - **Memory**：建議 `512 MiB` 以上（若有開啟 FFmpeg 縮圖或多人同時大檔傳輸，建議 `1024 MiB` 以上）
   - **Disk Space**：依您的儲存需求配置（須大於下方 `STORAGE_LIMIT_GB` + 系統與資料庫保留空間）
   - **CPU Limit**：`100%`（1 vCPU）以上
4. **Nest Configuration**：
   - **Nest**：選擇 `MyCloud`
   - **Egg**：選擇 `MyCloud All-in-One`
   - **Docker Image**：選擇已設定的 MyCloud 映像

### 步驟 2：設定環境變數（Service Variables）

| 變數名稱 | 預設值 | 說明 |
| :--- | :--- | :--- |
| `APP_NAME` | `MyCloud` | 顯示於網頁標題與安裝精靈的站點名稱。 |
| `APP_URL` | `https://drive.example.com` | Panel 對外完整網址（含 `http://` 或 `https://`，**不要**結尾斜線）。若為 `https://`，系統會自動啟用 `COOKIE_SECURE=true`。 |
| `APP_PORT` | `8080` | 服務監聽埠。若採**直連（不用 Tunnel）**，請設為該伺服器的 Primary Allocation Port；若走 **Cloudflare Tunnel**，保持 `8080` 並讓 Tunnel 指向 `127.0.0.1:8080` 即可。 |
| `TRANSFER_MODE` | `cloudflare` | 傳輸模式：`cloudflare`（強制分片且單片上限 64 MiB，相容 Cloudflare 免費版）、`direct`（預設整檔直傳）、`custom`（自由設定）。 |
| `CLOUDFLARE_ENABLED` | `true` | 設為 `true` 時容器會自動背景啟動 `cloudflared`；若使用外部反向代理（如 Nginx / Caddy）請設為 `false`。 |
| `CLOUDFLARE_TUNNEL_TOKEN` | *(留空)* | 貼上從 Cloudflare Zero Trust 取得的 Tunnel Token。 |
| `STORAGE_LIMIT_GB` | `100` | 限制本機內建儲存節點可分配的總容量（GB）。 |
| `UPLOAD_CHUNK_SIZE_MB` | `16` | 上傳分片大小（MB）。Cloudflare 免費方案建議維持 `16`（上限 64）。 |

### 步驟 3：啟動與初始化精靈
1. 點擊 **Create Server**，等待 Pterodactyl 執行安裝腳本（自動建立 `config`、`data`、`storage`、`logs`、`backups`、`tmp` 目錄）。
2. 進入該伺服器的 **Console** 頁面並點擊 **Start**。
3. 當終端機出現 `HTTP 伺服器已開始監聽` 且狀態轉為 **Running**，即代表部署成功。
4. 瀏覽器開啟您設定的 `APP_URL`（或 `http://<主機IP>:<APP_PORT>`），依畫面上的**初次安裝精靈**建立首位管理員帳號即可開始使用。

---

## 5. 方案二：部署 Panel + 獨立 Node（多節點分散式架構）

當您想把控制面板與多台不同主機／硬碟的儲存空間分離管理時，請採用此架構。

### 步驟 1：部署獨立 Panel 容器
1. 在 Pterodactyl 建立新伺服器，選擇 Egg：**`MyCloud Panel`**（`egg-mycloud-panel.json`）。
2. 資源建議：Memory `256–512 MiB`、Disk `5–10 GiB`（僅存 `panel.db`、插件與備份，不存使用者大檔）。
3. 設定變數：
   - `APP_URL`：例如 `https://drive.example.com`
   - `APP_PORT`：預設 `8080`（直連時改為 Allocation Port）
   - `CLOUDFLARE_ENABLED` / `CLOUDFLARE_TUNNEL_TOKEN`：依需求填入
4. 啟動伺服器，開啟 `APP_URL` 完成初始化安裝精靈並登入管理員後台。

### 步驟 2：在 Panel 建立外部節點並取得綁定密鑰
1. 登入 MyCloud 管理員後台 → 前往 **「節點管理」→「新增外部節點」**。
2. 填寫該節點的設定：
   - **節點名稱／地區**：例如 `tw-node-01` / `Taipei`
   - **對外傳輸網址（Public URL）**：使用者瀏覽器上傳／下載檔案時實際連線的 Node 網址（例如 `https://node1.example.com` 或 `http://<Node主機IP>:<Port>`）
   - **資料面傳輸模式與容量上限**：例如 `cloudflare` 與容量上限（GB）
3. 確認建立後，畫面將顯示 **30 分鐘有效的一次性綁定密鑰（`NODE_ENROLLMENT_TOKEN`）**，請立即複製。

### 步驟 3：部署獨立 Node 容器
1. 在 Pterodactyl 建立新伺服器，選擇 Egg：**`MyCloud Node`**（`egg-mycloud-node.json`）。
2. 資源建議：Memory `512 MiB` 以上、Disk 依實際要提供的儲存空間配置。
3. 設定環境變數：

| 變數名稱 | 預設值 | 說明 |
| :--- | :--- | :--- |
| `PANEL_URL` | `https://drive.example.com` | Panel 的完整網址（支援 `http://` 自動轉 `ws`，`https://` 自動轉 `wss`）。 |
| `NODE_ENROLLMENT_TOKEN` | *(留空)* | 貼上步驟 2 取得的一次性綁定密鑰。綁定成功後憑證與完整設定會寫入 `data/node.db`，日後重啟無須再填或清除此變數。 |
| `PANEL_VIA_CLOUDFLARE` | `false` | **重要**：若 Panel 掛在 Cloudflare（含 Tunnel 或 Proxy 橘雲）後方，請務必設為 `true`，系統會自動縮短 WSS 心跳間隔至 20 秒，避免觸發 Cloudflare 100 秒閒置斷線。 |
| `PANEL_PROXY_URL` | *(留空)* | 選填。若 Node 位於受限內網需經由 HTTP/SOCKS5 代理連線至 Panel（例如 `http://127.0.0.1:7890`）。 |
| `PANEL_TLS_INSECURE` | `false` | 選填。僅於內網使用自簽 TLS 憑證時設為 `true`。 |
| `STORAGE_RESERVED_GB` | `5` | 本機磁碟安全保留空間下限（GB），實際保留值取 `max(Panel 設定, 本機設定)`。 |
| `CLOUDFLARE_ENABLED` | `false` | 若此 Node 亦透過專屬 Cloudflare Tunnel 對外提供資料面傳輸，請設為 `true`。 |
| `CLOUDFLARE_TUNNEL_TOKEN` | *(留空)* | 此 Node 專用的 Cloudflare Tunnel Token（請於 Zero Trust 將 Public Hostname 指向 `http://127.0.0.1:8080`）。 |

> **直連模式連接埠提醒**：`egg-mycloud-node.json` 預設監聽 `8080` 埠（適合搭配 Cloudflare Tunnel）。若此 Node 不走 Tunnel 而要直接透過 Pterodactyl 分配的連接埠對外服務，請在 Pterodactyl 伺服器 **Startup** 頁面將啟動指令改為 `APP_PORT={{SERVER_PORT}} /usr/local/bin/mycloud node`（或在 Egg 新增 `APP_PORT` 變數並設為 Primary Allocation Port）。

4. 啟動 Node 伺服器，於 Console 確認出現連線成功與 `HTTP 伺服器已開始監聽`。回到 Panel 的「節點管理」頁面，即可看到該節點狀態變為 **在線（Online）**。

---

## 6. 容器目錄結構與資料持久化

`deploy/docker/entrypoint.sh` 啟動時會自動確保 `/home/container` 下具備以下結構（與 Pterodactyl 檔案管理器對應）：

```text
/home/container/
├── config/          # 選用的自訂 YAML 設定檔
├── data/
│   ├── panel.db     # Panel SQLite 資料庫（All-in-One / Panel 模式）
│   └── node.db      # Node 憑證、同步快照與物件索引（All-in-One / Node 模式）
├── storage/
│   ├── objects/     # 實體儲存物件
│   ├── uploads/     # 上傳中 .upload 暫存檔
│   ├── previews/    # 圖片／FFmpeg 影片縮圖快取
│   ├── versions/    # 檔案歷史版本
│   └── trash/       # 垃圾桶物件
├── logs/            # 執行日誌
├── backups/         # 備份保險庫（Backup Vault）輸出目錄
└── tmp/             # 暫存目錄
```

---

## 7. 日常維運：升級、備份與回復原廠

### 7.1 升級 MyCloud 版本
1. 若使用自建映像，重新建置並推送新版映像至 Registry。
2. 在 Pterodactyl 伺服器點擊 **Stop**，然後直接點擊 **Start**（Wings 會依設定拉取最新映像並啟動，`/home/container` 下的資料庫與檔案完全保留）。
3. 啟動後 SQLite Schema 會自動執行向下相容的 Migration。

### 7.2 備份建議
- **Panel 備份**：建議使用 MyCloud 管理員後台內建的「備份保險庫（Backup Vault）」進行 SQLite 熱備份，避免在服務運行中直接複製 `.db` 導致 WAL 未刷寫。
- **跨節點備援**：如需為節點配置熱備援或歷史版本還原，請參閱 [docs/protection.md](protection.md)。

### 7.3 徹底回復原廠設定（Factory Reset）
- **方法 A（網頁後台）**：登入管理員 →「系統總覽」最下方「危險區域：回復原廠設定」→ 輸入 `RESET` 確認。
- **方法 B（Startup 一次性執行）**：若無法登入網頁，可暫時將 Pterodactyl 該伺服器的 Startup Command 改為以下指令啟動一次，清除完畢後再改回原啟動指令：
  - All-in-One：`/usr/local/bin/mycloud all-in-one -factory-reset -yes`
  - Panel：`/usr/local/bin/mycloud panel -factory-reset -yes`
  - Node：`/usr/local/bin/mycloud node -factory-reset -yes`

---

## 8. 常見問題與排錯（FAQ）

### Q1：建立伺服器後拉取映像失敗（`pull access denied` 或 `manifest unknown`）
- 官方 Egg 預設映像為 `ghcr.io/himservice/himcloud:latest`。請先確認 GitHub Actions 的 **Build and Publish Docker Image** 已執行成功，且該 GHCR 套件在 GitHub Package Settings 中已設為 **Public**；若部署自訂分支，請依「2.1 確認 Docker 映像檔來源」自行建置並在 Egg 的 **Docker Images** 更新為您的映像名稱。

### Q2：服務已能正常存取，但 Pterodactyl 介面一直停留在黃色「Starting」狀態
- Pterodactyl 依據 Egg 設定的 Startup Done 訊息判斷是否啟動完成，預設值為 `HTTP 伺服器已開始監聽`。請檢查 Console 日誌是否為繁體中文輸出，以及 Egg 設定中的 `config.startup` 是否被意外清空。

### Q3：Cloudflare Tunnel 啟動後存取顯示 `502 Bad Gateway`
- 請檢查 Cloudflare Zero Trust 的 Public Hostname 指向的 Service URL 是否為 `http://127.0.0.1:<APP_PORT>`（預設 `http://127.0.0.1:8080`）。
- 確認容器內 `CLOUDFLARE_ENABLED=true` 且 `CLOUDFLARE_TUNNEL_TOKEN` 沒有多餘空格或換行。

### Q4：獨立 Node 連線 Panel 正常，但每過 1～2 分鐘就斷線重連
- 當 Panel 位於 Cloudflare 後方時，Cloudflare 會在約 100 秒無流量時切斷 WebSocket。請將 Node 的 `PANEL_VIA_CLOUDFLARE` 設為 `true` 並重啟 Node。

### Q5：上傳大檔時出現 `413 Payload Too Large` 或逾時
- Cloudflare 免費方案限制單一 HTTP 請求上限為 100 MB。請確認 `TRANSFER_MODE` 設為 `cloudflare` 且 `UPLOAD_CHUNK_SIZE_MB` 設為 `16`（勿超過 `64`）。

### Q6：登入後重新整理立刻被登出
- 當 `APP_URL` 以 `https://` 開頭時，MyCloud 會自動啟用 `COOKIE_SECURE=true`。若您實際上是用純 `http://IP:PORT` 開啟網頁，瀏覽器會拒收 Secure Cookie。請改用 HTTPS 存取，或在純內網測試環境額外設定環境變數 `COOKIE_SECURE=false`。

### Q7：Node 更換主機或需要重新綁定新的 Panel 怎麼辦？
- 至 Panel 重新建立或輪替綁定密鑰，在 Node 環境變數填入新的 `NODE_ENROLLMENT_TOKEN`，並新增環境變數 `NODE_RE_ENROLL=true` 啟動一次即可覆寫 `node.db` 內的舊憑證（綁定完成後建議將 `NODE_RE_ENROLL` 改回 `false`）。
