import { ApiError, apiRequest } from '@/api/client'

export interface CapabilityMeta {
  id: string
  label: string
  description: string
  risk: 'low' | 'medium' | 'high' | string
}

export interface FileActionSpec {
  id: string
  label: string
  description?: string
  mime_patterns?: string[]
  input_schema?: Record<string, unknown>
}

export interface PreviewerSpec {
  id: string
  label: string
  entry: string
  mime_patterns?: string[]
  extensions?: string[]
}

export interface ScheduleSpec {
  id: string
  schedule: string
  label?: string
}

export interface PluginExtensionsSpec {
  hooks?: string[]
  sync_hooks?: string[]
  file_actions?: FileActionSpec[]
  previewers?: PreviewerSpec[]
  schedules?: ScheduleSpec[]
  webhooks?: string[]
}

export interface PluginStats {
  events_dispatched: number
  actions_invoked: number
  intercepts_run: number
  webhooks_handled: number
  errors_count: number
  last_ping_ms: number
  started_at?: string
}

export interface PluginView {
  id: string
  name: string
  version: string
  description?: string
  author?: string
  homepage?: string
  runtime: string
  dir: string
  enabled: boolean
  status: 'disabled' | 'running' | 'needs_approval' | 'error' | 'invalid' | string
  last_error?: string
  capabilities: CapabilityMeta[]
  approved_capabilities: string[]
  pending_capabilities: CapabilityMeta[]
  extensions: PluginExtensionsSpec
  config_schema?: Record<string, unknown>
  config: Record<string, unknown>
  stats: PluginStats
  updated_at?: string
}

export interface PluginLogEntry {
  timestamp: string
  level: string
  source: string
  message: string
  fields?: Record<string, unknown>
}

export interface AdminPluginsResponse {
  enabled: boolean
  plugins_dir: string
  plugins: PluginView[]
  message?: string
}

export interface PluginMutationResponse {
  message: string
  plugin: PluginView
}

export interface UIFileAction {
  plugin_id: string
  plugin_name: string
  action_id: string
  label: string
  description?: string
  mime_patterns?: string[]
  input_schema?: Record<string, unknown>
}

export interface UIPreviewer {
  plugin_id: string
  plugin_name: string
  previewer_id: string
  label: string
  entry_url: string
  mime_patterns?: string[]
  extensions?: string[]
}

export interface PluginsUIManifest {
  file_actions: UIFileAction[]
  previewers: UIPreviewer[]
}

export function listAdminPlugins() {
  return apiRequest<AdminPluginsResponse>('/api/v1/admin/plugins')
}

export function rescanAdminPlugins() {
  return apiRequest<AdminPluginsResponse>('/api/v1/admin/plugins/rescan', {
    method: 'POST',
  })
}

export function enableAdminPlugin(pluginId: string, approvedCapabilities: string[]) {
  return apiRequest<PluginMutationResponse>(`/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/enable`, {
    method: 'POST',
    body: JSON.stringify({ approved_capabilities: approvedCapabilities }),
  })
}

export function disableAdminPlugin(pluginId: string) {
  return apiRequest<PluginMutationResponse>(`/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/disable`, {
    method: 'POST',
  })
}

export function updateAdminPluginConfig(pluginId: string, config: Record<string, unknown>) {
  return apiRequest<PluginMutationResponse>(`/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/config`, {
    method: 'PUT',
    body: JSON.stringify({ config }),
  })
}

export function reloadAdminPlugin(pluginId: string) {
  return apiRequest<PluginMutationResponse>(`/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/reload`, {
    method: 'POST',
  })
}

export function getAdminPluginLogs(pluginId: string, limit = 200) {
  return apiRequest<{ plugin_id: string; logs: PluginLogEntry[] }>(
    `/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/logs?limit=${limit}`,
  )
}

export function pingAdminPlugin(pluginId: string) {
  return apiRequest<{ ok: boolean; latency_ms: number; plugin: PluginView }>(
    `/api/v1/admin/plugins/${encodeURIComponent(pluginId)}/ping`,
    { method: 'POST' },
  )
}

export async function installAdminPluginZip(file: File): Promise<PluginMutationResponse> {
  const csrf = document.cookie
    .split('; ')
    .find((row) => row.startsWith('mycloud_csrf='))
    ?.split('=')[1]
  const form = new FormData()
  form.append('file', file)
  const headers: Record<string, string> = {}
  if (csrf) {
    headers['X-CSRF-Token'] = decodeURIComponent(csrf)
  }
  const res = await fetch('/api/v1/admin/plugins/install', {
    method: 'POST',
    headers,
    body: form,
    credentials: 'same-origin',
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new ApiError(data.error || `上傳安裝失敗 (${res.status})`, res.status, data)
  }
  return data as PluginMutationResponse
}

export function uninstallAdminPlugin(pluginId: string) {
  return apiRequest<{ message: string }>(`/api/v1/admin/plugins/${encodeURIComponent(pluginId)}`, {
    method: 'DELETE',
  })
}

export function getPluginsUIManifest() {
  return apiRequest<PluginsUIManifest>('/api/v1/plugins/ui-manifest')
}

export function invokePluginAction(
  pluginId: string,
  actionId: string,
  payload: { file_id?: string; drive_id?: string; input?: Record<string, unknown> },
) {
  return apiRequest<{ ok: boolean; message?: string; data?: Record<string, unknown> }>(
    `/api/v1/plugins/${encodeURIComponent(pluginId)}/actions/${encodeURIComponent(actionId)}`,
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
}

/** 判斷檔案是否符合插件宣告的 MIME 模式（支援 image/*、*、或完整 MIME）。 */
export function matchesMimePatterns(mime: string | undefined, patterns?: string[]): boolean {
  if (!patterns || patterns.length === 0) return true
  const m = (mime || '').toLowerCase()
  for (const raw of patterns) {
    const p = raw.trim().toLowerCase()
    if (!p || p === '*' || p === '*/*') return true
    if (p.endsWith('/*')) {
      if (m.startsWith(p.slice(0, -1))) return true
    } else if (m === p) {
      return true
    }
  }
  return false
}

/** 判斷檔案是否符合第三方預覽器的副檔名或 MIME 規則。 */
export function matchesPreviewer(file: { name: string; mime_type?: string }, pv: UIPreviewer): boolean {
  const lowerName = (file.name || '').toLowerCase()
  if (pv.extensions && pv.extensions.length > 0) {
    for (const ext of pv.extensions) {
      const normalized = ext.startsWith('.') ? ext.toLowerCase() : '.' + ext.toLowerCase()
      if (lowerName.endsWith(normalized)) return true
    }
  }
  if (pv.mime_patterns && pv.mime_patterns.length > 0) {
    return matchesMimePatterns(file.mime_type, pv.mime_patterns)
  }
  return false
}
