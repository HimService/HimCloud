// API 文件設定與互動式範例產生模組（資料驅動設計，方便未來擴充端點與語言範例）

export type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'PROPFIND' | 'MKCOL' | 'HEAD'

export interface ApiDocsContext {
  /** Panel 伺服器基礎網址，例如 http://127.0.0.1:8080 */
  origin: string
  /** 目標硬碟 ID，未選擇時自動回退為佔位符 */
  driveId: string
  /** 使用者輸入的 API Key，未輸入時自動回退為範例金鑰 */
  apiKey: string
  /** 當前登入帳號名稱（供 WebDAV Basic Auth 範例顯示） */
  username: string
}

export interface CodeTab {
  id: string
  label: string
  language: string
  code: string
}

export interface EndpointParam {
  name: string
  location: 'path' | 'query' | 'header' | 'body'
  required: boolean
  description: string
}

export interface ApiEndpointDoc {
  id: string
  method: HttpMethod
  path: string
  title: string
  summary: string
  authNote: string
  params?: EndpointParam[]
  requestExample?: string
  responseExample?: string
  snippets: CodeTab[]
}

export interface ApiDocSectionMeta {
  id: string
  title: string
  subtitle: string
}

export interface ApiErrorCodeDoc {
  status: number
  title: string
  cause: string
  solution: string
}

export interface ApiFaqItem {
  question: string
  answer: string
}

export const DEFAULT_ORIGIN_PLACEHOLDER = 'http://127.0.0.1:8080'
export const DEFAULT_DRIVE_ID_PLACEHOLDER = '{硬碟ID}'
export const DEFAULT_API_KEY_PLACEHOLDER = 'mc_your_api_key_here'
export const DEFAULT_USERNAME_PLACEHOLDER = 'your_username'

/** 導覽目錄章節定義 */
export const API_DOC_SECTIONS: ApiDocSectionMeta[] = [
  { id: 'quickstart', title: '快速開始與認證', subtitle: 'API Key 格式、請求標頭與安全須知' },
  { id: 'rest-files', title: 'REST API：硬碟與檔案', subtitle: '查詢硬碟、列出檔案、建立資料夾與管理' },
  { id: 'rest-transfer', title: 'REST API：上傳與下載', subtitle: '分片上傳三步驟、下載憑證與 ZIP 打包' },
  { id: 'webdav', title: 'WebDAV 掛載指南', subtitle: '檔案總管、Finder 與 rclone 整合' },
  { id: 's3', title: 'S3 相容介面', subtitle: '備份腳本與 Pterodactyl 物件存取' },
  { id: 'sync-cli', title: '桌面同步工具', subtitle: 'mycloud-sync 跨平台雙向同步 CLI' },
  { id: 'protection', title: '節點備援與歷史版本', subtitle: '登入驗證、快照、演練及私人檔案復原' },
  { id: 'errors-faq', title: '錯誤碼與 FAQ', subtitle: '常見 HTTP 狀態碼排錯與安全建議' },
]

/**
 * 正規化文件情境參數，避免空白、尾端斜線或缺少值導致範例指令格式錯誤。
 */
export function normalizeDocsContext(raw: Partial<ApiDocsContext>): ApiDocsContext {
  const origin = (raw.origin || '').trim().replace(/\/+$/, '') || DEFAULT_ORIGIN_PLACEHOLDER
  const driveId = (raw.driveId || '').trim() || DEFAULT_DRIVE_ID_PLACEHOLDER
  const apiKey = (raw.apiKey || '').trim() || DEFAULT_API_KEY_PLACEHOLDER
  const username = (raw.username || '').trim() || DEFAULT_USERNAME_PLACEHOLDER
  return { origin, driveId, apiKey, username }
}

