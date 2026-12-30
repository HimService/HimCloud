import { MOBILE_CONFIG } from '@/config/constants'
import type {
  ActivityLogItem,
  AnnouncementItem,
  DriveInfo,
  FileItem,
  FileVersion,
  LoginOutcome,
  MonthlyUsage,
  PreviewPayload,
  RemoteDownloadTask,
  ServerStatus,
  ShareRecord,
  UserInfo,
  ZipEntry,
} from '@/domain/models'
import { detectPreviewKind, normalizeServerUrl } from '@/utils/format'

export type FetchLike = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>

/**
 * 統一的 API 錯誤類別，攜帶 HTTP 狀態碼與後端回傳訊息。
 */
export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export interface ApiClientOptions {
  baseUrl: string
  apiKey?: string
  fetchFn?: FetchLike
}

/**
 * MyCloud 行動端 REST API 客戶端（支援 Bearer API Key 與臨時登入 Session）。
 */
export class MyCloudApiClient {
  readonly baseUrl: string
  private readonly apiKey: string
  private readonly fetchFn: FetchLike

  constructor(options: ApiClientOptions) {
    this.baseUrl = normalizeServerUrl(options.baseUrl)
    this.apiKey = (options.apiKey ?? '').trim()
    this.fetchFn = options.fetchFn ?? ((input, init) => fetch(input, init))
  }

  /**
   * 將相對或絕對 URL 解析為完整可存取網址。
   * 若伺服器回傳 localhost/127.0.0.1 但手機實際連線的是區網或公網主機，自動改寫為使用者實際連線之 host。
   */
  resolveUrl(pathOrUrl: string): string {
    if (/^https?:\/\//i.test(pathOrUrl)) {
      try {
        const target = new URL(pathOrUrl)
        const base = new URL(this.baseUrl)
        const isTargetLoopback = target.hostname === 'localhost' || target.hostname === '127.0.0.1'
        const isBaseLoopback = base.hostname === 'localhost' || base.hostname === '127.0.0.1'
        if (isTargetLoopback && !isBaseLoopback) {
          target.hostname = base.hostname
          if (!target.port && base.port) {
            target.port = base.port
          }
          return target.toString()
        }
      } catch {
        // 解析失敗時維持原字串
      }
      return pathOrUrl
    }
    const normalizedPath = pathOrUrl.startsWith('/') ? pathOrUrl : `/${pathOrUrl}`
    return `${this.baseUrl}${normalizedPath}`
  }

  /** 執行 JSON HTTP 請求並自動附加認證標頭 */
  async requestJson<T>(
    method: string,
    path: string,
    body?: unknown,
    extraHeaders?: Record<string, string>,
    useCredentials = false,
  ): Promise<T> {
    const headers: Record<string, string> = {
      Accept: 'application/json',
      ...extraHeaders,
    }
    if (this.apiKey && !useCredentials) {
      headers.Authorization = `Bearer ${this.apiKey}`
    }
    let payload: string | undefined
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json'
      payload = JSON.stringify(body)
    }

    const res = await this.fetchFn(this.resolveUrl(path), {
      method,
      headers,
      body: payload,
      credentials: useCredentials ? 'include' : 'omit',
    })

