import type {
  AdminFeatureDefinition,
  AdminFeatureKey,
  FeatureCategoryKey,
  FeatureModuleStatus,
  FeatureSectionKey,
  FeatureSettings,
} from '@/types/adminFeatures'

/**
 * 功能分類顯示名稱對照表（供總覽頁分組使用）。
 */
export const FEATURE_CATEGORY_LABELS: Record<FeatureCategoryKey, string> = {
  access: '帳號、註冊與安全協議',
  storage: '下載、儲存與資料可靠性',
  integrations: '通知、體驗與外部整合',
  operations: '郵件、監控與邊緣防護',
}

/**
 * 建立完整的 FeatureSettings 預設值，避免後端回傳缺少選用區塊時造成讀取例外。
 */
export function createDefaultFeatureSettings(): FeatureSettings {
  return {
    registration: {
      enabled: false,
      require_invite: true,
      default_plan_id: 'plan-free',
      auto_create_drive: true,
      allowed_email_domains: [],
      blocked_email_domains: [],
    },
    remote_download: {
      enabled: false,
      max_file_size_mb: 2048,
      max_concurrent_per_user: 2,
      timeout_seconds: 600,
      allowed_domains: [],
      blocked_domains: [],
      block_private_ip: true,
      batch_enabled: true,
      allow_custom_headers: false,
    },
    smtp: {
      enabled: false,
      host: '',
      port: 587,
      username: '',
      password: '',
      from: '',
      use_tls: false,
      use_starttls: true,
      public_base_url: '',
    },
    security: {
      password_reset_enabled: false,
      instant_upload_enabled: true,
      webdav_enabled: true,
      s3_enabled: true,
      s3_sigv4_enabled: false,
    },
    metrics: {
      enabled: false,
      bearer_token: '',
    },
    integrity: {
      scrub_enabled: false,
      scrub_interval_hours: 168,
      orphan_gc_enabled: false,
      orphan_gc_grace_hours: 24,
    },
    notifications: {
      quota_alert_enabled: false,
      quota_warn_percent: 80,
      quota_crit_percent: 95,
      event_webhook_enabled: false,
      telegram_bot_token: '',
      telegram_chat_id: '',
      generic_webhook_url: '',
      notify_on_request_upload: true,
      notify_on_node_offline: true,
      notify_on_integrity_error: true,
    },
    redeem: {
      enabled: false,
    },
    search: {
      tags_enabled: true,
      fts_enabled: true,
    },
    ui: {
      i18n_enabled: true,
      default_locale: 'zh-TW',
      pwa_enabled: true,
    },
    auth: {
      oidc_enabled: false,
      oidc_provider_name: 'SSO 單一登入',
      oidc_issuer_url: '',
      oidc_client_id: '',
      oidc_client_secret: '',
      oidc_auto_register: false,
      passkey_enabled: false,
      passkey_rp_id: '',
      passkey_rp_origin: '',
    },
    shares: {
      watermark_enabled: false,
      default_watermark_text: 'MyCloud 機密預覽',
    },
    media: {
      webp_enabled: true,
      ffmpeg_enabled: false,
      ffmpeg_path: 'ffmpeg',
      hls_transcode_enabled: false,
    },
    integrations: {
      wopi_enabled: false,
      wopi_server_url: '',
      clamav_enabled: false,
      clamav_addr: '127.0.0.1:3310',
      clamav_quarantine_on_detect: true,
      aria2_enabled: false,
      aria2_rpc_url: '',
      aria2_secret: '',
    },
    storage: {
      at_rest_encryption_enabled: false,
      replication_enabled: false,
      replication_factor: 2,
      external_s3_enabled: false,
      external_s3_endpoint: '',
      external_s3_bucket: '',
      external_s3_region: 'auto',
      external_s3_access_key: '',
      external_s3_secret_key: '',
    },
    cloudflare: {
      trust_local_cloudflared: false,
      trust_cloudflare_cidrs: false,
      extra_trusted_proxies: [],
      turnstile_enabled: false,
      turnstile_site_key: '',
      turnstile_secret_key: '',
      turnstile_protect_login: false,
      turnstile_protect_register: true,
      turnstile_protect_forgot: true,
      turnstile_protect_share: false,
    },
    application_api: {
      enabled: false,
      public_docs_enabled: false,
      rate_limit_per_minute: 120,
      require_ip_whitelist: false,
    },
  }
}

/**
 * 將後端回傳的設定物件與預設值做淺層分區合併，確保每個子區塊皆存在且為完整結構。
 */
