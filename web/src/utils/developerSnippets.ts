/**
 * 開發者模式：快速複製片段產生器
 *
 * 為什麼獨立成純函式模組：
 * - 片段內容（ID、WebDAV/S3 位址、cURL 範例）與 UI 無關，抽出後可在 Node 環境直接做單元測試
 * - 未來要新增片段（例如 Python / PowerShell 範例）時，只需在此擴充，不必改動各個頁面
 *
 * 安全考量：範例中一律使用 `$MYCLOUD_API_KEY` 環境變數佔位，
 * 絕不把真實 API Key 或 Session 放進可複製內容，避免開發者誤貼到公開場合。
 */

/** 單一可複製片段 */
export interface DevSnippet {
  /** 穩定識別碼，用於 v-for key 與「已複製」狀態追蹤 */
  key: string
  /** 顯示給使用者的短標籤 */
  label: string
  /** 實際複製到剪貼簿的內容 */
  value: string
  /** 是否為多行 / 長指令（UI 只顯示標籤，不顯示完整內容） */
  long?: boolean
}

/** 產生片段所需的最小硬碟資訊 */
export interface DevDriveLike {
  id: string
}

/** 產生片段所需的最小檔案資訊 */
export interface DevFileLike {
  id: string
  drive_id: string
  parent_id?: string
  is_dir: boolean
  sha256?: string
}

/** API Key 佔位環境變數名稱（集中定義，避免各處硬編碼） */
export const API_KEY_ENV_PLACEHOLDER = '$MYCLOUD_API_KEY'

/** API 版本前綴 */
const API_PREFIX = '/api/v1'

/**
 * 正規化站台 origin：去除結尾斜線，避免組出 `https://x.com//api` 這類路徑
 */
export function normalizeOrigin(origin: string): string {
  return (origin || '').trim().replace(/\/+$/, '')
}

/** 組出帶授權標頭的 cURL 指令（bash 語法） */
function curlCommand(method: 'GET' | 'POST', url: string, jsonBody?: string): string {
  const lines = [`curl -X ${method} "${url}"`, `  -H "Authorization: Bearer ${API_KEY_ENV_PLACEHOLDER}"`]
  if (jsonBody !== undefined) {
    lines.push('  -H "Content-Type: application/json"', `  -d '${jsonBody}'`)
  }
  return lines.join(' \\\n')
}

/**
 * 硬碟層級片段：硬碟 ID、WebDAV、S3、列出根目錄的 API 與 cURL
 * @returns 若 ID 為空則回傳空陣列（例如硬碟尚未載入完成）
 */
export function buildDriveSnippets(origin: string, drive: DevDriveLike | null | undefined): DevSnippet[] {
  const id = drive?.id?.trim()
  if (!id) return []
  const base = normalizeOrigin(origin)
  const encoded = encodeURIComponent(id)
  const listUrl = `${base}${API_PREFIX}/drives/${encoded}/files`
  return [
    { key: 'drive-id', label: '硬碟 ID', value: id },
    { key: 'drive-webdav', label: 'WebDAV', value: `${base}/webdav/${encoded}/` },
    { key: 'drive-s3', label: 'S3 端點', value: `${base}/s3/${encoded}/` },
    { key: 'drive-api', label: '檔案清單 API', value: listUrl },
    { key: 'drive-curl', label: 'cURL 列出根目錄', value: curlCommand('GET', listUrl), long: true },
  ]
}

/**
 * 資料夾層級片段：目前所在資料夾 ID 與列出該資料夾內容的 cURL
 * @returns 位於根目錄（folderId 為空）時回傳空陣列，因為根目錄沒有資料夾 ID
 */
export function buildFolderSnippets(origin: string, driveId: string, folderId: string): DevSnippet[] {
  const drive = (driveId || '').trim()
  const folder = (folderId || '').trim()
  if (!drive || !folder) return []
  const base = normalizeOrigin(origin)
  const url = `${base}${API_PREFIX}/drives/${encodeURIComponent(drive)}/files?parent_id=${encodeURIComponent(folder)}`
  return [
    { key: 'folder-id', label: '目前資料夾 ID', value: folder },
    { key: 'folder-curl', label: 'cURL 列出此資料夾', value: curlCommand('GET', url), long: true },
  ]
}

/**
 * 檔案 / 資料夾層級片段：檔案 ID、所屬硬碟 ID、父資料夾 ID、SHA-256、下載憑證 cURL
 */
export function buildFileSnippets(origin: string, file: DevFileLike | null | undefined): DevSnippet[] {
  const id = file?.id?.trim()
  if (!file || !id) return []
  const base = normalizeOrigin(origin)
  const snippets: DevSnippet[] = [{ key: 'file-id', label: file.is_dir ? '資料夾 ID' : '檔案 ID', value: id }]
  if (file.drive_id) snippets.push({ key: 'file-drive-id', label: '硬碟 ID', value: file.drive_id })
  if (file.parent_id) snippets.push({ key: 'file-parent-id', label: '父資料夾 ID', value: file.parent_id })
  if (file.sha256) snippets.push({ key: 'file-sha256', label: 'SHA-256', value: file.sha256 })

  if (file.is_dir && file.drive_id) {
    // 資料夾：提供列出其內容的指令
    const url = `${base}${API_PREFIX}/drives/${encodeURIComponent(file.drive_id)}/files?parent_id=${encodeURIComponent(id)}`
    snippets.push({ key: 'file-curl', label: 'cURL 列出內容', value: curlCommand('GET', url), long: true })
  } else if (!file.is_dir) {
    // 檔案：提供取得短效下載連結的指令
    const url = `${base}${API_PREFIX}/files/${encodeURIComponent(id)}/download-ticket`
    snippets.push({
      key: 'file-curl',
      label: 'cURL 取得下載連結',
      value: curlCommand('POST', url, '{"purpose":"download"}'),
      long: true,
    })
  }
  return snippets
}