/** 產生「快速開始」認證範例 */
export function buildQuickStartSnippets(rawCtx: Partial<ApiDocsContext>): CodeTab[] {
  const ctx = normalizeDocsContext(rawCtx)
  return [
    {
      id: 'curl',
      label: 'cURL',
      language: 'bash',
      code: `curl -X GET "${ctx.origin}/api/v1/me" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
    },
    {
      id: 'powershell',
      label: 'PowerShell',
      language: 'powershell',
      code: `$headers = @{ Authorization = "Bearer ${ctx.apiKey}" }
Invoke-RestMethod -Uri "${ctx.origin}/api/v1/me" -Headers $headers`,
    },
    {
      id: 'python',
      label: 'Python',
      language: 'python',
      code: `import requests

resp = requests.get(
    "${ctx.origin}/api/v1/me",
    headers={"Authorization": "Bearer ${ctx.apiKey}"},
    timeout=30,
)
resp.raise_for_status()
print(resp.json())`,
    },
    {
      id: 'javascript',
      label: 'JavaScript',
      language: 'javascript',
      code: `const res = await fetch("${ctx.origin}/api/v1/me", {
  headers: {
    Authorization: "Bearer ${ctx.apiKey}",
  },
});
if (!res.ok) throw new Error(\`HTTP \${res.status}\`);
const data = await res.json();
console.log(data);`,
    },
  ]
}

/** 產生「REST API：硬碟與檔案」端點文件 */
export function buildRestFileEndpoints(rawCtx: Partial<ApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeDocsContext(rawCtx)
  return [
    {
      id: 'list-drives',
      method: 'GET',
      path: '/api/v1/drives',
      title: '取得個人硬碟清單',
      summary: '查詢目前帳號擁有的所有雲端硬碟，可從回傳結果取得硬碟 ID（id）供後續檔案操作使用。',
      authNote: 'Authorization: Bearer mc_...',
      responseExample: `{
  "drives": [
    {
      "id": "${ctx.driveId}",
      "name": "我的硬碟",
      "quota_bytes": 107374182400,
      "used_bytes": 2147483648
    }
  ]
}`,
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `curl -X GET "${ctx.origin}/api/v1/drives" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
        },
        {
          id: 'python',
          label: 'Python',
          language: 'python',
          code: `import requests

res = requests.get(
    "${ctx.origin}/api/v1/drives",
    headers={"Authorization": "Bearer ${ctx.apiKey}"},
)
for drive in res.json().get("drives", []):
    print(drive["id"], drive["name"])`,
        },
      ],
    },
    {
      id: 'list-files',
      method: 'GET',
      path: '/api/v1/drives/{id}/files',
      title: '列出資料夾檔案清單',
      summary: '取得指定硬碟根目錄或特定子資料夾內的檔案與資料夾清單。',
      authNote: 'Authorization: Bearer mc_...',
      params: [
        { name: 'id', location: 'path', required: true, description: '目標硬碟 ID' },
        { name: 'parent_id', location: 'query', required: false, description: '父資料夾 ID（留空代表硬碟根目錄）' },
      ],
      responseExample: `{
  "files": [
    {
      "id": "file-uuid-001",
      "name": "backup-2026.tar.gz",
      "is_dir": false,
      "size_bytes": 10485760,
      "sha256": "e3b0c44298fc1c149afbf4c8996fb924..."
    }
  ]
}`,
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `curl -X GET "${ctx.origin}/api/v1/drives/${ctx.driveId}/files" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
        },
        {
          id: 'powershell',
          label: 'PowerShell',
          language: 'powershell',
          code: `Invoke-RestMethod -Uri "${ctx.origin}/api/v1/drives/${ctx.driveId}/files" \`
  -Headers @{ Authorization = "Bearer ${ctx.apiKey}" }`,
        },
      ],
    },
    {
      id: 'create-folder',
      method: 'POST',
      path: '/api/v1/folders',
      title: '建立新資料夾',
      summary: '在指定硬碟的根目錄或子資料夾下建立新資料夾。',
      authNote: 'Authorization: Bearer mc_...（免 CSRF）',
      params: [
        { name: 'drive_id', location: 'body', required: true, description: '目標硬碟 ID' },
        { name: 'parent_id', location: 'body', required: false, description: '父資料夾 ID（根目錄可傳空字串）' },
        { name: 'name', location: 'body', required: true, description: '新資料夾名稱' },
      ],
      requestExample: `{
  "drive_id": "${ctx.driveId}",
  "parent_id": "",
  "name": "每日備份"
}`,
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `curl -X POST "${ctx.origin}/api/v1/folders" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"drive_id":"${ctx.driveId}","parent_id":"","name":"每日備份"}'`,
        },
        {
          id: 'python',
          label: 'Python',
          language: 'python',
          code: `import requests

res = requests.post(
    "${ctx.origin}/api/v1/folders",
    headers={"Authorization": "Bearer ${ctx.apiKey}"},
    json={"drive_id": "${ctx.driveId}", "parent_id": "", "name": "每日備份"},
)
print(res.status_code, res.json())`,
        },
      ],
    },
    {
      id: 'search-files',
      method: 'GET',
      path: '/api/v1/files/search',
      title: '關鍵字搜尋檔案',
      summary: '依檔名關鍵字搜尋目前帳號有權存取的檔案。',
      authNote: 'Authorization: Bearer mc_...',
      params: [
        { name: 'q', location: 'query', required: true, description: '搜尋關鍵字' },
      ],
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `curl -G "${ctx.origin}/api/v1/files/search" \\
  --data-urlencode "q=backup" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
        },
      ],
    },
    {
      id: 'delete-file',
      method: 'DELETE',
      path: '/api/v1/files/{id}',
      title: '刪除檔案（移至垃圾桶或永久刪除）',
      summary: '預設將檔案移至垃圾桶；加上查詢參數 ?permanent=true 則會立即永久刪除實體物件並釋放空間。',
      authNote: 'Authorization: Bearer mc_...',
      params: [
        { name: 'id', location: 'path', required: true, description: '檔案或資料夾 ID' },
        { name: 'permanent', location: 'query', required: false, description: '設為 true 時永久刪除（預設 false）' },
      ],
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `# 移至垃圾桶
curl -X DELETE "${ctx.origin}/api/v1/files/{檔案ID}" \\
  -H "Authorization: Bearer ${ctx.apiKey}"

# 永久刪除
curl -X DELETE "${ctx.origin}/api/v1/files/{檔案ID}?permanent=true" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
        },
      ],
    },
  ]
}