export function normalizeFeatureSettings(raw?: Partial<FeatureSettings> | null): FeatureSettings {
  const defaults = createDefaultFeatureSettings()
  if (!raw) return defaults

  return {
    registration: { ...defaults.registration, ...(raw.registration || {}) },
    remote_download: { ...defaults.remote_download, ...(raw.remote_download || {}) },
    smtp: { ...defaults.smtp, ...(raw.smtp || {}) },
    security: { ...defaults.security, ...(raw.security || {}) },
    metrics: { ...defaults.metrics, ...(raw.metrics || {}) },
    integrity: { ...defaults.integrity, ...(raw.integrity || {}) },
    notifications: { ...defaults.notifications, ...(raw.notifications || {}) },
    redeem: { ...defaults.redeem, ...(raw.redeem || {}) },
    search: { ...defaults.search, ...(raw.search || {}) },
    ui: { ...defaults.ui, ...(raw.ui || {}) },
    auth: { ...defaults.auth, ...(raw.auth || {}) },
    shares: { ...defaults.shares, ...(raw.shares || {}) },
    media: { ...defaults.media, ...(raw.media || {}) },
    integrations: { ...defaults.integrations, ...(raw.integrations || {}) },
    storage: { ...defaults.storage, ...(raw.storage || {}) },
    cloudflare: { ...defaults.cloudflare, ...(raw.cloudflare || {}) },
    application_api: { ...defaults.application_api, ...(raw.application_api || {}) },
  }
}

/**
 * 深拷貝 FeatureSettings，避免表單編輯直接污染基準快照。
 */
export function cloneFeatureSettings(settings: FeatureSettings): FeatureSettings {
  return JSON.parse(JSON.stringify(settings)) as FeatureSettings
}

/**
 * 僅將指定區塊（sectionKeys）從本地草稿合併到最新伺服器設定中。
 * 用於各子頁面獨立保存時，避免意外覆蓋其他分頁或管理員剛修改的其他功能設定。
 */
export function mergeFeatureSlice(
  baseSettings: FeatureSettings,
  draftSettings: FeatureSettings,
  sectionKeys: readonly FeatureSectionKey[],
): FeatureSettings {
  const merged = cloneFeatureSettings(normalizeFeatureSettings(baseSettings))
  const normalizedDraft = normalizeFeatureSettings(draftSettings)

  for (const key of sectionKeys) {
    // 每個 sectionKey 皆對應 FeatureSettings 的同型別頂層區塊，透過深拷貝避免參考共用
    ;(merged as Record<FeatureSectionKey, unknown>)[key] = JSON.parse(
      JSON.stringify(normalizedDraft[key]),
    )
  }

  return merged
}

/**
 * 依指定區塊比較本地草稿與已儲存基準是否有差異，用於判斷是否顯示「未儲存變更」。
 */
export function hasFeatureSliceChanges(
  savedSettings: FeatureSettings,
  draftSettings: FeatureSettings,
  sectionKeys: readonly FeatureSectionKey[],
): boolean {
  const normalizedSaved = normalizeFeatureSettings(savedSettings)
  const normalizedDraft = normalizeFeatureSettings(draftSettings)

  return sectionKeys.some(
    (key) => JSON.stringify(normalizedSaved[key]) !== JSON.stringify(normalizedDraft[key]),
  )
}

/**
 * 將逗號或空白分隔的文字轉為乾淨字串陣列。
 */
