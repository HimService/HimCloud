/**
 * 空間／方案兌換碼（Redeem Code）共用型別、驗證規則與狀態推斷工具。
 * 驗證邊界與後端 internal/panel/redeem/service.go 保持一致，避免前後端規則分歧。
 */

export type RedeemCodeKind = 'quota_bonus_gb' | 'plan_upgrade'

export type RedeemCodeStatus = 'active' | 'revoked' | 'expired' | 'exhausted'

export interface RedeemCodeItem {
  id: string
  code: string
  kind: RedeemCodeKind
  bonus_gb: number
  plan_id?: string
  max_uses: number
  used_count: number
  note?: string
  created_by: string
  expires_at?: string
  revoked: boolean
  created_at: string
}

export interface CreateRedeemCodePayload {
  code: string
  kind: RedeemCodeKind
  bonus_gb: number
  plan_id: string
  max_uses: number
  expires_in_days: number
  note: string
}

export const REDEEM_CODE_MIN_LENGTH = 4
export const REDEEM_CODE_MAX_LENGTH = 48

/**
 * 將使用者或管理員輸入的兌換碼去除前後空白並統一轉為大寫。
 */
export function normalizeRedeemCodeInput(raw: string): string {
  return (raw || '').trim().toUpperCase()
}

/**
 * 驗證管理員建立兌換碼的表單參數，回傳錯誤訊息；通過則回傳 null。
 */
export function validateCreateRedeemCode(payload: CreateRedeemCodePayload): string | null {
  if (payload.kind !== 'quota_bonus_gb' && payload.kind !== 'plan_upgrade') {
    return '兌換碼類型僅支援空間加成或方案升級'
  }

  const normalizedCode = normalizeRedeemCodeInput(payload.code)
  if (
    normalizedCode.length > 0 &&
    (normalizedCode.length < REDEEM_CODE_MIN_LENGTH || normalizedCode.length > REDEEM_CODE_MAX_LENGTH)
  ) {
    return `自訂兌換碼長度需介於 ${REDEEM_CODE_MIN_LENGTH} 至 ${REDEEM_CODE_MAX_LENGTH} 字元`
  }

  if (payload.kind === 'quota_bonus_gb') {
    if (!Number.isFinite(payload.bonus_gb) || payload.bonus_gb <= 0 || !Number.isInteger(payload.bonus_gb)) {
      return '空間加成兌換碼必須指定大於 0 的整數 GB 數值'
    }
  }

  if (payload.kind === 'plan_upgrade') {
    if (!(payload.plan_id || '').trim()) {
      return '方案升級兌換碼必須選擇目標方案'
    }
  }

  if (!Number.isFinite(payload.max_uses) || payload.max_uses < 0 || !Number.isInteger(payload.max_uses)) {
    return '可用次數上限必須為大於等於 0 的整數（0 代表不限次數）'
  }

  if (
    !Number.isFinite(payload.expires_in_days) ||
    payload.expires_in_days < 0 ||
    !Number.isInteger(payload.expires_in_days)
  ) {
    return '有效天數必須為大於等於 0 的整數（0 代表永久有效）'
  }

  return null
}

/**
 * 根據撤銷旗標、到期時間與使用次數，推斷兌換碼目前的實際可用狀態。
 */
export function getRedeemCodeStatus(
  item: Pick<RedeemCodeItem, 'revoked' | 'expires_at' | 'max_uses' | 'used_count'>,
  now: Date = new Date(),
): { status: RedeemCodeStatus; label: string } {
  if (item.revoked) {
    return { status: 'revoked', label: '已撤銷' }
  }
  if (item.expires_at) {
    const expMs = new Date(item.expires_at).getTime()
    if (!Number.isNaN(expMs) && expMs <= now.getTime()) {
      return { status: 'expired', label: '已過期' }
    }
  }
  if (item.max_uses > 0 && item.used_count >= item.max_uses) {
    return { status: 'exhausted', label: '已用完' }
  }
  return { status: 'active', label: '有效' }
}

/**
 * 將兌換碼的獎勵內容格式化為易讀文字。
 */
export function formatRedeemCodeBenefit(
  item: Pick<RedeemCodeItem, 'kind' | 'bonus_gb' | 'plan_id'>,
  planNameMap: Record<string, string> = {},
): string {
  if (item.kind === 'quota_bonus_gb') {
    return `空間加成 +${item.bonus_gb} GB`
  }
  if (item.kind === 'plan_upgrade') {
    const planLabel = (item.plan_id && planNameMap[item.plan_id]) || item.plan_id || '未指定方案'
    return `方案升級：${planLabel}`
  }
  return '未知類型'
}