/** 產生「REST API：分片上傳與下載」端點文件 */
export function buildRestTransferEndpoints(rawCtx: Partial<ApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeDocsContext(rawCtx)
  return [
    {
      id: 'chunked-upload',
      method: 'POST',
      path: '/api/v1/uploads',
      title: '分片上傳完整流程（支援大檔與斷點續傳）',
      summary: '步驟 1：向 Panel 建立上傳工作取得 upload_token 與 node_base_url；步驟 2：逐片 PUT 分片並帶入 X-Chunk-SHA256 校驗；步驟 3：呼叫 /complete 觸發背景校驗與合併。',
      authNote: '步驟 1 使用 API Key；步驟 2、3 使用回傳的短效 upload_token（5 分鐘，可用 /refresh-token 續簽）',
      params: [
        { name: 'drive_id', location: 'body', required: true, description: '目標硬碟 ID' },
        { name: 'parent_id', location: 'body', required: false, description: '目標資料夾 ID（留空為根目錄）' },
        { name: 'file_name', location: 'body', required: true, description: '檔案名稱' },
        { name: 'mime_type', location: 'body', required: false, description: 'MIME 類型，例如 application/octet-stream' },
        { name: 'total_bytes', location: 'body', required: true, description: '檔案總位元組數' },
        { name: 'chunk_size', location: 'body', required: false, description: '分片大小（位元組），建議 16777216（16 MiB）' },
      ],
      responseExample: `{
  "upload": {
    "id": "up-uuid-001",
    "chunk_size": 16777216,
    "total_chunks": 2
  },
  "node_base_url": "/node/api/v1",
  "upload_token": "eyJhbGciOi..."
}`,
      snippets: [
        {
          id: 'python',
          label: 'Python 完整範例',
          language: 'python',
          code: `import hashlib
import os
import requests

PANEL_URL = "${ctx.origin}"
API_KEY = "${ctx.apiKey}"
DRIVE_ID = "${ctx.driveId}"
FILE_PATH = "backup.tar.gz"
CHUNK_SIZE = 16 * 1024 * 1024  # 16 MiB

total_bytes = os.path.getsize(FILE_PATH)
file_name = os.path.basename(FILE_PATH)

# 1. 建立上傳工作
init_res = requests.post(
    f"{PANEL_URL}/api/v1/uploads",
    headers={"Authorization": f"Bearer {API_KEY}"},
    json={
        "drive_id": DRIVE_ID,
        "file_name": file_name,
        "mime_type": "application/octet-stream",
        "total_bytes": total_bytes,
        "chunk_size": CHUNK_SIZE,
    },
)
init_res.raise_for_status()
info = init_res.json()
upload_id = info["upload"]["id"]
chunk_size = info["upload"]["chunk_size"]
upload_token = info["upload_token"]
node_base = info["node_base_url"]
if node_base.startswith("/"):
    node_base = PANEL_URL + node_base

# 2. 逐片上傳分片並附加 SHA-256 校驗
with open(FILE_PATH, "rb") as f:
    index = 0
    while True:
        chunk = f.read(chunk_size)
        if not chunk:
            break
        chunk_sha = hashlib.sha256(chunk).hexdigest()
        put_res = requests.put(
            f"{node_base}/uploads/{upload_id}/chunks/{index}",
            headers={
                "Authorization": f"Bearer {upload_token}",
                "X-Chunk-SHA256": chunk_sha,
            },
            data=chunk,
        )
        put_res.raise_for_status()
        index += 1

# 3. 通知節點完成上傳並背景驗證
comp_res = requests.post(
    f"{node_base}/uploads/{upload_id}/complete",
    headers={"Authorization": f"Bearer {upload_token}"},
)
comp_res.raise_for_status()
print("上傳完成！狀態碼：", comp_res.status_code)`,
        },
        {
          id: 'curl',
          label: 'cURL 步驟示範',
          language: 'bash',
          code: `# 1. 建立上傳工作
curl -X POST "${ctx.origin}/api/v1/uploads" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"drive_id":"${ctx.driveId}","file_name":"hello.txt","mime_type":"text/plain","total_bytes":12,"chunk_size":16777216}'

# 2. 上傳第 0 分片（將 {UPLOAD_ID}、{UPLOAD_TOKEN}、{CHUNK_SHA256} 替換為實際值）
curl -X PUT "${ctx.origin}/node/api/v1/uploads/{UPLOAD_ID}/chunks/0" \\
  -H "Authorization: Bearer {UPLOAD_TOKEN}" \\
  -H "X-Chunk-SHA256: {CHUNK_SHA256}" \\
  --data-binary @hello.txt

# 3. 完成上傳
curl -X POST "${ctx.origin}/node/api/v1/uploads/{UPLOAD_ID}/complete" \\
  -H "Authorization: Bearer {UPLOAD_TOKEN}"`,
        },
      ],
    },
    {
      id: 'download-ticket',
      method: 'POST',
      path: '/api/v1/files/{id}/download-ticket',
      title: '簽發短效下載連結（Signed URL）',
      summary: '取得指定檔案的短效 Signed URL，直接對該 URL 發出 GET 請求即可下載（支援 HTTP Range 斷點續傳）。',
      authNote: 'Authorization: Bearer mc_...',
      params: [
        { name: 'id', location: 'path', required: true, description: '檔案 ID' },
        { name: 'purpose', location: 'body', required: false, description: 'download（預設，5 分鐘）/ preview_image（10 分鐘）/ preview_media（30 分鐘）' },
        { name: 'version_id', location: 'body', required: false, description: '選填，下載指定歷史版本' },
      ],
      responseExample: `{
  "url": "/node/api/v1/files/{objectId}/content?token=...&filename=backup.tar.gz",
  "expires_at": "2026-12-28T13:00:00Z"
}`,
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `# 1. 取得下載憑證 URL
curl -X POST "${ctx.origin}/api/v1/files/{檔案ID}/download-ticket" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"purpose":"download"}'

# 2. 使用回傳的 url 下載檔案（若為相對路徑請加上 ${ctx.origin}）
curl -L "${ctx.origin}{回傳的url}" -o output.bin`,
        },
        {
          id: 'python',
          label: 'Python',
          language: 'python',
          code: `import requests

ticket = requests.post(
    "${ctx.origin}/api/v1/files/{檔案ID}/download-ticket",
    headers={"Authorization": "Bearer ${ctx.apiKey}"},
    json={"purpose": "download"},
).json()

dl_url = ticket["url"]
if dl_url.startswith("/"):
    dl_url = "${ctx.origin}" + dl_url

with requests.get(dl_url, stream=True) as r:
    r.raise_for_status()
    with open("downloaded_file", "wb") as f:
        for chunk in r.iter_content(chunk_size=1024 * 1024):
            f.write(chunk)`,
        },
      ],
    },
    {
      id: 'archive-ticket',
      method: 'POST',
      path: '/api/v1/files/download-archive-ticket',
      title: '多檔／資料夾即時串流 ZIP 打包下載',
      summary: '傳入多個檔案或資料夾 ID，系統會自動遞迴展開並簽發串流 ZIP 下載連結。',
      authNote: 'Authorization: Bearer mc_...',
      requestExample: `{
  "file_ids": ["{檔案或資料夾ID_1}", "{檔案或資料夾ID_2}"],
  "archive_name": "export.zip"
}`,
      snippets: [
        {
          id: 'curl',
          label: 'cURL',
          language: 'bash',
          code: `curl -X POST "${ctx.origin}/api/v1/files/download-archive-ticket" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"file_ids":["{檔案ID}"],"archive_name":"export.zip"}'`,
        },
      ],
    },
  ]
}

