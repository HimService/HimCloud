import { useConfirmStore, type ConfirmOptions } from '@/stores/confirm'

export interface ConfirmDeleteOptions {
  /** 確認標題，例如「移至垃圾桶」或「永久刪除檔案」 */
  title: string
  /** 確認說明文字 */
  message: string
  /** 額外警示或影響對象說明 */
  detail?: string
  /** 自訂確認按鈕文字，預設為「確認刪除」 */
  confirmText?: string
  /** 自訂取消按鈕文字，預設為「取消」 */
  cancelText?: string
  /** 若需強制輸入指定關鍵字才可確認，可傳入此欄位 */
  requireText?: string
  /** 關鍵字輸入欄位的自訂說明 */
  requireTextLabel?: string
}

/**
 * 全域二次確認 Composable
 * 提供抽象層封裝 Store 呼叫，方便各頁面以一致語意觸發危險操作確認，並保留未來替換底層實作的彈性。
 */
export function useConfirm() {
  const store = useConfirmStore()

  function confirm(options: ConfirmOptions): Promise<boolean> {
    return store.confirm(options)
  }

  function confirmDelete(options: ConfirmDeleteOptions): Promise<boolean> {
    return store.confirm({
      ...options,
      severity: 'danger',
      confirmText: options.confirmText ?? '確認刪除',
    })
  }

  return {
    confirm,
    confirmDelete,
    isConfirmOpen: () => store.isOpen,
  }
}
