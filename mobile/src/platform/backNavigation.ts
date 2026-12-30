import { App as CapApp } from '@capacitor/app'
import { Capacitor } from '@capacitor/core'
import type { Router } from 'vue-router'

export type BackHandler = () => boolean | Promise<boolean>

interface BackHandlerEntry {
  id: number
  handler: BackHandler
}

/**
 * 行動端多層級返回鍵管理器：
 * 依 LIFO 順序優先關閉彈窗／預覽／子資料夾，其次回到路由上一頁，
 * 若已在首頁則採「2 秒內雙擊退出」保護，避免按返回鍵直接跳回手機桌面。
 */
export class BackNavigationController {
  private entries: BackHandlerEntry[] = []
  private nextId = 1
  private lastExitAttemptAt = 0
  private readonly exitWindowMs: number

  constructor(exitWindowMs = 2000) {
    this.exitWindowMs = exitWindowMs
  }

  /** 註冊一個返回鍵攔截器，回傳取消註冊函式 */
  register(handler: BackHandler): () => void {
    const id = this.nextId++
    this.entries.push({ id, handler })
    return () => {
      this.entries = this.entries.filter((e) => e.id !== id)
    }
  }

  /** 執行返回鍵決策流程 */
  async handleBack(params: {
    currentRouteName: string
    canGoBack: boolean
    goBack: () => void
    goHome: () => void
    onPromptExit: () => void
    onExitApp: () => void
    now?: number
  }): Promise<'handled' | 'navigated' | 'prompt_exit' | 'exit'> {
    // 1. 優先由最後註冊的局部攔截器消費（預覽 -> 彈窗 -> 子資料夾）
    for (let i = this.entries.length - 1; i >= 0; i--) {
      const consumed = await this.entries[i].handler()
      if (consumed) {
        return 'handled'
      }
    }

    // 2. 不在首頁與連線頁時，優先返回上一頁或回到首頁
    if (params.currentRouteName !== 'home' && params.currentRouteName !== 'connect') {
      if (params.canGoBack) {
        params.goBack()
      } else {
        params.goHome()
      }
      return 'navigated'
    }

    // 3. 在首頁時採 2 秒內雙擊退出，避免誤觸回桌面
    const now = params.now ?? Date.now()
    if (this.lastExitAttemptAt > 0 && now - this.lastExitAttemptAt <= this.exitWindowMs) {
      this.lastExitAttemptAt = 0
      params.onExitApp()
      return 'exit'
    }

    this.lastExitAttemptAt = now
    params.onPromptExit()
    return 'prompt_exit'
  }
}

export const backNavigation = new BackNavigationController()

/**
 * 將 Capacitor Android 硬體／手勢返回鍵綁定至全域 BackNavigationController。
 */
export function bindHardwareBackButton(
  router: Router,
  onPromptExit: () => void,
): () => void {
  if (!Capacitor.isNativePlatform()) {
    return () => {}
  }

  let listenerHandle: { remove: () => Promise<void> } | null = null
  void CapApp.addListener('backButton', ({ canGoBack }) => {
    const routeName = String(router.currentRoute.value.name ?? '')
    void backNavigation.handleBack({
      currentRouteName: routeName,
      canGoBack: canGoBack || window.history.length > 1,
      goBack: () => router.back(),
      goHome: () => {
        void router.replace({ name: 'home' })
      },
      onPromptExit,
      onExitApp: () => {
        void CapApp.exitApp()
      },
    })
  }).then((handle) => {
    listenerHandle = handle
  })

  return () => {
    void listenerHandle?.remove()
  }
}
