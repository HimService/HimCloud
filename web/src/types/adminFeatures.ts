/**
 * 管理員功能開關與限制中心的共用型別定義。
 * 與後端 `/api/v1/admin/features` 回傳與接收的資料結構保持一致。
 */

export interface FeatureSettings {
  registration: {
    enabled: boolean
    require_invite: boolean
    default_plan_id: string
    auto_create_drive: boolean
    allowed_email_domains: string[]
    blocked_email_domains: string[]
  }
  remote_download: {
    enabled: boolean
    max_file_size_mb: number
    max_concurrent_per_user: number
    timeout_seconds: number
    allowed_domains: string[]
    blocked_domains: string[]
    block_private_ip: boolean
    batch_enabled: boolean
    allow_custom_headers: boolean
  }
  smtp: {
    enabled: boolean
    host: string
    port: number
    username: string
    password?: string
    has_password?: boolean
    from: string
    use_tls: boolean
    use_starttls: boolean
    public_base_url: string
  }
  security: {
    password_reset_enabled: boolean
    instant_upload_enabled: boolean
    webdav_enabled: boolean
    s3_enabled: boolean
    s3_sigv4_enabled: boolean
  }
  metrics: {
    enabled: boolean
    bearer_token?: string
    has_token?: boolean
  }
  integrity: {
    scrub_enabled: boolean
    scrub_interval_hours: number
    orphan_gc_enabled: boolean
    orphan_gc_grace_hours: number
  }
  notifications: {
    quota_alert_enabled: boolean
    quota_warn_percent: number
    quota_crit_percent: number
    event_webhook_enabled: boolean
    telegram_bot_token?: string
    has_telegram_token?: boolean
    telegram_chat_id: string
    generic_webhook_url: string
    notify_on_request_upload: boolean
    notify_on_node_offline: boolean
    notify_on_integrity_error: boolean
  }
  redeem: {
    enabled: boolean
  }
  search: {
    tags_enabled: boolean
    fts_enabled: boolean
  }
  ui: {
    i18n_enabled: boolean
    default_locale: string
    pwa_enabled: boolean
  }
  auth: {
    oidc_enabled: boolean
    oidc_provider_name: string
    oidc_issuer_url: string
    oidc_client_id: string
    oidc_client_secret?: string
    has_oidc_client_secret?: boolean
    oidc_auto_register: boolean
    passkey_enabled: boolean
    passkey_rp_id: string
    passkey_rp_origin: string
  }
  shares: {
    watermark_enabled: boolean
    default_watermark_text: string
  }
  media: {
    webp_enabled: boolean
    ffmpeg_enabled: boolean
    ffmpeg_path: string
    hls_transcode_enabled: boolean
  }
  integrations: {
    wopi_enabled: boolean
    wopi_server_url: string
    clamav_enabled: boolean
    clamav_addr: string
    clamav_quarantine_on_detect: boolean
    aria2_enabled: boolean
    aria2_rpc_url: string
    aria2_secret?: string
    has_aria2_secret?: boolean
  }
  storage: {
    at_rest_encryption_enabled: boolean
    replication_enabled: boolean
    replication_factor: number
    external_s3_enabled: boolean
    external_s3_endpoint: string
    external_s3_bucket: string
    external_s3_region: string
    external_s3_access_key: string
    external_s3_secret_key?: string
    has_external_s3_secret?: boolean
  }
  cloudflare: {
    trust_local_cloudflared: boolean
    trust_cloudflare_cidrs: boolean
    extra_trusted_proxies: string[]
    turnstile_enabled: boolean
    turnstile_site_key: string
    turnstile_secret_key?: string
    has_turnstile_secret?: boolean
    turnstile_protect_login: boolean
    turnstile_protect_register: boolean
    turnstile_protect_forgot: boolean
    turnstile_protect_share: boolean
  }
  application_api: {
    enabled: boolean
    public_docs_enabled: boolean
    rate_limit_per_minute: number
    require_ip_whitelist: boolean
  }
}

export type FeatureSectionKey = keyof FeatureSettings

/**
 * 路由參數 `/admin/features/:featureKey` 支援的功能識別碼。
 */
export type AdminFeatureKey =
  | 'registration'
  | 'remote-download'
  | 'security'
  | 'storage'
  | 'notifications'
  | 'auth'
  | 'experience'
  | 'integrations'
  | 'smtp'
  | 'metrics'
  | 'cloudflare'

export type FeatureModuleStatus = 'enabled' | 'partial' | 'disabled'

export type FeatureCategoryKey = 'access' | 'storage' | 'integrations' | 'operations'

export interface FeatureSummarySnapshot {
  status: FeatureModuleStatus
  statusLabel: string
  /** 顯示在總覽卡片上的精簡資訊摘要（2~4 條） */
  highlights: string[]
}

export interface AdminFeatureDefinition {
  key: AdminFeatureKey
  title: string
  description: string
  category: FeatureCategoryKey
  /** 此功能頁面所負責保存的 FeatureSettings 頂層欄位清單 */
  sectionKeys: FeatureSectionKey[]
  /** 計算總覽頁顯示的啟用狀態與摘要資訊 */
  summarize: (settings: FeatureSettings) => FeatureSummarySnapshot
}

export interface CloudflareDiagnosticActionHint {
  type: 'trust_local_loopback' | 'add_trusted_proxy'
  value?: string
  label: string
}

export interface CloudflareDiagnosticReport {
  checked_at: string
  summary: 'healthy' | 'warning' | 'action_required'
  is_draft_preview?: boolean
  request: {
    remote_ip: string
    resolved_ip: string
    source_header: string
    via_cloudflare: boolean
    cf_ray?: string
    cf_country?: string
    trusted_proxy_hit: boolean
  }
  checks: Array<{
    id: string
    title: string
    status: 'pass' | 'warn' | 'fail'
    detail: string
    recommendation?: string
    action_hint?: CloudflareDiagnosticActionHint
  }>
}

export interface InviteItem {
  id: string
  code: string
  plan_id?: string
  max_uses: number
  used_count: number
  expires_at?: string
  revoked: boolean
}

export interface PlanItem {
  id: string
  name: string
  storage_limit_gb: number
}
