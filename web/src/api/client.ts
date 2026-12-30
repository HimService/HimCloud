// 統一封裝 Panel REST API 呼叫，自動攜帶 Session Cookie 與寫入型請求的 CSRF Header。

export interface User {
  id: string
  username: string
  email: string
  role: 'admin' | 'user'
  plan_id: string
  storage_limit_gb: number
  storage_used_bytes: number
  is_active: boolean
  last_login_at?: string
  created_at: string
}

export type DriveAccessRole = 'owner' | 'admin' | 'editor' | 'viewer'

export interface Drive {
  id: string
  owner_user_id: string
  owner_username?: string
  node_id: string
  node_name?: string
  name: string
  is_shared: boolean
  access_role?: DriveAccessRole | string
  member_count?: number
  can_download?: boolean
  can_delete?: boolean
  can_share?: boolean
  quota_bytes: number
  used_bytes: number
  reserved_bytes: number
  trash_bytes: number
  version_bytes: number
  created_at: string
}

export interface NodeItem {
  id: string
  name: string
  region: string
  is_local: boolean
  public_url: string
  transfer_mode?: 'inherit' | 'cloudflare' | 'direct' | 'custom' | string
  status: 'online' | 'offline' | 'pending' | 'maintenance' | 'disabled'
  allow_new_drives: boolean
  maintenance_mode: boolean
  storage_limit_bytes: number
  storage_reserved_bytes?: number
  storage_used_bytes: number
  storage_allocated_bytes: number
  config_version?: number
  version: string
  enrollment_expires_at?: string
  last_heartbeat_at?: string
}

export interface SetupStatus {
  initialized: boolean
  app_name: string
  mode: string
  transfer_mode: 'cloudflare' | 'direct' | 'custom' | string
  transfer_chunk_size_mb?: number
  transfer_concurrency?: number
  locale: string
  version: string
}

export interface AuditLog {
  id: string
  username: string
  action: string
  target_type: string
  target_id: string
  ip_address: string
  detail: string
  created_at: string
}

export interface Policy {
  maxshares:number; maxmembers:number; maxshared:number; monthlygb:number; downloads:number
  history?:boolean; disablesync:boolean; disabledav:boolean; disables3:boolean; strict:boolean; strategy:string; region:string
  reserve:number; nodes:string[]; group:string; medium:string
}
export interface Plan {
  policy?: Policy
  id: string
  name: string
  storage_limit_gb: number
  max_file_size_gb: number
  max_upload_mbps: number
  max_download_mbps: number
  max_concurrency: number
  trash_retention_days: number
  version_retention: number
  allow_public_share: boolean
  allow_shared_drive: boolean
}

function getCookie(name: string): string {
  const prefix = name + '='
  for (const part of document.cookie.split(';')) {
    const trimmed = part.trim()
    if (trimmed.startsWith(prefix)) {
      return decodeURIComponent(trimmed.slice(prefix.length))
    }
  }
  return ''
}

export function isSafeHttpUrl(raw: string): boolean {
  const value = (raw || '').trim()
  if (!value) return false
  if (value.startsWith('/') && !value.startsWith('//')) return true
  try {
    const u = new URL(value)
    return u.protocol === 'https:' || u.protocol === 'http:'
  } catch {
    return false
  }
}

export class ApiError extends Error {
  status: number
  data: Record<string, unknown>

  constructor(message: string, status: number, data: Record<string, unknown> = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.data = data
  }
}

export async function apiRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const method = (options.method || 'GET').toUpperCase()
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...((options.headers as Record<string, string>) || {}),
  }

  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)) {
    const csrf = getCookie('mycloud_csrf')
    if (csrf) {
      headers['X-CSRF-Token'] = csrf
    }
  }

  const res = await fetch(path, {
    ...options,
    method,
    headers,
    credentials: 'same-origin',
  })

  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new ApiError(data.error || `請求失敗 (${res.status})`, res.status, data)
  }
  return data as T
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  return `${(bytes / Math.pow(1024, i)).toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}
