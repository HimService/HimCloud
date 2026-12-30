/**
 * 回復原廠設定（Factory Reset）表單驗證與請求組裝模組
 * 獨立於 UI 元件外，確保驗證規則可被重用並支援單元測試。
 */

export const FACTORY_RESET_CONFIRM_WORD = 'RESET'
export const TOTP_CODE_LENGTH = 6

export interface FactoryResetFormState {
  confirmText: string
  password: string
  totpEnabled: boolean
  totpCode: string
}

export interface FactoryResetPayload {
  confirm: string
  password: string
  totp_code?: string
}

export interface FactoryResetValidationResult {
  valid: boolean
  reason: string
}

/**
 * 清理使用者輸入的 TOTP 驗證碼（移除空白與連字號），方便從驗證器複製貼上。
 */
export function normalizeTotpCode(raw: string): string {
  return raw.replace(/[\s-]+/g, '')
}

/**
 * 驗證回復原廠設定表單是否符合後端安全規範：
 * 1. 確認字詞必須精確為大寫 RESET
 * 2. 管理員目前密碼不可為空白
 * 3. 若管理員已啟用 2FA，須填入 6 位數驗證碼
 */
export function validateFactoryResetForm(state: FactoryResetFormState): FactoryResetValidationResult {
  if (state.confirmText.trim() !== FACTORY_RESET_CONFIRM_WORD) {
    return {
      valid: false,
      reason: `請輸入大寫「${FACTORY_RESET_CONFIRM_WORD}」以確認回復原廠設定`,
    }
  }
  if (state.password.trim() === '') {
    return {
      valid: false,
      reason: '請輸入管理員目前密碼以驗證身分',
    }
  }
  if (state.totpEnabled) {
    const code = normalizeTotpCode(state.totpCode)
    if (!/^\d{6}$/.test(code)) {
      return {
        valid: false,
        reason: `請輸入 ${TOTP_CODE_LENGTH} 位數雙因素驗證碼（2FA）`,
      }
    }
  }
  return { valid: true, reason: '' }
}

/**
 * 組裝送往 POST /api/v1/admin/factory-reset 的請求酬載。
 */
export function buildFactoryResetPayload(state: FactoryResetFormState): FactoryResetPayload {
  const payload: FactoryResetPayload = {
    confirm: state.confirmText.trim(),
    password: state.password,
  }
  const normalizedCode = normalizeTotpCode(state.totpCode)
  if (state.totpEnabled || normalizedCode.length > 0) {
    payload.totp_code = normalizedCode
  }
  return payload
}