/** 產生 WebDAV 使用範例 */
export function buildWebDAVSnippets(rawCtx: Partial<ApiDocsContext>): CodeTab[] {
  const ctx = normalizeDocsContext(rawCtx)
  const webdavUrl = `${ctx.origin}/webdav/${ctx.driveId}/`
  return [
    {
      id: 'rclone',
      label: 'rclone 設定',
      language: 'ini',
      code: `# 執行 rclone config 新增 webdav remote，或寫入 ~/.config/rclone/rclone.conf：
[mycloud]
type = webdav
url = ${webdavUrl}
vendor = other
user = ${ctx.username}
# 請使用 rclone obscure "${ctx.apiKey}" 產生加密密碼後填入 pass
pass = <rclone obscure 後的 API Key>

# 列出檔案
rclone ls mycloud:`,
    },
    {
      id: 'curl',
      label: 'cURL (PROPFIND / GET / MKCOL)',
      language: 'bash',
      code: `# 列出根目錄檔案（PROPFIND）
curl -X PROPFIND "${webdavUrl}" \\
  -u "${ctx.username}:${ctx.apiKey}" \\
  -H "Depth: 1"

# 建立資料夾（MKCOL）
curl -X MKCOL "${webdavUrl}backups" \\
  -u "${ctx.username}:${ctx.apiKey}"

# 下載檔案（需加 -L 跟隨 307 Signed URL 重導向）
curl -L -u "${ctx.username}:${ctx.apiKey}" \\
  "${webdavUrl}example.txt" -o example.txt

# 刪除檔案（移至垃圾桶）
curl -X DELETE -u "${ctx.username}:${ctx.apiKey}" \\
  "${webdavUrl}example.txt"`,
    },
    {
      id: 'windows',
      label: 'Windows / macOS 掛載',
      language: 'text',
      code: `連線位址：${webdavUrl}
帳號：${ctx.username}（可任意填寫非空字串）
密碼：${ctx.apiKey}（填入個人 API Key）

• Windows 檔案總管：本機 -> 連線網路磁碟機 -> 輸入上述網址並勾選「使用其他認證連線」。
  （若使用非 HTTPS 的 http:// 本機位址，需先確認 Windows WebClient 服務支援 BasicAuthLevel）
• macOS Finder：按下 Cmd + K（連接伺服器）-> 輸入上述網址 -> 輸入帳號與 API Key。
• 支援方法：OPTIONS、PROPFIND、GET、HEAD、MKCOL、DELETE（不含直接 PUT 上傳，上傳建議使用 REST 分片 API 或 mycloud-sync）。`,
    },
  ]
}

