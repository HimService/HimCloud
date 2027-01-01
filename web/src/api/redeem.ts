/**
 * 空間／方案兌換碼 API 封裝模組。
 * 集中管理後台簽發／查詢／撤銷／全站明細與前台使用者兌換與權益摘要端點。
 */

import { apiRequest } from '@/api/client'
import type {
  CreateRedeemCodePayload,
  RedeemCodeItem,
  RedeemRecordItem,
  UserRedeemSummary,
} from '@/utils/redeemCodes'
import { normalizeRedeemCodeInput } from '@/utils/redeemCodes'

/**
 * 取得所有空間／方案兌換碼清單（需管理員權限）。
 */
export async function listAdminRedeemCodes(): Promise<RedeemCodeItem[]> {
  const res = await apiRequest<{ redeem_codes?: RedeemCodeItem[] }>('/api/v1/admin/redeem-codes')
  return res.redeem_codes || []
}

/**
 * 取得全站使用者的兌換明細紀錄（需管理員權限）。
 */
export async function listAdminRedeemRecords(): Promise<RedeemRecordItem[]> {
  const res = await apiRequest<{ records?: RedeemRecordItem[] }>('/api/v1/admin/redeem-records')
  return res.records || []
}

/**
 * 管理員簽發新的空間加成或方案升級兌換碼（支援領取期限與權益時效）。
 */
export async function createAdminRedeemCode(payload: CreateRedeemCodePayload): Promise<RedeemCodeItem> {
  const res = await apiRequest<{ redeem_code: RedeemCodeItem }>('/api/v1/admin/redeem-codes', {
    method: 'POST',
    body: JSON.stringify({
      code: normalizeRedeemCodeInput(payload.code),
      kind: payload.kind,
      bonus_gb: payload.kind === 'quota_bonus_gb' ? payload.bonus_gb : 0,
      plan_id: payload.kind === 'plan_upgrade' ? payload.plan_id.trim() : '',
      max_uses: payload.max_uses,
      expires_in_days: payload.expires_in_days,
      benefit_days: payload.benefit_days,
      note: payload.note.trim(),
    }),
  })
  return res.redeem_code
}

/**
 * 管理員永久撤銷指定兌換碼。
 */
export async function revokeAdminRedeemCode(id: string): Promise<void> {
  await apiRequest(`/api/v1/admin/redeem-codes/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

/**
 * 一般使用者兌換空間或方案序號，空間加成時可指定目標個人硬碟 ID。
 */
export async function redeemCode(rawCode: string, driveId?: string): Promise<string> {
  const code = normalizeRedeemCodeInput(rawCode)
  const res = await apiRequest<{ message?: string }>('/api/v1/redeem', {
    method: 'POST',
    body: JSON.stringify({
      code,
      drive_id: (driveId || '').trim() || undefined,
    }),
  })
  return res.message || '兌換成功'
}

/**
 * 取得目前使用者的空間額度拆解（永久 vs 暫時）、方案狀態與兌換明細。
 */
export async function getMyRedeemSummary(): Promise<UserRedeemSummary> {
  return apiRequest<UserRedeemSummary>('/api/v1/me/redeem-summary')
}

/**
 * 查詢公開功能開關，確認兌換碼系統目前是否啟用。
 */
export async function fetchRedeemFeatureEnabled(): Promise<boolean> {
  const res = await apiRequest<{ features?: { redeem_enabled?: boolean } }>('/api/v1/public/features')
  return Boolean(res.features?.redeem_enabled)
}
