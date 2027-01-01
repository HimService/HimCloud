import { apiRequest } from '@/api/client'

export interface ApplicationAPISettings {
  enabled: boolean
  public_docs_enabled: boolean
  rate_limit_per_minute: number
  require_ip_whitelist: boolean
}

export interface ApplicationAPIKeyItem {
  id: string
  name: string
  description?: string
  prefix: string
  scopes: string[]
  allowed_ips?: string[]
  is_active: boolean
  created_by: string
  expires_at?: string
  last_used_at?: string
  last_used_ip?: string
  created_at: string
  updated_at: string
}

export interface CreateApplicationAPIKeyPayload {
  name: string
  description?: string
  scopes: string[]
  allowed_ips?: string[]
  expires_in_days: number
}

export interface ApplicationAPIMetaResponse {
  ok: boolean
  service: string
  api_version: string
  panel_version: string
  rate_limit_per_minute: number
  key: {
    id: string
    name: string
    prefix: string
    scopes: string[]
    allowed_ips?: string[]
    expires_at?: string
  }
}

export interface ApplicationScopeOption {
  scope: string
  label: string
  group: string
  description: string
}

export const APPLICATION_SCOPE_OPTIONS: ApplicationScopeOption[] = [
  { scope: '*', label: '完整管理權限（*）', group: '全權', description: '允許存取所有 Application API 端點（請謹慎核發）' },
  { scope: 'overview:read', label: '系統總覽讀取', group: '總覽', description: '讀取節點數、用戶數與全站容量統計' },
  { scope: 'users:read', label: '使用者讀取', group: '使用者', description: '列出所有使用者與查詢單筆使用者資料' },
  { scope: 'users:write', label: '使用者寫入', group: '使用者', description: '建立新使用者、變更方案／角色或停權' },
  { scope: 'drives:read', label: '硬碟讀取', group: '硬碟', description: '查詢全站或指定使用者的硬碟清單' },
  { scope: 'drives:write', label: '硬碟寫入', group: '硬碟', description: '為使用者分配新硬碟、調整容量或刪除硬碟' },
  { scope: 'plans:read', label: '方案讀取', group: '方案', description: '讀取所有儲存方案定義' },
  { scope: 'plans:write', label: '方案寫入', group: '方案', description: '建立、修改或刪除儲存方案' },
  { scope: 'nodes:read', label: '節點讀取', group: '節點', description: '讀取節點清單、狀態與即時效能指標' },
  { scope: 'nodes:write', label: '節點控制', group: '節點', description: '切換節點維護模式' },
  { scope: 'redeem:read', label: '兌換碼讀取', group: '兌換碼', description: '列出兌換碼與兌換紀錄' },
  { scope: 'redeem:write', label: '兌換碼寫入', group: '兌換碼', description: '簽發或撤銷空間／方案兌換碼' },
  { scope: 'invites:read', label: '邀請碼讀取', group: '邀請碼', description: '列出註冊邀請碼清單' },
  { scope: 'invites:write', label: '邀請碼寫入', group: '邀請碼', description: '簽發或撤銷註冊邀請碼' },
  { scope: 'audit:read', label: '稽核日誌讀取', group: '稽核', description: '查詢系統稽核操作紀錄' },
]

export function getApplicationAPISettings() {
  return apiRequest<{ settings: ApplicationAPISettings; scopes: string[] }>(
    '/api/v1/admin/application-api/settings',
  )
}

export function saveApplicationAPISettings(settings: ApplicationAPISettings) {
  return apiRequest<{ settings: ApplicationAPISettings; message: string }>(
    '/api/v1/admin/application-api/settings',
    {
      method: 'PUT',
      body: JSON.stringify(settings),
    },
  )
}

export function listApplicationAPIKeys() {
  return apiRequest<{ keys: ApplicationAPIKeyItem[] }>('/api/v1/admin/application-api/keys')
}

export function createApplicationAPIKey(payload: CreateApplicationAPIKeyPayload) {
  return apiRequest<{ key: ApplicationAPIKeyItem; raw_key: string }>(
    '/api/v1/admin/application-api/keys',
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
}

export function updateApplicationAPIKey(
  id: string,
  payload: {
    name?: string
    description?: string
    scopes?: string[]
    allowed_ips?: string[]
    update_allowed_ips?: boolean
    is_active?: boolean
  },
) {
  return apiRequest<{ key: ApplicationAPIKeyItem }>(
    `/api/v1/admin/application-api/keys/${encodeURIComponent(id)}`,
    {
      method: 'PATCH',
      body: JSON.stringify(payload),
    },
  )
}

export function deleteApplicationAPIKey(id: string) {
  return apiRequest<{ message: string }>(
    `/api/v1/admin/application-api/keys/${encodeURIComponent(id)}`,
    {
      method: 'DELETE',
    },
  )
}

/**
 * 供網頁版開發者文件直接線上測試 mca_ 金鑰連線是否有效。
 */
export async function testApplicationAPIKey(
  origin: string,
  rawKey: string,
): Promise<{ status: number; ok: boolean; body: ApplicationAPIMetaResponse | { error?: string } }> {
  const base = origin.trim().replace(/\/+$/, '') || window.location.origin
  const resp = await fetch(`${base}/api/application/v1/meta`, {
    method: 'GET',
    headers: {
      Authorization: `Bearer ${rawKey.trim()}`,
      Accept: 'application/json',
    },
  })
  const body = await resp.json().catch(() => ({ error: `HTTP ${resp.status}` }))
  return { status: resp.status, ok: resp.ok, body }
}