/** 產生 S3 相容介面使用範例 */
export function buildS3Snippets(rawCtx: Partial<ApiDocsContext>): CodeTab[] {
  const ctx = normalizeDocsContext(rawCtx)
  const s3ObjectUrl = `${ctx.origin}/s3/${ctx.driveId}/world-backup.tar.gz`
  return [
    {
      id: 'curl',
      label: 'cURL (PUT / GET / DELETE)',
      language: 'bash',
      code: `# 上傳檔案（單次 PUT 上限 64 MiB，僅限本機節點硬碟）
curl -X PUT "${s3ObjectUrl}" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  --data-binary @world-backup.tar.gz

# 下載檔案（加 -L 跟隨 307 重導向）
curl -L "${s3ObjectUrl}" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  -o world-backup.tar.gz

# 亦支援透過查詢參數帶入 api_key
curl -L "${s3ObjectUrl}?api_key=${ctx.apiKey}" -o world-backup.tar.gz

# 刪除檔案（移至垃圾桶）
curl -X DELETE "${s3ObjectUrl}" \\
  -H "Authorization: Bearer ${ctx.apiKey}"`,
    },
    {
      id: 'powershell',
      label: 'PowerShell 備份腳本',
      language: 'powershell',
      code: `$headers = @{ Authorization = "Bearer ${ctx.apiKey}" }
$timestamp = Get-Date -Format "yyyyMMdd-HHmmss"
$targetUrl = "${ctx.origin}/s3/${ctx.driveId}/backup-$timestamp.zip"

# 上傳本機備份檔
Invoke-WebRequest -Method Put -Uri $targetUrl -Headers $headers -InFile ".\\backup.zip"
Write-Host "備份上傳完成：$targetUrl"`,
    },
    {
      id: 'bash-backup',
      label: 'Linux Cron 自動備份',
      language: 'bash',
      code: `#!/usr/bin/env bash
set -euo pipefail

DATE=$(date +%Y%m%d-%H%M%S)
ARCHIVE="/tmp/mc-backup-\${DATE}.tar.gz"
tar -czf "$ARCHIVE" /srv/minecraft/world

curl --fail -X PUT "${ctx.origin}/s3/${ctx.driveId}/mc-backup-\${DATE}.tar.gz" \\
  -H "Authorization: Bearer ${ctx.apiKey}" \\
  --data-binary "@\${ARCHIVE}"

rm -f "$ARCHIVE"
echo "備份完成：mc-backup-\${DATE}.tar.gz"`,
    },
  ]
}

