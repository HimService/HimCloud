import { Capacitor } from '@capacitor/core'
import { Network } from '@capacitor/network'
import { Preferences } from '@capacitor/preferences'
import { Share } from '@capacitor/share'
import type { NetworkSnapshot } from '@/domain/models'
import type { NetworkAdapter, PlatformBridge, ShareAdapter, StorageAdapter } from './interfaces'

/**
 * 透過 Capacitor Preferences 實作持久化儲存，在純瀏覽器環境自動降級至 localStorage。
 */
class CapacitorStorageAdapter implements StorageAdapter {
  async get(key: string): Promise<string | null> {
    if (Capacitor.isNativePlatform()) {
      const { value } = await Preferences.get({ key })
      return value
    }
    return typeof localStorage !== 'undefined' ? localStorage.getItem(key) : null
  }

  async set(key: string, value: string): Promise<void> {
    if (Capacitor.isNativePlatform()) {
      await Preferences.set({ key, value })
      return
    }
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(key, value)
    }
  }

  async remove(key: string): Promise<void> {
    if (Capacitor.isNativePlatform()) {
      await Preferences.remove({ key })
      return
    }
    if (typeof localStorage !== 'undefined') {
      localStorage.removeItem(key)
    }
  }
}

/**
 * 透過 Capacitor Network 監聽網路狀態，於純瀏覽器環境降級至 navigator.onLine。
 */
class CapacitorNetworkAdapter implements NetworkAdapter {
  async getStatus(): Promise<NetworkSnapshot> {
    if (Capacitor.isNativePlatform()) {
      const status = await Network.getStatus()
      return {
        connected: status.connected,
        connectionType: normalizeConnectionType(status.connectionType),
      }
    }
    const online = typeof navigator !== 'undefined' ? navigator.onLine : true
    return {
      connected: online,
      connectionType: online ? 'wifi' : 'none',
    }
  }

  subscribe(listener: (status: NetworkSnapshot) => void): () => void {
    if (Capacitor.isNativePlatform()) {
      let handle: { remove: () => Promise<void> } | null = null
      void Network.addListener('networkStatusChange', (status) => {
        listener({
          connected: status.connected,
          connectionType: normalizeConnectionType(status.connectionType),
        })
      }).then((h) => {
        handle = h
      })
      return () => {
        void handle?.remove()
      }
    }

    if (typeof window === 'undefined') {
      return () => {}
    }
    const onOnline = () => listener({ connected: true, connectionType: 'wifi' })
    const onOffline = () => listener({ connected: false, connectionType: 'none' })
    window.addEventListener('online', onOnline)
    window.addEventListener('offline', onOffline)
    return () => {
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
    }
  }
}

/**
 * 系統分享轉接器：原生 Capacitor Share -> Web Share API -> 剪貼簿複製。
 */
class CapacitorShareAdapter implements ShareAdapter {
  async shareLink(title: string, url: string, text?: string): Promise<'native' | 'clipboard'> {
    if (Capacitor.isNativePlatform()) {
      await Share.share({ title, text: text ?? title, url, dialogTitle: title })
      return 'native'
    }
    if (typeof navigator !== 'undefined' && typeof navigator.share === 'function') {
      try {
        await navigator.share({ title, text: text ?? title, url })
        return 'native'
      } catch {
        // 使用者取消或不支援時降級至複製連結
      }
    }
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(url)
    }
    return 'clipboard'
  }
}

function normalizeConnectionType(raw: string): NetworkSnapshot['connectionType'] {
  if (raw === 'wifi' || raw === 'cellular' || raw === 'none') {
    return raw
  }
  return 'unknown'
}

/**
 * 建立預設平台橋接實例（依目前執行環境自動選擇原生外掛或瀏覽器降級實作）。
 */
export function createPlatformBridge(): PlatformBridge {
  return {
    isNative: Capacitor.isNativePlatform(),
    storage: new CapacitorStorageAdapter(),
    network: new CapacitorNetworkAdapter(),
    share: new CapacitorShareAdapter(),
  }
}
