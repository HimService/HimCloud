import { computed, ref } from 'vue'
import { defineStore } from 'pinia'

/**
 * 確認對話框風險等級
 * - danger: 刪除、永久清除、停權、撤銷等破壞性操作（紅色警示）
 * - warning: 重置憑證、停用安全機制等高影響操作（琥珀色警示）
 * - info: 一般重要操作確認（藍色提示）
 */
export type ConfirmSeverity = 'danger' | 'warning' | 'info'

export interface ConfirmOptions {
  /** 對話框標題 */
  title: string
  /** 主要說明文字 */
  message: string
  /** 補充提示（例如目標名稱、影響範圍或不可還原警語） */
  detail?: string
  /** 確認按鈕顯示文字 */
  confirmText?: string
  /** 取消按鈕顯示文字 */
  cancelText?: string
  /** 風險等級，預設為 danger */
  severity?: ConfirmSeverity
  /** 若設定此欄位，使用者必須輸入完全相符的文字才能啟用確認按鈕 */
  requireText?: string
  /** 關鍵字輸入欄位的自訂提示文字 */
  requireTextLabel?: string
  /** 點擊背景遮罩時是否視為取消，預設為 true */
  closeOnBackdrop?: boolean
}

export interface NormalizedConfirmRequest {
  title: string
  message: string
  detail: string
  confirmText: string
  cancelText: string
  severity: ConfirmSeverity
  requireText: string
  requireTextLabel: string
  closeOnBackdrop: boolean
}

interface QueuedConfirmEntry {
  request: NormalizedConfirmRequest
  resolve: (accepted: boolean) => void
}

const DEFAULT_CANCEL_TEXT = '取消'
const DEFAULT_CONFIRM_TEXT_BY_SEVERITY: Record<ConfirmSeverity, string> = {
  danger: '確認刪除',
  warning: '確認執行',
  info: '確認',
}

/**
 * 將外部傳入的確認選項補齊預設值，避免呼叫端重複填寫樣板設定。
 */
export function normalizeConfirmOptions(options: ConfirmOptions): NormalizedConfirmRequest {
  const severity: ConfirmSeverity = options.severity ?? 'danger'
  const requireText = options.requireText ?? ''
  return {
    title: options.title,
    message: options.message,
    detail: options.detail ?? '',
    confirmText: options.confirmText ?? DEFAULT_CONFIRM_TEXT_BY_SEVERITY[severity],
    cancelText: options.cancelText ?? DEFAULT_CANCEL_TEXT,
    severity,
    requireText,
    requireTextLabel: options.requireTextLabel ?? (requireText ? `請輸入「${requireText}」以確認執行` : ''),
    closeOnBackdrop: options.closeOnBackdrop ?? requireText === '',
  }
}

/**
 * 全域危險操作二次確認 Store
 * 採用佇列機制確保多個並發確認請求依序呈現，不會遺失任何 Promise 解析。
 */
export const useConfirmStore = defineStore('confirm', () => {
  const activeEntry = ref<QueuedConfirmEntry | null>(null)
  const queue = ref<QueuedConfirmEntry[]>([])

  const current = computed<NormalizedConfirmRequest | null>(() => activeEntry.value?.request ?? null)
  const isOpen = computed<boolean>(() => activeEntry.value !== null)

  function showNextIfIdle() {
    if (activeEntry.value !== null) return
    const next = queue.value.shift() ?? null
    activeEntry.value = next
  }

  /**
   * 顯示二次確認對話框並回傳使用者決定（true = 確認、false = 取消）。
   */
  function confirm(options: ConfirmOptions): Promise<boolean> {
    const request = normalizeConfirmOptions(options)
    return new Promise<boolean>((resolve) => {
      queue.value.push({ request, resolve })
      showNextIfIdle()
    })
  }

  /**
   * 結束目前顯示中的確認請求，並自動推進下一個佇列項目。
   */
  function resolveCurrent(accepted: boolean) {
    const entry = activeEntry.value
    if (!entry) return
    activeEntry.value = null
    entry.resolve(accepted)
    showNextIfIdle()
  }

  /**
   * 取消目前與佇列中所有未決的確認請求（例如頁面切換或元件卸載保護）。
   */
  function cancelAll() {
    const pending: QueuedConfirmEntry[] = []
    if (activeEntry.value) {
      pending.push(activeEntry.value)
      activeEntry.value = null
    }
    if (queue.value.length > 0) {
      pending.push(...queue.value.splice(0, queue.value.length))
    }
    for (const entry of pending) {
      entry.resolve(false)
    }
  }

  return {
    current,
    isOpen,
    confirm,
    resolveCurrent,
    cancelAll,
  }
})
