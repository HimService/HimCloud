/**
 * 行動端全域常數與預設設定（避免於業務邏輯散落魔術數字）
 */
export const MOBILE_CONFIG = {
  /** 預設分片上傳大小（2 MiB，兼顧行動網路穩定性、原生傳輸記憶體與 Cloudflare 免費方案限制） */
  DEFAULT_CHUNK_SIZE_BYTES: 2 * 1024 * 1024,
  /** 短效上傳憑證主動續簽門檻（3.5 分鐘，低於伺服器 5 分鐘有效期限） */
  UPLOAD_TOKEN_REFRESH_MS: 210_000,
  /** 行動端純文字預覽上限（1 MiB） */
  MAX_TEXT_PREVIEW_BYTES: 1024 * 1024,
  /** 上傳完成背景校驗輪詢間隔（毫秒） */
  UPLOAD_POLL_INTERVAL_MS: 1_200,
  /** 上傳完成背景校驗最大輪詢次數 */
  UPLOAD_POLL_MAX_ATTEMPTS: 120,
  /** 行動端向 Panel 申請 API Key 時請求的權限範圍 */
  DEFAULT_API_KEY_SCOPES: ['read', 'write', 'sync'] as const,
  /** 本機儲存鍵值命名空間 */
  STORAGE_KEYS: {
    SERVERS: 'mycloud.mobile.servers.v1',
    ACTIVE_SERVER_ID: 'mycloud.mobile.active_server_id.v1',
    SETTINGS: 'mycloud.mobile.settings.v1',
    BACKUP_LEDGER: 'mycloud.mobile.photo_backup_ledger.v1',
    OFFLINE_CACHE: 'mycloud.mobile.offline_cache.v1',
  },
} as const
