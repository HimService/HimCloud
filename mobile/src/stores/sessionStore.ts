import {album,isAndroid} from '@/services/album'
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { useDriveStore } from './driveStore'
import { MOBILE_CONFIG } from '@/config/constants'
import type { DriveInfo, LoginOutcome, NetworkSnapshot, ServerProfile, UserInfo } from '@/domain/models'
import { createPlatformBridge } from '@/platform/capacitorBridge'
import type { PlatformBridge } from '@/platform/interfaces'
import { MyCloudApiClient } from '@/services/apiClient'
import { normalizeServerUrl } from '@/utils/format'

export const useSessionStore = defineStore('session', () => {
  const bridge = ref<PlatformBridge>(createPlatformBridge())
  const initialized = ref(false)
  const servers = ref<ServerProfile[]>([])
  const activeServerId = ref<string>('')
  const currentUser = ref<UserInfo | null>(null)
  const drives = ref<DriveInfo[]>([])
  const network = ref<NetworkSnapshot>({ connected: true, connectionType: 'wifi' })
  const loading = ref(false)
  const lastError = ref('')

  let unsubscribeNetwork: (() => void) | null = null

  const activeServer = computed<ServerProfile | null>(
    () => servers.value.find((s) => s.id === activeServerId.value) ?? null,
  )

  const isAuthenticated = computed(() => activeServer.value !== null)

  function setBridge(customBridge: PlatformBridge) {
    bridge.value = customBridge
  }

  function getClient(server?: ServerProfile | null): MyCloudApiClient {
    const target = server ?? activeServer.value
    if (!target) {
      throw new Error('尚未連線至任何 MyCloud 伺服器')
    }
    return new MyCloudApiClient({ baseUrl: target.baseUrl, apiKey: target.apiKey })
  }

  async function hydrate(): Promise<void> {
    if (initialized.value) return
    const rawServers = await bridge.value.storage.get(MOBILE_CONFIG.STORAGE_KEYS.SERVERS)
    if (rawServers) {
      try {
        const parsed = JSON.parse(rawServers)
        if (Array.isArray(parsed)) {
          servers.value = parsed as ServerProfile[]
        }
      } catch {
        servers.value = []
      }
    }
    const savedActive = await bridge.value.storage.get(MOBILE_CONFIG.STORAGE_KEYS.ACTIVE_SERVER_ID)
    if (savedActive && servers.value.some((s) => s.id === savedActive)) {
      activeServerId.value = savedActive
    } else if (servers.value.length > 0) {
      activeServerId.value = servers.value[0].id
    }

    network.value = await bridge.value.network.getStatus()
    unsubscribeNetwork?.()
    unsubscribeNetwork = bridge.value.network.subscribe((snap) => {
      network.value = snap
    })

    initialized.value = true
    if (activeServer.value) {
      void refreshAccount()
    }
  }

  async function persistServers(): Promise<void> {
    await bridge.value.storage.set(MOBILE_CONFIG.STORAGE_KEYS.SERVERS, JSON.stringify(servers.value))
    if (activeServerId.value) {
      await bridge.value.storage.set(MOBILE_CONFIG.STORAGE_KEYS.ACTIVE_SERVER_ID, activeServerId.value)
    } else {
      await bridge.value.storage.remove(MOBILE_CONFIG.STORAGE_KEYS.ACTIVE_SERVER_ID)
    }
  }

  /** 以個人 API Key 直接連線並保存伺服器設定檔 */
  async function connectWithApiKey(rawUrl: string, apiKey: string, label?: string): Promise<ServerProfile> {
    loading.value = true
    lastError.value = ''
    try {
      const baseUrl = normalizeServerUrl(rawUrl)
      const trimmedKey = apiKey.trim()
      if (!trimmedKey) {
        throw new Error('請輸入個人 API Key（mc_...）')
      }
      const client = new MyCloudApiClient({ baseUrl, apiKey: trimmedKey })
      const [status, me, allDrives] = await Promise.all([
        client.checkStatus().catch(() => null),
        client.getMe(),
        client.listDrives().catch(() => null),
      ])

      const profile: ServerProfile = {
        id: crypto.randomUUID ? crypto.randomUUID() : `srv_${Date.now()}`,
        name: label?.trim() || status?.app_name || new URL(baseUrl).host,
        baseUrl,
        apiKey: trimmedKey,
        username: me.user.username,
        email: me.user.email,
        role: me.user.role,
        version: status?.version,
        addedAt: new Date().toISOString(),
      }
      upsertProfile(profile)
      currentUser.value = me.user
      drives.value = allDrives ?? me.drives ?? []
      await persistServers()
      return profile
    } catch (err) {
      lastError.value = err instanceof Error ? err.message : '連線失敗'
      throw err
    } finally {
      loading.value = false
    }
  }

  /** 以帳號密碼登入（若需要 2FA 會回傳 challengeToken） */
  async function loginWithPassword(
    rawUrl: string,
    identifier: string,
    password: string,
    deviceName = 'MyCloud Mobile',
  ): Promise<LoginOutcome> {
    loading.value = true
    lastError.value = ''
    try {
      const baseUrl = normalizeServerUrl(rawUrl)
      const client = new MyCloudApiClient({ baseUrl })
      const outcome = await client.loginWithPassword(identifier, password, deviceName)
      if (!outcome.requires2FA) {
        await connectWithApiKey(baseUrl, outcome.apiKey)
      }
      return outcome
    } catch (err) {
      lastError.value = err instanceof Error ? err.message : '登入失敗'
      throw err
    } finally {
      loading.value = false
    }
  }

  /** 完成 TOTP 2FA 登入並保存伺服器設定檔 */
  async function complete2FALogin(
    rawUrl: string,
    challengeToken: string,
    totpCode: string,
    deviceName = 'MyCloud Mobile',
  ): Promise<ServerProfile> {
    loading.value = true
    lastError.value = ''
    try {
      const baseUrl = normalizeServerUrl(rawUrl)
      const client = new MyCloudApiClient({ baseUrl })
      const outcome = await client.complete2FALogin(challengeToken, totpCode, deviceName)
      if (outcome.requires2FA) {
        throw new Error('2FA 驗證未完成')
      }
      return await connectWithApiKey(baseUrl, outcome.apiKey)
    } catch (err) {
      lastError.value = err instanceof Error ? err.message : '2FA 驗證失敗'
      throw err
    } finally {
      loading.value = false
    }
  }

  async function refreshAccount(): Promise<void> {
    if (!activeServer.value) return
    loading.value = true
    lastError.value = ''
    try {
      const client = getClient()
      const [me, allDrives] = await Promise.all([client.getMe(), client.listDrives()])
      currentUser.value = me.user
      drives.value = allDrives
    } catch (err) {
      lastError.value = err instanceof Error ? err.message : '無法同步帳號資訊'
    } finally {
      loading.value = false
    }
  }

  async function switchServer(serverId: string): Promise<void> {
    if (!servers.value.some((s) => s.id === serverId)) return
    activeServerId.value = serverId
    currentUser.value = null
    drives.value = []
    useDriveStore().reset()
    await persistServers()
    await refreshAccount()
  }

  async function removeServer(serverId: string): Promise<void> {
    if (isAndroid && (await album.status()).server === serverId) await album.disable()
    servers.value = servers.value.filter((s) => s.id !== serverId)
    if (activeServerId.value === serverId) {
      activeServerId.value = servers.value[0]?.id ?? ''
      currentUser.value = null
      drives.value = []
      useDriveStore().reset()
    }
    await persistServers()
    if (activeServerId.value) {
      await refreshAccount()
    }
  }

  function upsertProfile(profile: ServerProfile) {
    const existingIndex = servers.value.findIndex(
      (s) => s.baseUrl === profile.baseUrl && s.username === profile.username,
    )
    if (existingIndex >= 0) {
      const keptId = servers.value[existingIndex].id
      servers.value[existingIndex] = { ...profile, id: keptId }
      activeServerId.value = keptId
    } else {
      servers.value.unshift(profile)
      activeServerId.value = profile.id
    }
  }

  return {
    bridge,
    initialized,
    servers,
    activeServerId,
    activeServer,
    isAuthenticated,
    currentUser,
    drives,
    network,
    loading,
    lastError,
    setBridge,
    getClient,
    hydrate,
    connectWithApiKey,
    loginWithPassword,
    complete2FALogin,
    refreshAccount,
    switchServer,
    removeServer,
  }
})