/** 產生 mycloud-sync 桌面同步 CLI 範例 */
export function buildSyncCliSnippets(rawCtx: Partial<ApiDocsContext>): CodeTab[] {
  const ctx = normalizeDocsContext(rawCtx)
  return [
    {
      id: 'cli-flags',
      label: '命令列參數執行',
      language: 'bash',
      code: `# 持續雙向同步（預設每 15 秒輪詢一次）
mycloud-sync \\
  -panel "${ctx.origin}" \\
  -key "${ctx.apiKey}" \\
  -drive "${ctx.driveId}" \\
  -dir "./MyCloudSync" \\
  -interval 15

# 啟用即時檔案變更監聽模式（自動套用 .mycloudignore 排除規則與防抖動觸發）
mycloud-sync \\
  -panel "${ctx.origin}" \\
  -key "${ctx.apiKey}" \\
  -drive "${ctx.driveId}" \\
  -dir "./MyCloudSync" \\
  -watch

# 僅執行單次同步後結束（適合排程 / Cron）
mycloud-sync \\
  -panel "${ctx.origin}" \\
  -key "${ctx.apiKey}" \\
  -drive "${ctx.driveId}" \\
  -dir "./MyCloudSync" \\
  -once`,
    },
    {
      id: 'env-vars',
      label: '環境變數方式（推薦）',
      language: 'bash',
      code: `# 避免 API Key 殘留於 shell 歷史紀錄，建議改用環境變數
export MYCLOUD_PANEL_URL="${ctx.origin}"
export MYCLOUD_API_KEY="${ctx.apiKey}"
export MYCLOUD_DRIVE_ID="${ctx.driveId}"

mycloud-sync -dir "./MyCloudSync" -interval 30`,
    },
    {
      id: 'powershell-env',
      label: 'Windows PowerShell',
      language: 'powershell',
      code: `$env:MYCLOUD_PANEL_URL = "${ctx.origin}"
$env:MYCLOUD_API_KEY   = "${ctx.apiKey}"
$env:MYCLOUD_DRIVE_ID  = "${ctx.driveId}"

.\\mycloud-sync.exe -dir "C:\\Users\\$env:USERNAME\\MyCloudSync" -interval 15`,
    },
  ]
}

