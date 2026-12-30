/**
 * 硬碟空間額度單位（TB / GB / MB）換算與驗證工具
 * 採用二進位進制（1 TB = 1024 GB、1 GB = 1024 MB、1 MB = 1024 * 1024 Bytes），
 * 與系統既有 formatBytes 及後端儲存計算方式保持一致。
 */

export const BYTES_PER_KB = 1024
export const BYTES_PER_MB = 1024 * 1024
export const BYTES_PER_GB = 1024 * 1024 * 1024
export const BYTES_PER_TB = 1024 * 1024 * 1024 * 1024

export const UNITS_PER_STEP = 1024
export const MIN_QUOTA_MB = 1
export const MIN_QUOTA_BYTES = MIN_QUOTA_MB * BYTES_PER_MB
// 避免超過 JavaScript Number.MAX_SAFE_INTEGER (約 8192 TB)，保留安全餘裕
export const MAX_QUOTA_TB = 1024
export const MAX_QUOTA_BYTES = MAX_QUOTA_TB * BYTES_PER_TB

export interface QuotaBreakdown {
  tb: number
  gb: number
  mb: number
}

export interface QuotaPreset {
  label: string
  bytes: number
}

export interface QuotaValidationResult {
  valid: boolean
  error?: string
  warning?: string
}

/** 常用額度快速預設清單（設定驅動，方便未來擴充或由設定檔覆寫） */
export const DEFAULT_QUOTA_PRESETS: readonly QuotaPreset[] = [
  { label: '512 MB', bytes: 512 * BYTES_PER_MB },
  { label: '5 GB', bytes: 5 * BYTES_PER_GB },
  { label: '20 GB', bytes: 20 * BYTES_PER_GB },
  { label: '100 GB', bytes: 100 * BYTES_PER_GB },
  { label: '500 GB', bytes: 500 * BYTES_PER_GB },
  { label: '1 TB', bytes: 1 * BYTES_PER_TB },
  { label: '2 TB', bytes: 2 * BYTES_PER_TB },
]

/** 將輸入數值正規化為非負整數，防止 NaN / Infinity / 負數污染計算 */
export function sanitizeUnitValue(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 0
  return Math.floor(value)
}

/**
 * 將位元組數拆解為 { tb, gb, mb }
 * 若原始值非整數 MB，四捨五入至最接近的 MB（若原始值 > 0 且四捨五入為 0 則保底為 1 MB）。
 */
export function splitBytesToQuota(bytes: number): QuotaBreakdown {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return { tb: 0, gb: 0, mb: 0 }
  }
  const totalMB = Math.max(MIN_QUOTA_MB, Math.round(bytes / BYTES_PER_MB))
  const mb = totalMB % UNITS_PER_STEP
  const totalGB = Math.floor(totalMB / UNITS_PER_STEP)
  const gb = totalGB % UNITS_PER_STEP
  const tb = Math.floor(totalGB / UNITS_PER_STEP)
  return { tb, gb, mb }
}

/**
 * 將 { tb, gb, mb } 換算為總位元組數
 * 允許各欄位輸入超過 1024 的值，會正確累加換算。
 */
export function combineQuotaToBytes(parts: QuotaBreakdown): number {
  const tb = sanitizeUnitValue(parts.tb)
  const gb = sanitizeUnitValue(parts.gb)
  const mb = sanitizeUnitValue(parts.mb)
  return tb * BYTES_PER_TB + gb * BYTES_PER_GB + mb * BYTES_PER_MB
}

/**
 * 將超過 1024 的 MB / GB 欄位自動進位整理成標準顯示格式
 */
export function normalizeQuotaBreakdown(parts: QuotaBreakdown): QuotaBreakdown {
  const totalMB =
    sanitizeUnitValue(parts.tb) * UNITS_PER_STEP * UNITS_PER_STEP +
    sanitizeUnitValue(parts.gb) * UNITS_PER_STEP +
    sanitizeUnitValue(parts.mb)

  if (totalMB <= 0) {
    return { tb: 0, gb: 0, mb: 0 }
  }

  const mb = totalMB % UNITS_PER_STEP
  const totalGB = Math.floor(totalMB / UNITS_PER_STEP)
  const gb = totalGB % UNITS_PER_STEP
  const tb = Math.floor(totalGB / UNITS_PER_STEP)
  return { tb, gb, mb }
}

/**
 * 檢查是否需要進位整理（例如使用者輸入 1536 MB 或 2048 GB）
 */
export function needsNormalization(parts: QuotaBreakdown): boolean {
  const gb = sanitizeUnitValue(parts.gb)
  const mb = sanitizeUnitValue(parts.mb)
  return mb >= UNITS_PER_STEP || gb >= UNITS_PER_STEP
}

/**
 * 驗證額度位元組數是否合法，並在使用者將額度調低至已用空間以下時提供警告
 */
export function validateQuotaBytes(
  bytes: number,
  options?: { minBytes?: number; maxBytes?: number; usedBytes?: number },
): QuotaValidationResult {
  const minBytes = options?.minBytes ?? MIN_QUOTA_BYTES
  const maxBytes = options?.maxBytes ?? MAX_QUOTA_BYTES
  const usedBytes = options?.usedBytes ?? 0

  if (!Number.isFinite(bytes) || bytes < minBytes) {
    return {
      valid: false,
      error: `額度必須大於或等於 ${MIN_QUOTA_MB} MB`,
    }
  }

  if (bytes > maxBytes) {
    return {
      valid: false,
      error: `單一硬碟額度不可超過 ${MAX_QUOTA_TB} TB`,
    }
  }

  if (usedBytes > 0 && bytes < usedBytes) {
    return {
      valid: true,
      warning: '新設定的額度低於目前已使用空間，儲存後此硬碟將無法再寫入新檔案，直到釋放空間或調高額度。',
    }
  }

  return { valid: true }
}

/**
 * 將 TB / GB / MB 組成精細的可讀明細字串（例如「1 TB 256 GB 512 MB」）
 */
export function formatQuotaDetail(parts: QuotaBreakdown): string {
  const normalized = normalizeQuotaBreakdown(parts)
  const segments: string[] = []
  if (normalized.tb > 0) segments.push(`${normalized.tb} TB`)
  if (normalized.gb > 0) segments.push(`${normalized.gb} GB`)
  if (normalized.mb > 0) segments.push(`${normalized.mb} MB`)
  return segments.length > 0 ? segments.join(' ') : '0 MB'
}
