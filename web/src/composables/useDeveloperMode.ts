import { computed, getCurrentInstance, type ComputedRef } from 'vue'
import { getActivePinia, type Pinia } from 'pinia'
import { useExperience } from '@/stores/experience'

/**
 * 取得「目前 Vue App」所安裝的 Pinia。
 *
 * 為什麼不直接用 getActivePinia()：
 * 全域 activePinia 可能是其他 App 留下的（SSR / 測試中常見），會造成跨 App 狀態污染；
 * 因此元件內優先讀取自身 App 的 `$pinia`，只有在元件外呼叫時才退回全域。
 */
function resolveAppPinia(): Pinia | undefined {
  const instance = getCurrentInstance()
  if (instance) return instance.appContext.config.globalProperties.$pinia as Pinia | undefined
  return getActivePinia()
}

/**
 * 開發者模式開關狀態
 *
 * DriveCard 等展示型元件可能在「沒有安裝 Pinia」的情境下被渲染（例如 SSR 單元測試、未來嵌入外部頁面），
 * 此時視為關閉，讓元件維持原本外觀而不是拋錯。
 */
export function useDeveloperMode(): { enabled: ComputedRef<boolean> } {
  const pinia = resolveAppPinia()
  if (!pinia) return { enabled: computed(() => false) }
  const ux = useExperience(pinia)
  return { enabled: computed(() => ux.ready && ux.prefs.developerMode === true) }
}