/** 常見 HTTP 狀態碼與排錯對照 */
export const API_ERROR_CODES: ApiErrorCodeDoc[] = [
  {
    status: 401,
    title: 'Unauthorized（未授權）',
    cause: '缺少 Authorization 標頭、API Key 前綴不是 mc_、金鑰已被撤銷，或帳號已停權。',
    solution: '請確認標頭格式為 Authorization: Bearer mc_...，並在設定頁檢查金鑰是否仍有效。',
  },
  {
    status: 403,
    title: 'Forbidden（權限不足）',
    cause: '嘗試存取不屬於自己且未獲共用授權的硬碟，或一般帳號呼叫 /api/v1/admin/* 管理員端點。',
    solution: '請改用 GET /api/v1/drives 確認正確的硬碟 ID 與角色權限。',
  },
  {
    status: 404,
    title: 'Not Found（找不到資源）',
    cause: '檔案 ID、硬碟 ID 或 WebDAV / S3 物件路徑不存在。',
    solution: '確認路徑大小寫與 URL 編碼，並確認檔案未移至垃圾桶。',
  },
  {
    status: 413,
    title: 'Payload Too Large（超過單次大小上限）',
    cause: 'S3 單次 PUT 上傳超過 64 MiB，或線上文字編輯超過 5 MiB。',
    solution: '大型檔案請改用 REST 分片上傳流程（/api/v1/uploads）或 mycloud-sync 同步工具。',
  },
  {
    status: 507,
    title: 'Insufficient Storage（硬碟空間不足）',
    cause: '目標硬碟剩餘額度不足以預留本次上傳檔案的容量。',
    solution: '請先清理垃圾桶（?permanent=true）釋放空間，或請管理員調整硬碟容量額度。',
  },
]

/** 常見問題（FAQ） */
export const API_FAQ_ITEMS: ApiFaqItem[] = [
  {
    question: '使用 API Key 呼叫 POST / DELETE 等寫入 API 時，需要帶 X-CSRF-Token 嗎？',
    answer: '不需要。只有瀏覽器使用 HttpOnly Session Cookie 登入時才需要 CSRF Token；使用 Authorization: Bearer mc_... 認證時系統會自動略過 CSRF 檢查。',
  },
  {
    question: '如何取得我的硬碟 ID（drive_id）？',
    answer: '您可以直接在本文件上方的「互動範例參數」下拉選單查看並切換您的硬碟，或透過程式呼叫 GET /api/v1/drives 取得所有硬碟的 id 欄位。',
  },
  {
    question: '為什麼 S3 PUT 介面有 64 MiB 限制？超過怎麼辦？',
    answer: 'S3 介面是為了輕量備份腳本設計的單次內聯寫入（僅支援本機節點）。若檔案超過 64 MiB 或硬碟位於遠端節點，請改用 REST 分片上傳（POST /api/v1/uploads）或 mycloud-sync CLI，支援無上限大檔與斷點續傳。',
  },
  {
    question: 'WebDAV 掛載支援上傳與移動檔案嗎？',
    answer: '支援。內建 WebDAV 已完整支援 OPTIONS / PROPFIND / GET / HEAD / PUT / MKCOL / DELETE / MOVE / COPY / LOCK / UNLOCK，並支援共用硬碟成員權限與同節點秒傳去重（需確保 API Key 具備 webdav 權限；超大檔案仍建議改用 REST 分片上傳或 mycloud-sync）。',
  },
  {
    question: 'API Key 可以限制權限範圍或設定有效期限嗎？',
    answer: '可以。在「個人設定」建立 API Key 時可勾選權限範圍（read / write / sync / webdav / s3）與有效天數（0 為永不過期），亦可透過 API 綁定特定 drive_id，降低金鑰外洩影響。',
  },
  {
    question: 'API Key 遺失或外洩怎麼辦？',
    answer: 'API Key 僅在建立當下顯示一次，後端僅儲存 SHA-256 雜湊值無法還原。若遺失或懷疑外洩，請立即回到「安全性設定」頁面撤銷舊金鑰並重新建立一把新金鑰。',
  },
]