export function parseDelimitedList(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

/**
 * 將字串陣列格式化為以逗號與空白分隔的單行文字。
 */
export function formatDelimitedList(list?: string[] | null): string {
  return (list || []).join(', ')
}

function summarizeBooleanGroup(
  enabledCount: number,
  totalCount: number,
): { status: FeatureModuleStatus; statusLabel: string } {
  if (enabledCount <= 0) {
    return { status: 'disabled', statusLabel: '未啟用' }
  }
  if (enabledCount >= totalCount) {
    return { status: 'enabled', statusLabel: '已啟用' }
  }
  return { status: 'partial', statusLabel: `部分啟用 (${enabledCount}/${totalCount})` }
}

/**
 * 管理員功能模組註冊表（設定檔驅動）。
 * 新增功能子頁時只需在此註冊並對應元件，總覽頁與子頁路由即可自動支援。
 */
export const ADMIN_FEATURE_DEFINITIONS: readonly AdminFeatureDefinition[] = [
  {
    key: 'registration',
    title: '自助註冊與邀請碼',
    description: '控制訪客自助註冊流程、預設儲存方案、Email 網域規則與邀請碼簽發管理。',
    category: 'access',
    sectionKeys: ['registration'],
    summarize: (s) => {
      const reg = s.registration
      const highlights: string[] = [
        reg.require_invite ? '需填寫邀請碼' : '免邀請碼即可註冊',
        reg.auto_create_drive ? '註冊後自動建立預設硬碟' : '不自動建立硬碟',
      ]
      if (reg.allowed_email_domains.length > 0) {
        highlights.push(`Email 白名單：${reg.allowed_email_domains.length} 個網域`)
      } else if (reg.blocked_email_domains.length > 0) {
        highlights.push(`Email 黑名單：${reg.blocked_email_domains.length} 個網域`)
      } else {
        highlights.push(`預設方案：${reg.default_plan_id || '未指定'}`)
      }
      return {
        status: reg.enabled ? 'enabled' : 'disabled',
        statusLabel: reg.enabled ? '已開放' : '已關閉',
        highlights,
      }
    },
  },
  {
    key: 'remote-download',
    title: '離線下載限制',
    description: '管理背景代抓 HTTP/HTTPS 檔案的容量、併發數、逾時、SSRF 防護與網域限制。',
    category: 'storage',
    sectionKeys: ['remote_download'],
    summarize: (s) => {
      const rdl = s.remote_download
      const sizeText = rdl.max_file_size_mb > 0 ? `${rdl.max_file_size_mb} MiB` : '依方案上限'
      return {
        status: rdl.enabled ? 'enabled' : 'disabled',
        statusLabel: rdl.enabled ? '已啟用' : '未啟用',
        highlights: [
          `單檔上限 ${sizeText} · 併發 ${rdl.max_concurrent_per_user} 任務`,
          `逾時 ${rdl.timeout_seconds} 秒 · ${rdl.block_private_ip ? 'SSRF 防護開啟' : 'SSRF 防護關閉'}`,
          `批次貼上：${rdl.batch_enabled ? '允許' : '關閉'} · 自訂 Header：${rdl.allow_custom_headers ? '允許' : '關閉'}`,
        ],
      }
    },
  },
  {
    key: 'security',
    title: '系統安全與協議',
    description: '控管同節點 SHA-256 秒傳、密碼重設、WebDAV 掛載與 S3 / SigV4 物件介面。',
    category: 'access',
    sectionKeys: ['security'],
    summarize: (s) => {
      const sec = s.security
      const flags = [
        { on: sec.instant_upload_enabled, label: 'SHA-256 秒傳' },
        { on: sec.password_reset_enabled, label: '郵件重設密碼' },
        { on: sec.webdav_enabled, label: 'WebDAV' },
        { on: sec.s3_enabled, label: 'S3 介面' },
        { on: sec.s3_sigv4_enabled, label: 'S3 SigV4' },
      ]
      const activeLabels = flags.filter((f) => f.on).map((f) => f.label)
      const { status, statusLabel } = summarizeBooleanGroup(activeLabels.length, flags.length)
      return {
        status,
        statusLabel,
        highlights: [
          activeLabels.length > 0 ? `已開啟：${activeLabels.join('、')}` : '目前所有安全與協議項目皆關閉',
          `共 ${activeLabels.length} / ${flags.length} 項啟用中`,
        ],
      }
    },
  },
  {
    key: 'storage',
    title: '進階儲存與資料可靠性',
    description: '管理 Node 靜態加密、多節點副本同步、Bit-Rot 巡檢、孤兒物件 GC 與外部 S3/R2。',
    category: 'storage',
    sectionKeys: ['storage', 'integrity'],
    summarize: (s) => {
      const flags = [
        { on: s.storage.at_rest_encryption_enabled, label: '靜態加密' },
        { on: s.storage.replication_enabled, label: `副本同步 (x${s.storage.replication_factor})` },
        { on: s.integrity.scrub_enabled, label: `Bit-Rot 巡檢 (${s.integrity.scrub_interval_hours}h)` },
        { on: s.integrity.orphan_gc_enabled, label: `孤兒 GC (${s.integrity.orphan_gc_grace_hours}h)` },
        { on: s.storage.external_s3_enabled, label: '外部 S3/R2' },
      ]
      const activeLabels = flags.filter((f) => f.on).map((f) => f.label)
      const { status, statusLabel } = summarizeBooleanGroup(activeLabels.length, flags.length)
      const highlights: string[] = [
        activeLabels.length > 0 ? `已開啟：${activeLabels.join('、')}` : '目前皆使用標準單節點本地儲存模式',
      ]
      if (s.storage.external_s3_enabled) {
        highlights.push(
          s.storage.external_s3_bucket
            ? `外部 Bucket：${s.storage.external_s3_bucket}`
            : '外部 S3 尚未填寫 Bucket',
        )
      }
      return { status, statusLabel, highlights }
    },
  },
  {
    key: 'notifications',
    title: '通知與事件提醒',
    description: '設定配額預警通知（80%/95%）以及 Telegram Bot 與通用 Webhook 事件推播。',
    category: 'integrations',
    sectionKeys: ['notifications'],
    summarize: (s) => {
      const n = s.notifications
      const enabledCount = Number(n.quota_alert_enabled) + Number(n.event_webhook_enabled)
      const { status, statusLabel } = summarizeBooleanGroup(enabledCount, 2)
      const highlights: string[] = [
        n.quota_alert_enabled
          ? `配額預警：${n.quota_warn_percent}% / ${n.quota_crit_percent}%`
          : '配額預警：關閉',
        n.event_webhook_enabled
          ? `事件推播：${n.telegram_chat_id || n.has_telegram_token ? 'Telegram' : ''}${
              (n.telegram_chat_id || n.has_telegram_token) && n.generic_webhook_url ? ' + ' : ''
            }${n.generic_webhook_url ? 'Webhook' : ''}` || '事件推播：尚未設定通道'
          : '事件推播：關閉',
      ]
      return { status, statusLabel, highlights }
    },
  },
  {
    key: 'auth',
    title: '進階認證（OIDC / Passkey）',
    description: '設定 OIDC / OAuth2 單一登入提供者與 WebAuthn Passkey 無密碼登入。',
    category: 'access',
    sectionKeys: ['auth'],
    summarize: (s) => {
      const a = s.auth
      const enabledCount = Number(a.oidc_enabled) + Number(a.passkey_enabled)
      const { status, statusLabel } = summarizeBooleanGroup(enabledCount, 2)
      return {
        status,
        statusLabel,
        highlights: [
          a.oidc_enabled
            ? `OIDC：${a.oidc_provider_name || '已啟用'}${a.oidc_issuer_url ? '' : '（未填 Issuer）'}`
            : 'OIDC 單一登入：關閉',
          a.passkey_enabled ? 'WebAuthn Passkey：已啟用' : 'WebAuthn Passkey：關閉',
        ],
      }
    },
  },
  {
    key: 'experience',
    title: '搜尋、介面、分享與兌換碼',
    description: '控管檔案標籤、FTS5 全文檢索、多語系、PWA、分享浮水印與空間兌換碼系統。',
    category: 'integrations',
    sectionKeys: ['search', 'ui', 'shares', 'redeem'],
    summarize: (s) => {
      const flags = [
        { on: s.search.tags_enabled, label: '檔案標籤' },
        { on: s.search.fts_enabled, label: 'FTS5 檢索' },
        { on: s.ui.i18n_enabled, label: '多語系' },
        { on: s.ui.pwa_enabled, label: 'PWA' },
        { on: s.shares.watermark_enabled, label: '分享浮水印' },
        { on: s.redeem.enabled, label: '兌換碼' },
      ]
      const activeLabels = flags.filter((f) => f.on).map((f) => f.label)
      const { status, statusLabel } = summarizeBooleanGroup(activeLabels.length, flags.length)
      return {
        status,
        statusLabel,
        highlights: [
          activeLabels.length > 0 ? `已開啟：${activeLabels.join('、')}` : '所有介面與擴充體驗項目皆關閉',
          `共 ${activeLabels.length} / ${flags.length} 項啟用中`,
        ],
      }
    },
  },
  {
    key: 'integrations',
    title: '媒體與外部外掛整合',
    description: '設定 WebP 縮圖、FFmpeg 轉碼、WOPI Office 協作、ClamAV 掃毒與 aria2 RPC。',
    category: 'integrations',
    sectionKeys: ['media', 'integrations'],
    summarize: (s) => {
      const flags = [
        { on: s.media.webp_enabled, label: 'WebP 縮圖' },
        { on: s.media.ffmpeg_enabled, label: 'FFmpeg' },
        { on: s.integrations.wopi_enabled, label: 'WOPI Office' },
        { on: s.integrations.clamav_enabled, label: 'ClamAV 掃毒' },
        { on: s.integrations.aria2_enabled, label: 'aria2 RPC' },
      ]
      const activeLabels = flags.filter((f) => f.on).map((f) => f.label)
      const { status, statusLabel } = summarizeBooleanGroup(activeLabels.length, flags.length)
      return {
        status,
        statusLabel,
        highlights: [
          activeLabels.length > 0 ? `已開啟：${activeLabels.join('、')}` : '未啟用任何媒體或外部外掛',
          `共 ${activeLabels.length} / ${flags.length} 項啟用中`,
        ],
      }
    },
  },
  {
    key: 'smtp',
    title: 'SMTP 外寄郵件',
    description: '設定外寄郵件伺服器、TLS 加密與寄件者位址，並支援直接寄送測試信。',
    category: 'operations',
    sectionKeys: ['smtp'],
    summarize: (s) => {
      const smtp = s.smtp
      const tlsMode = smtp.use_tls ? 'TLS/SMTPS' : smtp.use_starttls ? 'STARTTLS' : '未加密'
      return {
        status: smtp.enabled ? 'enabled' : 'disabled',
        statusLabel: smtp.enabled ? '已啟用' : '未啟用',
        highlights: [
          smtp.host ? `主機：${smtp.host}:${smtp.port}` : '尚未設定 SMTP 主機',
          `傳輸模式：${tlsMode} · 密碼：${smtp.has_password ? '已設定' : '未設定'}`,
        ],
      }
    },
  },
  {
    key: 'metrics',
    title: 'Prometheus 監控端點',
    description: '控制 GET /metrics 指標輸出與選用的 Bearer Token 存取保護。',
    category: 'operations',
    sectionKeys: ['metrics'],
    summarize: (s) => {
      const m = s.metrics
      return {
        status: m.enabled ? 'enabled' : 'disabled',
        statusLabel: m.enabled ? '已啟用' : '未啟用',
        highlights: [
          m.enabled ? '端點路徑：GET /metrics' : '端點目前不對外回應',
          m.has_token ? '已設定 Bearer Token 保護' : '未設定 Token（建議搭配防火牆或設定 Token）',
        ],
      }
    },
  },
  {
    key: 'cloudflare',
    title: 'Cloudflare 隧道與防護',
    description: '管理真實 IP 受信任代理、Turnstile 人機驗證與即時 CF 隧道合規診斷。',
    category: 'operations',
    sectionKeys: ['cloudflare'],
    summarize: (s) => {
      const cf = s.cloudflare
      const proxyActive =
        cf.trust_local_cloudflared || cf.trust_cloudflare_cidrs || cf.extra_trusted_proxies.length > 0
      const enabledCount = Number(proxyActive) + Number(cf.turnstile_enabled)
      const { status, statusLabel } = summarizeBooleanGroup(enabledCount, 2)
      const protectedPages = [
        cf.turnstile_protect_register ? '註冊' : '',
        cf.turnstile_protect_forgot ? '忘記密碼' : '',
        cf.turnstile_protect_share ? '分享頁' : '',
        cf.turnstile_protect_login ? '登入' : '',
      ].filter(Boolean)

      return {
        status,
        statusLabel,
        highlights: [
          proxyActive
            ? `受信任代理：${cf.trust_local_cloudflared ? '本機 ' : ''}${cf.trust_cloudflare_cidrs ? 'CF網段 ' : ''}${
                cf.extra_trusted_proxies.length > 0 ? `+${cf.extra_trusted_proxies.length}自訂` : ''
              }`.trim()
            : '受信任代理：未啟用',
          cf.turnstile_enabled
            ? `Turnstile 已啟用（${protectedPages.length > 0 ? protectedPages.join('、') : '未勾選頁面'}）`
            : 'Turnstile 人機驗證：關閉',
        ],
      }
    },
  },
] as const

const FEATURE_MAP = new Map<string, AdminFeatureDefinition>(
  ADMIN_FEATURE_DEFINITIONS.map((def) => [def.key, def]),
)

/**
 * 依路由參數查詢對應的功能模組定義；若不合法則回傳 undefined。
 */
export function getAdminFeatureDefinition(key: string): AdminFeatureDefinition | undefined {
  return FEATURE_MAP.get(key)
}

/**
 * 驗證是否為受支援的功能模組識別碼。
 */
export function isValidAdminFeatureKey(key: string): key is AdminFeatureKey {
  return FEATURE_MAP.has(key)
}
