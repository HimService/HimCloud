import { ref } from 'vue'
import { defineStore } from 'pinia'

export interface DialogState {
  visible: boolean
  mode: 'confirm' | 'prompt'
  title: string
  message: string
  confirmText: string
  cancelText: string
  danger: boolean
  placeholder: string
  inputValue: string
}

/**
 * 統一的 App 風格彈窗狀態管理，徹底取代瀏覽器原生 window.confirm / window.prompt。
 */
export const useDialogStore = defineStore('dialog', () => {
  const state = ref<DialogState>({
    visible: false,
    mode: 'confirm',
    title: '',
    message: '',
    confirmText: '確定',
    cancelText: '取消',
    danger: false,
    placeholder: '',
    inputValue: '',
  })

  let resolver: ((value: unknown) => void) | null = null

  function confirm(options: {
    title: string
    message: string
    confirmText?: string
    cancelText?: string
    danger?: boolean
  }): Promise<boolean> {
    closeWith(false)
    state.value = {
      visible: true,
      mode: 'confirm',
      title: options.title,
      message: options.message,
      confirmText: options.confirmText ?? '確定',
      cancelText: options.cancelText ?? '取消',
      danger: Boolean(options.danger),
      placeholder: '',
      inputValue: '',
    }
    return new Promise<boolean>((resolve) => {
      resolver = resolve as (value: unknown) => void
    })
  }

  function prompt(options: {
    title: string
    message?: string
    placeholder?: string
    defaultValue?: string
    confirmText?: string
    cancelText?: string
  }): Promise<string | null> {
    closeWith(null)
    state.value = {
      visible: true,
      mode: 'prompt',
      title: options.title,
      message: options.message ?? '',
      confirmText: options.confirmText ?? '確定',
      cancelText: options.cancelText ?? '取消',
      danger: false,
      placeholder: options.placeholder ?? '',
      inputValue: options.defaultValue ?? '',
    }
    return new Promise<string | null>((resolve) => {
      resolver = resolve as (value: unknown) => void
    })
  }

  function submit() {
    if (!state.value.visible) return
    if (state.value.mode === 'prompt') {
      closeWith(state.value.inputValue)
    } else {
      closeWith(true)
    }
  }

  function cancel() {
    if (!state.value.visible) return
    closeWith(state.value.mode === 'prompt' ? null : false)
  }

  function closeWith(result: unknown) {
    state.value.visible = false
    if (resolver) {
      const fn = resolver
      resolver = null
      fn(result)
    }
  }

  return {
    state,
    confirm,
    prompt,
    submit,
    cancel,
  }
})
