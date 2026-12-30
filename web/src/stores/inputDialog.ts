import { computed, ref } from 'vue'
import { defineStore } from 'pinia'

export type InputDialogType = 'text' | 'password'

export interface InputDialogOptions {
  /** 對話框標題 */
  title: string
  /** 說明文字 */
  message?: string
  /** 預設輸入值 */
  initialValue?: string
  /** 輸入欄提示字 */
  placeholder?: string
  /** 輸入型別，預設 text */
  inputType?: InputDialogType
  /** 是否要求再次輸入確認（常用於 E2EE 加密密碼） */
  requireConfirm?: boolean
  /** 二次確認欄位的提示字 */
  confirmPlaceholder?: string
  /** 是否允許留空送出，預設 false */
  allowEmpty?: boolean
  /** 若有填寫值時的最短字元數限制 */
  minLength?: number
  /** 自訂驗證函式，回傳錯誤訊息字串表示驗證失敗 */
  validator?: (value: string) => string | null
  /** 確認按鈕文字 */
  confirmText?: string
  /** 取消按鈕文字 */
  cancelText?: string
}

export interface NormalizedInputDialogRequest {
  title: string
  message: string
  initialValue: string
  placeholder: string
  inputType: InputDialogType
  requireConfirm: boolean
  confirmPlaceholder: string
  allowEmpty: boolean
  minLength: number
  validator?: (value: string) => string | null
  confirmText: string
  cancelText: string
}

interface QueuedInputEntry {
  request: NormalizedInputDialogRequest
  resolve: (value: string | null) => void
}

/**
 * 全域輸入對話框 Store：取代瀏覽器原生 window.prompt()，
 * 支援深色主題、密碼遮罩切換、二次密碼確認與即時表單驗證。
 */
export const useInputDialogStore = defineStore('input-dialog', () => {
  const activeEntry = ref<QueuedInputEntry | null>(null)
  const queue = ref<QueuedInputEntry[]>([])

  const current = computed<NormalizedInputDialogRequest | null>(() => activeEntry.value?.request ?? null)
  const isOpen = computed<boolean>(() => activeEntry.value !== null)

  function showNextIfIdle() {
    if (activeEntry.value !== null) return
    activeEntry.value = queue.value.shift() ?? null
  }

  /**
   * 顯示輸入對話框；確認時回傳字串，取消時回傳 null。
   */
  function prompt(options: InputDialogOptions): Promise<string | null> {
    const request: NormalizedInputDialogRequest = {
      title: options.title,
      message: options.message ?? '',
      initialValue: options.initialValue ?? '',
      placeholder: options.placeholder ?? '',
      inputType: options.inputType ?? 'text',
      requireConfirm: options.requireConfirm ?? false,
      confirmPlaceholder: options.confirmPlaceholder ?? '請再次輸入以確認',
      allowEmpty: options.allowEmpty ?? false,
      minLength: options.minLength ?? 0,
      validator: options.validator,
      confirmText: options.confirmText ?? '確認',
      cancelText: options.cancelText ?? '取消',
    }
    return new Promise<string | null>((resolve) => {
      queue.value.push({ request, resolve })
      showNextIfIdle()
    })
  }

  function submit(value: string) {
    const entry = activeEntry.value
    if (!entry) return
    activeEntry.value = null
    entry.resolve(value)
    showNextIfIdle()
  }

  function cancel() {
    const entry = activeEntry.value
    if (!entry) return
    activeEntry.value = null
    entry.resolve(null)
    showNextIfIdle()
  }

  function cancelAll() {
    const entries: QueuedInputEntry[] = []
    if (activeEntry.value) {
      entries.push(activeEntry.value)
      activeEntry.value = null
    }
    while (queue.value.length > 0) {
      const next = queue.value.shift()
      if (next) entries.push(next)
    }
    for (const entry of entries) {
      entry.resolve(null)
    }
  }

  return {
    current,
    isOpen,
    prompt,
    submit,
    cancel,
    cancelAll,
  }
})
