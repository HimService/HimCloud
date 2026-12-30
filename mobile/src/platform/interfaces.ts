import type { NetworkSnapshot } from '@/domain/models'

/**
 * 鍵值持久化儲存介面（原生端對應 Capacitor Preferences，Web 端對應 localStorage，測試對應 Memory）
 */
export interface StorageAdapter {
  get(key: string): Promise<string | null>
  set(key: string, value: string): Promise<void>
  remove(key: string): Promise<void>
}

/**
 * 網路狀態偵測介面（用於判斷離線狀態與相簿備份「僅限 Wi-Fi」策略）
 */
export interface NetworkAdapter {
  getStatus(): Promise<NetworkSnapshot>
  subscribe(listener: (status: NetworkSnapshot) => void): () => void
}

/**
 * 系統原生分享介面（優先使用 Capacitor Share，次選 Web Share API，最後降級為剪貼簿複製）
 */
export interface ShareAdapter {
  shareLink(title: string, url: string, text?: string): Promise<'native' | 'clipboard'>
}

/**
 * 平台能力集合（透過依賴注入提供給所有 Service 與 Store）
 */
export interface PlatformBridge {
  readonly isNative: boolean
  readonly storage: StorageAdapter
  readonly network: NetworkAdapter
  readonly share: ShareAdapter
}