const protectionPair = { Source: 'node-a', Target: 'node-b' }
const adminPath = '/api/v1/admin/protection'
const personalPath = '/api/v1/me/history'
const versionIds = { Snapshot: 'snap-1', File: 'file-1' }
const adminActions = {
  bind: { Pair: { ...protectionPair, Kind: 'backup', Mode: 'performance', Pool: 'auto', Encrypted: true, SnapshotBytes: 2147483648, Retention: 30, Interval: 21600 } },
  update: { Pair: { ...protectionPair, Kind: 'backup', Mode: 'performance', Pool: 'auto', Encrypted: true, SnapshotBytes: 2147483648, Retention: 60, Interval: 21600 } },
  sync: { Pair: protectionPair },
  verify: { Pair: protectionPair },
  drill: { Pair: protectionPair },
  history: { Pair: protectionPair },
  files: { Pair: protectionPair, Snapshot: versionIds.Snapshot },
  restore: { Pair: protectionPair, ...versionIds },
  remove: { Pair: protectionPair },
}
function sessionRead(path: string): CodeTab[] {
  return [{ id: 'session-get', label: '瀏覽器 JavaScript', language: 'javascript',
    code: `const response = await fetch('${path}', { credentials: 'same-origin' })
if (!response.ok) throw new Error(String(response.status))
console.log(await response.json())` }]
}
const sessionNote = '需登入工作階段 Cookie。POST 請將 mycloud_csrf Cookie 的值放入 X-CSRF-Token，並使用 application/json。'
export const protectionEndpoints: ApiEndpointDoc[] = [
  {
    id: 'my-history', method: 'GET', path: personalPath, title: '查詢私人硬碟歷史版本',
    summary: '方案未開放時只回傳 enabled=false。開放時最多列出最近 500 筆紀錄。',
    authNote: sessionNote, snippets: sessionRead(personalPath),
    responseExample: JSON.stringify({ enabled: true, items: [{ ...versionIds, Name: '報告.pdf', Created: 1798502400, Size: 4096 }] }, null, 2),
  },
  {
    id: 'my-restore', method: 'POST', path: personalPath, title: '復原私人檔案副本',
    summary: '從同一筆歷史紀錄複製兩個 ID。原主節點須在線，原私人硬碟須有足夠空間。成功回傳 file。請求上限 2048 位元組。',
    authNote: sessionNote, snippets: [{ id: 'restore-body', label: 'JSON 本文', language: 'json', code: JSON.stringify(versionIds, null, 2) }],
  },
  {
    id: 'protection-read', method: 'GET', path: adminPath, title: '查看配對與最近 100 筆事件',
    summary: '依 Source 和 Target 查找 pairs 中的 State、Detail 和 Finished，並查看 events。時間為 Unix 秒，Bytes 為位元組。',
    authNote: sessionNote + ' 需要管理員 view 權限。', snippets: sessionRead(adminPath),
    responseExample: JSON.stringify({ pairs: [], events: [] }, null, 2),
  },
  {
    id: 'protection-action', method: 'POST', path: adminPath, title: '設定配對、同步與復原',
    summary: '每個分頁是一份獨立的 JSON 本文，請替換範例 ID。update 需送完整設定。sync、verify、drill 回傳 202 後請用 GET 追蹤。history 取得快照 ID，files 列出該快照檔案，restore 建立副本。已有快照時不可直接解除配對。',
    authNote: sessionNote + ' 管理員需 view。設定需 configure，同步需 backup，驗證與演練需 drill，復原需 restore。請求上限 8192 位元組。',
    snippets: Object.entries(adminActions).map(([Action, payload]) => ({
      id: 'protection-' + Action, label: Action, language: 'json', code: JSON.stringify({ Action, ...payload }, null, 2),
    })),
  },
]