    const rawText = await res.text()
    if (!res.ok) {
      throw new ApiError(res.status, parseErrorMessage(res.status, rawText))
    }
    if (!rawText) {
      return undefined as T
    }
    return JSON.parse(rawText) as T
  }

  /** 檢查伺服器健康與版本資訊 */
  async checkStatus(): Promise<ServerStatus> {
    return this.requestJson<ServerStatus>('GET', '/api/v1/setup/status')
  }

  /**
   * 帳號密碼登入：若未啟用 2FA，於臨時 Session 自動申請行動端 Scoped API Key 並釋放臨時 Session。
   */
  async loginWithPassword(
    identifier: string,
    password: string,
    deviceName = 'MyCloud Mobile',
  ): Promise<LoginOutcome> {
    const resp = await this.requestJson<{
      totp_required?: boolean
      challenge_token?: string
      username?: string
      user?: UserInfo
      csrf_token?: string
    }>(
      'POST',
      '/api/v1/auth/login',
      { identifier: identifier.trim(), password },
      undefined,
      true,
    )

    if (resp.totp_required) {
      return {
        requires2FA: true,
        challengeToken: resp.challenge_token ?? '',
        username: resp.username ?? identifier.trim(),
      }
    }

    const issued = await this.issueMobileApiKey(resp.csrf_token ?? '', deviceName)
    return {
      requires2FA: false,
      user: resp.user!,
      apiKey: issued.rawKey,
      keyPrefix: issued.prefix,
    }
  }

  /** 完成 TOTP 2FA 兩階段登入並申請行動端 Scoped API Key */
  async complete2FALogin(
    challengeToken: string,
    totpCode: string,
    deviceName = 'MyCloud Mobile',
  ): Promise<LoginOutcome> {
    const resp = await this.requestJson<{
      user: UserInfo
      csrf_token?: string
    }>(
      'POST',
      '/api/v1/auth/login/2fa',
      {
        challenge_token: challengeToken.trim(),
        totp_code: totpCode.trim(),
      },
      undefined,
      true,
    )

    const issued = await this.issueMobileApiKey(resp.csrf_token ?? '', deviceName)
    return {
      requires2FA: false,
      user: resp.user,
      apiKey: issued.rawKey,
      keyPrefix: issued.prefix,
    }
  }

  private async issueMobileApiKey(
    csrfToken: string,
    deviceName: string,
  ): Promise<{ rawKey: string; prefix: string }> {
    const headers: Record<string, string> = {}
    if (csrfToken) {
      headers['X-CSRF-Token'] = csrfToken
    }
    const keyResp = await this.requestJson<{
      raw_key?: string
      api_key?: { prefix?: string }
    }>(
      'POST',
      '/api/v1/api-keys',
      {
        name: deviceName.trim() || 'MyCloud Mobile',
        scopes: [...MOBILE_CONFIG.DEFAULT_API_KEY_SCOPES],
        expires_in_days: 0,
      },
      headers,
      true,
    )

    // 釋放臨時瀏覽器 Session，後續全面使用獨立 Scoped API Key
    try {
      await this.requestJson('POST', '/api/v1/auth/logout', {}, headers, true)
    } catch {
      // 登出失敗不阻斷金鑰建立結果
    }

    if (!keyResp.raw_key) {
      throw new ApiError(500, '伺服器未回傳行動端 API Key')
    }
    return {
      rawKey: keyResp.raw_key,
      prefix: keyResp.api_key?.prefix ?? '',
    }
  }

  /** 驗證 API Key 並取得目前使用者與個人硬碟 */
  async getMe(): Promise<{ user: UserInfo; drives: DriveInfo[] }> {
    return this.requestJson<{ user: UserInfo; drives: DriveInfo[] }>('GET', '/api/v1/me')
  }

  /** 取得個人與共用硬碟清單 */
  async listDrives(): Promise<DriveInfo[]> {
    const owned = await this.requestJson<{ drives: DriveInfo[] }>('GET', '/api/v1/drives')
    const list = [...(owned.drives ?? [])]
    try {
      const shared = await this.requestJson<{ drives: DriveInfo[] }>('GET', '/api/v1/drives/shared')
      for (const drive of shared.drives ?? []) {
        list.push({ ...drive, is_shared: true })
      }
    } catch {
      // 共用硬碟若無權限或暫時失敗時，仍保留個人硬碟列表
    }
    return list
  }

  /** 列出指定硬碟資料夾下的檔案與子資料夾 */
  async listFiles(driveId: string, parentId = ''): Promise<FileItem[]> {
    const query = parentId ? `?parent_id=${encodeURIComponent(parentId)}` : ''
    const resp = await this.requestJson<{ files: FileItem[] }>(
      'GET',
      `/api/v1/drives/${encodeURIComponent(driveId)}/files${query}`,
    )
    return resp.files ?? []
  }

  /** 取得特殊視圖（recent / starred / trash） */
  async listSpecialFiles(kind: 'recent' | 'starred' | 'trash'): Promise<FileItem[]> {
    const resp = await this.requestJson<{ files: FileItem[] }>('GET', `/api/v1/files/${kind}`)
    return resp.files ?? []
  }

  /** 搜尋檔案（優先使用 FTS 全文檢索，不支援時自動降級至標準搜尋） */
  async searchFiles(query: string): Promise<FileItem[]> {
    const trimmed = query.trim()
    if (!trimmed) return []
    try {
      const ftsResp = await this.requestJson<{ files: FileItem[] }>(
        'GET',
        `/api/v1/files/fts?q=${encodeURIComponent(trimmed)}`,
      )
      return ftsResp.files ?? []
    } catch {
      const fallback = await this.requestJson<{ files: FileItem[] }>(
        'GET',
        `/api/v1/files/search?q=${encodeURIComponent(trimmed)}`,
      )
      return fallback.files ?? []
    }
  }

  /** 建立新資料夾 */
  async createFolder(driveId: string, parentId: string, name: string): Promise<FileItem> {
    const resp = await this.requestJson<{ file: FileItem }>('POST', '/api/v1/folders', {
      drive_id: driveId,
      parent_id: parentId,
      name: name.trim(),
    })
    return resp.file
  }

  /** 更新檔案（改名、星號、移動） */
  async updateFile(fileId: string, patch: { name?: string; is_starred?: boolean; parent_id?: string }): Promise<void> {
    await this.requestJson('PATCH', `/api/v1/files/${encodeURIComponent(fileId)}`, patch)
  }

  /** 移至垃圾桶或永久刪除 */
  async deleteFile(fileId: string, permanent = false): Promise<void> {
    const query = permanent ? '?permanent=true' : ''
    await this.requestJson('DELETE', `/api/v1/files/${encodeURIComponent(fileId)}${query}`)
  }

  /** 從垃圾桶還原 */
  async restoreFile(fileId: string): Promise<void> {
    await this.requestJson('POST', `/api/v1/files/${encodeURIComponent(fileId)}/restore`, {})
  }

  /** 取得下載或預覽用的短效 Signed URL */
  async createDownloadTicket(
    fileId: string,
    purpose: 'download' | 'preview_image' | 'preview_media' = 'download',
  ): Promise<{ url: string; file?: FileItem }> {
    const resp = await this.requestJson<{ url: string; file?: FileItem }>(
      'POST',
      `/api/v1/files/${encodeURIComponent(fileId)}/download-ticket`,
      { purpose },
    )
    return {
      url: this.resolveUrl(resp.url),
      file: resp.file,
    }
  }

  /** 依檔案類型自動組裝行動端預覽載荷 */
  async getFilePreview(item: FileItem): Promise<PreviewPayload> {
    const kind = detectPreviewKind(item.name, item.mime_type)
    const payload: PreviewPayload = {
      kind,
      file: item,
      editable: false,
    }

    if (kind === 'unsupported') {
      return payload
    }

    if (kind === 'zip') {
      const aux = await this.requestJson<{ zip_list_url: string }>(
        'POST',
        `/api/v1/files/${encodeURIComponent(item.id)}/aux-tickets`,
        {},
      )
      const zipRes = await this.fetchFn(this.resolveUrl(aux.zip_list_url))
      if (!zipRes.ok) {
        throw new ApiError(zipRes.status, '讀取 ZIP 壓縮檔目錄失敗')
      }
      const zipData = (await zipRes.json()) as { entries?: ZipEntry[] }
      payload.zipEntries = zipData.entries ?? []
      return payload
    }

    const purpose =
      kind === 'image' ? 'preview_image' : kind === 'video' || kind === 'audio' ? 'preview_media' : 'download'
    const ticket = await this.createDownloadTicket(item.id, purpose)
    payload.url = ticket.url
    if (ticket.file) {
      payload.file = ticket.file
    }

    if (kind === 'text') {
      const textRes = await this.fetchFn(ticket.url)
      if (!textRes.ok) {
        throw new ApiError(textRes.status, '無法載入文字內容')
      }
      const rawText = await textRes.text()
      if (rawText.length > MOBILE_CONFIG.MAX_TEXT_PREVIEW_BYTES) {
        payload.text = rawText.slice(0, MOBILE_CONFIG.MAX_TEXT_PREVIEW_BYTES)
        payload.truncated = true
      } else {
        payload.text = rawText
        payload.editable = !item.is_trashed
      }
    }

    return payload
  }

  /** 線上儲存純文字檔案內容（自動存為新歷史版本） */
  async saveTextContent(fileId: string, content: string): Promise<FileItem> {
    const headers: Record<string, string> = {
      'Content-Type': 'text/plain; charset=utf-8',
    }
    if (this.apiKey) {
      headers.Authorization = `Bearer ${this.apiKey}`
    }
    const res = await this.fetchFn(this.resolveUrl(`/api/v1/files/${encodeURIComponent(fileId)}/content`), {
      method: 'PUT',
      headers,
      body: content,
    })
    const raw = await res.text()
    if (!res.ok) {
      throw new ApiError(res.status, parseErrorMessage(res.status, raw))
    }
    const parsed = raw ? (JSON.parse(raw) as { file: FileItem }) : null
    if (!parsed?.file) {
      throw new ApiError(500, '儲存成功但未回傳更新後的檔案資訊')
    }
    return parsed.file
  }

  /** 建立公開分享連結（支援密碼、到期小時數與最大下載次數） */
  async createShare(
    fileId: string,
    options?: { password?: string; expiresInHours?: number; maxDownloads?: number },
  ): Promise<{ share: ShareRecord; shareUrl: string }> {
    const resp = await this.requestJson<{ share: ShareRecord }>('POST', '/api/v1/shares', {
      file_id: fileId,
      password: options?.password ?? '',
      expires_in_hours: options?.expiresInHours ?? 0,
      max_downloads: options?.maxDownloads ?? 0,
    })
    return {
      share: resp.share,
      shareUrl: `${this.baseUrl}/s/${resp.share.token}`,
    }
  }

  /** 列出我建立的所有公開分享連結 */
  async listMyShares(): Promise<ShareRecord[]> {
    const resp = await this.requestJson<{ shares?: ShareRecord[] }>('GET', '/api/v1/shares')
    return resp.shares ?? []
  }

  /** 撤銷指定的公開分享連結 */
  async revokeShare(shareId: string): Promise<void> {
    await this.requestJson('DELETE', `/api/v1/shares/${encodeURIComponent(shareId)}`)
  }

  /** 建立純文字／Markdown 檔案 */
  async createTextFile(driveId: string, parentId: string, name: string, content = ''): Promise<FileItem> {
    const resp = await this.requestJson<{ file: FileItem }>('POST', '/api/v1/files/text', {
      drive_id: driveId,
      parent_id: parentId,
      name: name.trim(),
      content,
    })
    return resp.file
  }

  /** 複製檔案至指定目錄（預設同目錄） */
  async copyFile(fileId: string, targetParentId?: string): Promise<FileItem> {
    const resp = await this.requestJson<{ file: FileItem }>(
      'POST',
      `/api/v1/files/${encodeURIComponent(fileId)}/copy`,
      targetParentId !== undefined ? { parent_id: targetParentId } : {},
    )
    return resp.file
  }

  /** 批次移至垃圾桶 */
  async batchTrash(fileIds: string[]): Promise<void> {
    await this.requestJson('POST', '/api/v1/files/batch-trash', { file_ids: fileIds })
  }

  /** 簽發多檔即時打包（ZIP）下載票券 */
  async createArchiveDownloadTicket(fileIds: string[], archiveName?: string): Promise<string> {
    const resp = await this.requestJson<{ url: string }>('POST', '/api/v1/files/download-archive-ticket', {
      file_ids: fileIds,
      archive_name: archiveName || 'mycloud-archive.zip',
    })
    return this.resolveUrl(resp.url)
  }

  /** 查詢檔案歷史版本清單 */
  async listFileVersions(fileId: string): Promise<FileVersion[]> {
    const resp = await this.requestJson<{ versions?: FileVersion[] }>(
      'GET',
      `/api/v1/files/${encodeURIComponent(fileId)}/versions`,
    )
    return resp.versions ?? []
  }

  /** 還原檔案至指定歷史版本 */
  async restoreFileVersion(fileId: string, versionId: string): Promise<void> {
    await this.requestJson(
      'POST',
      `/api/v1/files/${encodeURIComponent(fileId)}/versions/${encodeURIComponent(versionId)}/restore`,
      {},
    )
  }

  /** 取得指定檔案標籤清單 */
  async listFileTags(fileId: string): Promise<string[]> {
    const resp = await this.requestJson<{ tags?: string[] }>(
      'GET',
      `/api/v1/files/${encodeURIComponent(fileId)}/tags`,
    )
    return resp.tags ?? []
  }

  /** 新增檔案標籤 */
  async addFileTag(fileId: string, tag: string): Promise<void> {
    await this.requestJson('POST', `/api/v1/files/${encodeURIComponent(fileId)}/tags`, {
      tag: tag.trim(),
    })
  }

  /** 移除檔案標籤 */
  async removeFileTag(fileId: string, tag: string): Promise<void> {
    await this.requestJson(
      'DELETE',
      `/api/v1/files/${encodeURIComponent(fileId)}/tags/${encodeURIComponent(tag)}`,
    )
  }

  /** 查詢離線下載任務列表 */
  async listRemoteDownloads(): Promise<RemoteDownloadTask[]> {
    const resp = await this.requestJson<{ tasks?: RemoteDownloadTask[]; downloads?: RemoteDownloadTask[] }>(
      'GET',
      '/api/v1/remote-downloads',
    )
    return resp.tasks ?? resp.downloads ?? []
  }

  /** 建立離線下載任務 */
  async createRemoteDownload(
    driveId: string,
    parentId: string,
    url: string,
    fileName = '',
  ): Promise<RemoteDownloadTask> {
    const resp = await this.requestJson<{ task?: RemoteDownloadTask; download?: RemoteDownloadTask }>(
      'POST',
      '/api/v1/remote-downloads',
      {
        drive_id: driveId,
        parent_id: parentId,
        url: url.trim(),
        file_name: fileName.trim(),
      },
    )
    return (resp.task ?? resp.download)!
  }

  /** 刪除或取消離線下載任務 */
  async deleteRemoteDownload(id: string): Promise<void> {
    await this.requestJson('DELETE', `/api/v1/remote-downloads/${encodeURIComponent(id)}`)
  }

  /** 取得目前有效系統公告 */
  async listAnnouncements(): Promise<AnnouncementItem[]> {
    const resp = await this.requestJson<{ announcements?: AnnouncementItem[]; items?: AnnouncementItem[] }>(
      'GET',
      '/api/v1/announcements',
    )
    return resp.announcements ?? resp.items ?? []
  }

  /** 關閉指定系統公告 */
  async dismissAnnouncement(id: string, revision: number): Promise<void> {
    await this.requestJson(
      'POST',
      `/api/v1/announcements/${encodeURIComponent(id)}/dismiss?revision=${encodeURIComponent(String(revision))}`,
      {},
    )
  }

  /** 取得本月上下載流量統計 */
  async getMonthlyUsage(): Promise<MonthlyUsage> {
    const resp = await this.requestJson<{
      upload_bytes?: number
      download_bytes?: number
      total_bytes?: number
      usage?: MonthlyUsage
    }>('GET', '/api/v1/usage/monthly')
    if (resp.usage) return resp.usage
    const up = resp.upload_bytes ?? 0
    const down = resp.download_bytes ?? 0
    return {
      upload_bytes: up,
      download_bytes: down,
      total_bytes: resp.total_bytes ?? up + down,
    }
  }

  /** 取得個人最近操作紀錄 */
  async listActivityLogs(): Promise<ActivityLogItem[]> {
    const resp = await this.requestJson<{ logs?: ActivityLogItem[]; activities?: ActivityLogItem[] }>(
      'GET',
      '/api/v1/me/activity-logs',
    )
    return resp.logs ?? resp.activities ?? []
  }

  /** 兌換空間或儲存方案兌換碼 */
  async redeemCode(code: string): Promise<string> {
    const resp = await this.requestJson<{ message?: string }>('POST', '/api/v1/redeem', {
      code: code.trim(),
    })
    return resp.message ?? '兌換成功'
  }
}

function parseErrorMessage(status: number, raw: string): string {
  try {
    const parsed = JSON.parse(raw) as { error?: string; message?: string }
    if (parsed.error) return parsed.error
    if (parsed.message) return parsed.message
  } catch {
    // 非 JSON 錯誤回應則直接回退至狀態碼訊息
  }
  const trimmed = raw.trim()
  return trimmed || `伺服器回傳錯誤（HTTP ${status}）`
}
