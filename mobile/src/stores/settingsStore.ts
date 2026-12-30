import { ref } from 'vue'
import { defineStore } from 'pinia'
import { MOBILE_CONFIG } from '@/config/constants'
import type { MobileSettings } from '@/domain/models'
import { useSessionStore } from './sessionStore'

const DEFAULT_SETTINGS: MobileSettings = {
  theme: 'system',
  photoBackupWifiOnly: true,
  photoBackupDriveId: '',
  photoBackupFolderName: 'MobileBackup',
  chunkSizeBytes: MOBILE_CONFIG.DEFAULT_CHUNK_SIZE_BYTES,
}

export const useSettingsStore = defineStore('settings', () => {
  const session = useSessionStore()
  const settings = ref<MobileSettings>({ ...DEFAULT_SETTINGS })
  const loaded = ref(false)

  async function hydrate(): Promise<void> {
    if (loaded.value) return
    const raw = await session.bridge.storage.get(MOBILE_CONFIG.STORAGE_KEYS.SETTINGS)
    if (raw) {
      try {
        const parsed = JSON.parse(raw) as Partial<MobileSettings>
        settings.value = { ...DEFAULT_SETTINGS, ...parsed }
      } catch {
        settings.value = { ...DEFAULT_SETTINGS }
      }
    }
    applyTheme(settings.value.theme)
    loaded.value = true
  }

  async function updateSettings(patch: Partial<MobileSettings>): Promise<void> {
    settings.value = { ...settings.value, ...patch }
    if (patch.theme !== undefined) {
      applyTheme(settings.value.theme)
    }
    await session.bridge.storage.set(MOBILE_CONFIG.STORAGE_KEYS.SETTINGS, JSON.stringify(settings.value))
  }

  function applyTheme(theme: MobileSettings['theme']) {
    if (typeof document === 'undefined') return
    const root = document.documentElement
    const prefersDark =
      typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches
    const shouldDark = theme === 'dark' || (theme === 'system' && prefersDark)
    root.classList.toggle('dark', shouldDark)
  }

  return {
    settings,
    loaded,
    hydrate,
    updateSettings,
    applyTheme,
  }
})
