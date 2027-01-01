import {brand, brandReady} from '@/branding'
import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { apiRequest, type Plan, type Drive, type SetupStatus, type User } from '@/api/client'

export interface PendingTwoFactor {
  challengeToken: string
  username: string
  expiresAt: number
}

interface LoginResponse {
  user?: User
  csrf_token?: string
  totp_required?: boolean
  challenge_token?: string
  expires_in?: number
  username?: string
}

export const useAuthStore = defineStore('auth', () => {
  const setupStatus = ref<SetupStatus | null>(null)
  const user = ref<User | null>(null)
  const plan=ref<Plan|null>(null)
  const drives = ref<Drive[]>([])
  const loaded = ref(false)
  const pendingTwoFactor = ref<PendingTwoFactor | null>(null)

  const isAuthenticated = computed(() => user.value !== null)
  const isAdmin = computed(() => user.value?.role === 'admin')
  const hasPendingTwoFactor = computed(
    () => pendingTwoFactor.value !== null && Date.now() < pendingTwoFactor.value.expiresAt
  )

  async function bootstrap() {
    setupStatus.value = await apiRequest<SetupStatus>('/api/v1/setup/status')
    if (!brandReady.loaded || !loaded.value && !setupStatus.value.initialized) {
      brand.name = setupStatus.value.app_name || 'MyCloud'
      document.title = brand.name
    }
    if (setupStatus.value.initialized) {
      try {
        const me = await apiRequest<{ user: User; plan?:Plan; drives: Drive[] }>('/api/v1/me')
        plan.value=me.plan??null
    user.value = me.user
        drives.value = me.drives || []
      } catch {
        plan.value=null
      user.value = null
        drives.value = []
      }
    }
    loaded.value = true
  }

  async function initialize(payload: {
    site_name: string
    username: string
    email: string
    password: string
  }) {
    const res = await apiRequest<{ user: User }>('/api/v1/setup/initialize', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    user.value = res.user
    await bootstrap()
    document.title = brand.name = setupStatus.value?.app_name || brand.name
  }

  async function loadUserDrives() {
    const me = await apiRequest<{ user: User; plan?:Plan; drives: Drive[] }>('/api/v1/me')
    plan.value=me.plan??null
    user.value = me.user
    drives.value = me.drives || []
  }

  // 第一階段登入：未啟用 2FA 直接登入；已啟用 2FA 則保存短期挑戰憑證並回傳 totpRequired: true
  async function login(identifier: string, password: string, turnstileToken?: string): Promise<{ totpRequired: boolean }> {
    pendingTwoFactor.value = null
    const res = await apiRequest<LoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({
        identifier,
        password,
        turnstile_token: turnstileToken || undefined,
      }),
    })

    if (res.totp_required && res.challenge_token) {
      const expiresInSec = res.expires_in && res.expires_in > 0 ? res.expires_in : 300
      pendingTwoFactor.value = {
        challengeToken: res.challenge_token,
        username: res.username || identifier,
        expiresAt: Date.now() + expiresInSec * 1000,
      }
      return { totpRequired: true }
    }

    if (res.user) {
      user.value = res.user
    }
    await loadUserDrives()
    return { totpRequired: false }
  }

  // 第二階段登入：送出 2FA 專屬介面的 6 位數驗證碼完成登入
  async function verifyTwoFactor(totpCode: string) {
    if (!pendingTwoFactor.value) {
      throw new Error('2FA 驗證工作階段已過期或無效，請重新登入')
    }
    const res = await apiRequest<{ user: User }>('/api/v1/auth/login/2fa', {
      method: 'POST',
      body: JSON.stringify({
        challenge_token: pendingTwoFactor.value.challengeToken,
        totp_code: totpCode,
      }),
    })
    pendingTwoFactor.value = null
    user.value = res.user
    await loadUserDrives()
  }

  function clearPendingTwoFactor() {
    pendingTwoFactor.value = null
  }

  async function logout() {
    try {
      await apiRequest('/api/v1/auth/logout', { method: 'POST' })
    } finally {
      plan.value=null
      user.value = null
      drives.value = []
      pendingTwoFactor.value = null
    }
  }

  return {
    plan,
    setupStatus,
    user,
    drives,
    loaded,
    pendingTwoFactor,
    isAuthenticated,
    isAdmin,
    hasPendingTwoFactor,
    bootstrap,
    initialize,
    loadUserDrives,
    login,
    verifyTwoFactor,
    clearPendingTwoFactor,
    logout,
  }
})
