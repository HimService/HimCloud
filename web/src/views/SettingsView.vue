<template>
  <div class="settings-shell">
    <h1 class="text-[26px] font-bold tracking-tight mb-5">個人設定</h1>
    <div class="settings-grid">
      <nav class="pref-nav" aria-label="設定分類">
        <template v-for="item in sections" :key="item.id">
          <small v-if="item.group">{{item.group}}</small>
          <button v-if="(item.id !== 'apps' || !desktop) && (item.id !== 'traffic' || usage) && (item.id !== 'redeem' || redeemEnabled)"
            type="button" :class="'jump-'+item.id" :aria-current="activeSection===item.id ? 'location' : undefined"
            @click="jump(item.id)"><component :is="item.icon"/>{{ item.title }}</button>
        </template>
      </nav>
      <div class="pref-content">
        <Preferences />
        <!-- 雙因素驗證 TOTP -->
        <div class="panel space-y-4">
          <div class="flex items-center justify-between">
            <div>
              <h2 id="pref-totp"><ShieldCheck/>雙因素驗證（TOTP 2FA）</h2>
              <p class="text-xs text-slate-500 mt-0.5">支援 Google Authenticator、Authy、Bitwarden 等標準 TOTP 驗證器</p>
            </div>
            <span
              class="px-3 py-1 rounded-full text-xs font-medium"
              :class="enabled ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300' : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'"
            >
              {{ enabled ? '已啟用' : '未啟用' }}
            </span>
          </div>

          <div v-if="!enabled && !setupData">
            <button type="button" class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium" @click="startSetup">
              開始設定 2FA
            </button>
          </div>

          <div v-if="setupData" class="p-4 rounded-xl bg-slate-50 dark:bg-slate-800/60 space-y-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="text-sm font-medium">請於驗證器 App 新增以下密鑰：</div>
              <div class="flex items-center gap-2">
                <a
                  :href="setupData.otpauth_uri"
                  class="px-2.5 py-1 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium"
                >
                  在驗證器 App 中開啟
                </a>
                <button
                  type="button"
                  class="px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-600 text-xs hover:bg-slate-100 dark:hover:bg-slate-700"
                  @click="copyValue(setupData.secret, 'totp-secret')"
                >
                  {{ copiedKey === 'totp-secret' ? '已複製密鑰 ✓' : '複製密鑰' }}
                </button>
              </div>
            </div>
            <div class="font-mono text-sm p-2.5 rounded bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 select-all">
              {{ setupData.secret }}
            </div>
            <div class="text-xs text-slate-500 break-all">{{ setupData.otpauth_uri }}</div>
            <form class="flex items-center gap-2 pt-2" @submit.prevent="confirmEnable">
              <input
                v-model="verifyCode"
                type="text"
                maxlength="6"
                required
                placeholder="輸入 6 位數驗證碼"
                class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 w-44"
              />
              <button type="submit" class="px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white text-sm font-medium">
                驗證並啟用
              </button>
            </form>
          </div>

          <div v-if="enabled" class="space-y-3">
            <div class="flex flex-wrap items-center gap-3">
              <span class="text-xs text-slate-500">剩餘可用備用救援碼：<b>{{ recoveryRemaining }}</b> 組</span>
              <input
                v-model="totpActionPassword"
                type="password"
                placeholder="目前密碼（驗證用）"
                class="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 w-40"
              />
              <input
                v-model="totpActionCode"
                type="text"
                maxlength="6"
                placeholder="6 位數驗證碼"
                class="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 w-32"
              />
              <button type="button" class="px-3 py-1.5 rounded-lg border border-blue-300 text-blue-600 text-xs font-medium" @click="regenerateRecoveryCodes">
                重新產生 8 組救援碼
              </button>
              <button type="button" class="px-4 py-1.5 rounded-lg border border-rose-300 text-rose-600 text-xs font-medium" @click="disable">
                停用雙因素驗證
              </button>
            </div>
            <div v-if="recoveryCodes.length > 0" class="p-4 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 space-y-2">
              <div class="flex items-center justify-between gap-2">
                <div class="text-xs font-semibold text-amber-900 dark:text-amber-200">一次性備用救援碼（僅顯示一次，手機遺失時可用於 2FA 登入）</div>
                <button
                  type="button"
                  class="px-2.5 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white text-xs font-medium shrink-0"
                  @click="copyValue(recoveryCodes.join('\n'), 'recovery-codes')"
                >
                  {{ copiedKey === 'recovery-codes' ? '已複製全部 ✓' : '一鍵複製全部' }}
                </button>
              </div>
              <div class="grid grid-cols-2 sm:grid-cols-4 gap-2 font-mono text-xs select-all">
                <div v-for="code in recoveryCodes" :key="code" class="p-1.5 rounded bg-white dark:bg-slate-900 border border-amber-200 dark:border-amber-800 text-center">{{ code }}</div>
              </div>
            </div>
          </div>

          <p v-if="message" class="text-sm text-blue-600">{{ message }}</p>
          <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>
        </div>

        <PersonalHistory />
        <RedeemCodePanel v-if="redeemEnabled" />
        <!-- 本月流量統計 -->
        <div v-if="usage" id="pref-traffic" class="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
            <div class="text-xs text-slate-500"><ArrowUpFromLine class="traffic-icon"/>本月上傳流量 ({{ usage.month }})</div>
            <div class="text-xl font-bold mt-1">{{ formatBytes(usage.upload_bytes) }}</div>
          </div>
          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
            <div class="text-xs text-slate-500"><ArrowDownToLine class="traffic-icon"/>本月下載流量 ({{ usage.month }})</div>
            <div class="text-xl font-bold mt-1">{{ formatBytes(usage.download_bytes) }}</div>
          </div>
        </div>

        <!-- 個人 API Key（供 WebDAV、S3、Pterodactyl 備份與 mycloud-sync 桌面同步程式使用） -->
        <div class="panel space-y-4">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 id="pref-keys"><KeyRound/>API 金鑰</h2>
              <p class="text-sm text-slate-500 mt-2">桌面同步 / WebDAV / S3 / 備份腳本</p>
            </div>
            <RouterLink
              to="/docs/api"
              class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-blue-200 dark:border-blue-800 bg-blue-50/70 dark:bg-blue-950/40 text-blue-700 dark:text-blue-300 hover:bg-blue-100 dark:hover:bg-blue-900/60 text-xs font-medium transition-colors shrink-0"
            >
              <BookOpen class="w-3.5 h-3.5" />
              <span>API Docs</span>
            </RouterLink>
          </div>

          <form class="key-form space-y-3" @submit.prevent="createKey">
            <div class="flex flex-wrap items-end gap-3">
              <div class="flex-[1_1_220px]">
                <label for="api-key-name" class="block mb-1.5 text-sm font-medium">金鑰名稱</label>
                <input
                  id="api-key-name"
                  v-model="newKeyName"
                  type="text"
                  required
                  placeholder="例如：Windows 桌面同步 / Minecraft 備份"
                  class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
                />
              </div>
              <div class="flex-[1_1_200px] sm:max-w-56">
                <label for="api-key-days" class="block mb-1.5 text-sm font-medium">有效天數（0 代表永不過期）</label>
                <input
                  id="api-key-days"
                  v-model.number="newKeyExpireDays"
                  type="number"
                  min="0"
                  placeholder="有效天數（0 永不過期）"
                  class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
                />
              </div>
              <button type="submit" :disabled="creatingKey" class="min-h-10 px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm font-medium">
                {{ creatingKey ? '建立中...' : '建立金鑰' }}
              </button>
            </div>
            <div class="flex flex-wrap items-center gap-3 text-xs text-slate-600 dark:text-slate-300">
              <span class="w-full font-semibold text-amber-800 dark:text-amber-300">權限範圍（全不勾代表全權）：</span>
              <label v-for="sc in scopeOptions" :key="sc.value" class="inline-flex items-center gap-1 cursor-pointer">
                <input v-model="newKeyScopes" type="checkbox" :value="sc.value" class="accent-blue-600" />
                <span>{{ sc.label }}</span>
              </label>
            </div>
          </form>

          <div v-if="createdRawKey" class="p-4 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 space-y-2">
            <div class="flex items-center justify-between gap-2">
              <div class="text-xs font-semibold text-amber-900 dark:text-amber-200">新 API Key（僅顯示一次，請立即妥善保存）</div>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg bg-amber-600 hover:bg-amber-700 text-white text-xs font-medium shrink-0"
                @click="copyValue(createdRawKey, 'raw-api-key')"
              >
                {{ copiedKey === 'raw-api-key' ? '已複製 ✓' : '複製金鑰' }}
              </button>
            </div>
            <code class="block text-xs font-mono break-all select-all">{{ createdRawKey }}</code>
          </div>

          <p v-if="apiKeyError" class="text-sm text-rose-600">{{ apiKeyError }}</p>

          <div class="divide-y divide-slate-100 dark:divide-slate-800">
            <div v-if="apiKeys.length === 0" class="pref-empty">尚未建立任何 API Key</div>
            <div v-for="k in apiKeys" :key="k.id" class="py-3 flex items-center justify-between text-sm">
              <div>
                <div class="font-medium">{{ k.name }}</div>
                <div class="text-xs text-slate-400 font-mono">
                  {{ k.prefix }}... · 建立於 {{ new Date(k.created_at).toLocaleDateString('zh-TW') }}
                  · 權限：{{ k.scopes && k.scopes.length ? k.scopes.join(', ') : '全權' }}
                  <template v-if="k.expires_at"> · 到期：{{ new Date(k.expires_at).toLocaleDateString('zh-TW') }}</template>
                </div>
              </div>
              <button type="button" class="text-xs px-3 py-1 rounded border border-rose-300 text-rose-600" @click="deleteKey(k)">
                撤銷
              </button>
            </div>
          </div>
        </div>
        <section class="panel space-y-4">
          <h2 id="pref-connections"><Link2/>外部連線</h2>
              <p class="text-xs text-slate-500 mt-0.5">
                WebDAV 位址：<code>{{ origin }}/webdav/{硬碟ID}/</code>（密碼填 API Key） · S3 位址：<code>{{ origin }}/s3/{硬碟ID}/{檔名}</code>
              </p>
          <!-- 個人硬碟 ID 與 WebDAV 位址對照表 -->
          <div v-if="auth.drives.length > 0" class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/50 border border-slate-200 dark:border-slate-700/70 space-y-2">
            <div class="text-xs font-semibold text-slate-600 dark:text-slate-300">您的硬碟 ID 與 WebDAV 掛載位址</div>
            <div class="space-y-1.5">
              <div v-for="d in auth.drives" :key="d.id" class="flex flex-wrap items-center justify-between gap-2 text-xs">
                <div class="min-w-0">
                  <span class="font-medium text-slate-800 dark:text-slate-100">{{ d.name }}</span>
                  <code class="ml-2 text-slate-500 font-mono">{{ d.id }}</code>
                </div>
                <div class="flex items-center gap-1.5 shrink-0">
                  <button
                    type="button"
                    class="px-2 py-1 rounded border border-slate-300 dark:border-slate-600 hover:bg-slate-100 dark:hover:bg-slate-700"
                    @click="copyValue(d.id, `drive-id-${d.id}`)"
                  >
                    {{ copiedKey === `drive-id-${d.id}` ? '已複製 ID ✓' : '複製 ID' }}
                  </button>
                  <button
                    type="button"
                    class="px-2 py-1 rounded border border-blue-300 dark:border-blue-700 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-950/40"
                    @click="copyValue(`${origin}/webdav/${d.id}/`, `webdav-${d.id}`)"
                  >
                    {{ copiedKey === `webdav-${d.id}` ? '已複製 WebDAV ✓' : '複製 WebDAV 位址' }}
                  </button>
                </div>
              </div>
            </div>
          </div>

        </section>
              <div v-if="!desktop" id="pref-apps" class="panel flex flex-wrap items-center gap-3">
                <h2 class="w-full"><Laptop />應用程式</h2>
                <a download href="/downloads/MyCloud-Desktop-1.1.3-win-x64.zip" class="inline-flex rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700">下載 Windows 桌面版</a>
                <span class="text-xs text-slate-500">v1.1.3 · Windows x64 · 直接登入與管理雲端檔案，無需 API 金鑰</span>
              </div>
      </div>
    </div>
  </div>
</template>

<style src="../styles/settings.css"></style>

<script setup lang="ts">
import PersonalHistory from "@/components/PersonalHistory.vue"
import RedeemCodePanel from "@/components/RedeemCodePanel.vue"
const desktop = navigator.userAgent.includes("MyCloudDesktop/")
import Preferences from "@/components/Preferences.vue"
import { ref, onMounted } from 'vue'
import { RouterLink } from 'vue-router'
import { BookOpen, UserRound, Palette, Globe, Bell, CodeXml, LockKeyhole, Monitor, ShieldCheck,
  History, Gift, ChartColumn, KeyRound, Link2, Laptop, ArrowUpFromLine, ArrowDownToLine } from 'lucide-vue-next'
import { onUnmounted } from 'vue'
import { apiRequest, formatBytes } from '@/api/client'
import { fetchRedeemFeatureEnabled } from '@/api/redeem'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import { copyToClipboard } from '@/utils/clipboard'

interface APIKeyItem {
  id: string
  name: string
  prefix: string
  scopes?: string[]
  drive_id?: string
  expires_at?: string
  created_at: string
}

const auth = useAuthStore()
const { confirm, confirmDelete } = useConfirm()
const origin = window.location.origin
const copiedKey = ref('')
const creatingKey = ref(false)
const apiKeyError = ref('')

async function copyValue(text: string, key: string) {
  const ok = await copyToClipboard(text)
  if (!ok) {
    apiKeyError.value = '無法存取剪貼簿，請手動選取複製'
    return
  }
  copiedKey.value = key
  setTimeout(() => {
    if (copiedKey.value === key) copiedKey.value = ''
  }, 2000)
}
const enabled = ref(false)
const recoveryRemaining = ref(0)
const recoveryCodes = ref<string[]>([])
const setupData = ref<{ secret: string; otpauth_uri: string } | null>(null)
const verifyCode = ref('')
const totpActionPassword = ref('')
const totpActionCode = ref('')
const message = ref('')
const errorMsg = ref('')

const usage = ref<{ month: string; upload_bytes: number; download_bytes: number } | null>(null)
const redeemEnabled = ref(false)
const apiKeys = ref<APIKeyItem[]>([])
const newKeyName = ref('')
const newKeyScopes = ref<string[]>([])
const newKeyExpireDays = ref<number>(0)
const scopeOptions = [
  { value: 'read', label: '讀取 (read)' },
  { value: 'write', label: '寫入 (write)' },
  { value: 'sync', label: '桌面同步 (sync)' },
  { value: 'webdav', label: 'WebDAV' },
  { value: 's3', label: 'S3' },
]
const createdRawKey = ref('')

async function load() {
  try {
    const [totpRes, keysRes, usageRes, isRedeemEnabled] = await Promise.all([
      apiRequest<{ enabled: boolean; recovery_codes_remaining?: number }>('/api/v1/auth/totp/status'),
      apiRequest<{ api_keys: APIKeyItem[] }>('/api/v1/api-keys'),
      apiRequest<{ month: string; upload_bytes: number; download_bytes: number }>('/api/v1/usage/monthly'),
      fetchRedeemFeatureEnabled().catch(() => false),
    ])
    enabled.value = totpRes.enabled
    recoveryRemaining.value = totpRes.recovery_codes_remaining || 0
    apiKeys.value = keysRes.api_keys || []
    usage.value = usageRes
    redeemEnabled.value = isRedeemEnabled
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '載入個人設定失敗'
  }
  void auth.loadUserDrives().catch(() => {})
}

async function startSetup() {
  errorMsg.value = ''
  message.value = ''
  try {
    setupData.value = await apiRequest<{ secret: string; otpauth_uri: string }>('/api/v1/auth/totp/setup', { method: 'POST' })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '初始化 2FA 設定失敗'
  }
}

async function confirmEnable() {
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ recovery_codes?: string[] }>('/api/v1/auth/totp/enable', { method: 'POST', body: JSON.stringify({ code: verifyCode.value }) })
    enabled.value = true
    setupData.value = null
    verifyCode.value = ''
    recoveryCodes.value = res.recovery_codes || []
    recoveryRemaining.value = recoveryCodes.value.length
    message.value = '雙因素驗證已成功啟用！請妥善保存備用救援碼。'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '驗證失敗'
  }
}

async function regenerateRecoveryCodes() {
  errorMsg.value = ''
  message.value = ''
  if (!totpActionPassword.value || !totpActionCode.value) {
    errorMsg.value = '請先輸入目前密碼與 6 位數驗證碼'
    return
  }
  const confirmed = await confirm({
    title: '重新產生備用救援碼',
    message: '確定要重新產生 8 組一次性備用救援碼嗎？',
    detail: '產生後，您先前保存的所有舊救援碼將立即失效，請務必妥善保存新產生的救援碼。',
    confirmText: '確認重新產生',
    severity: 'warning',
  })
  if (!confirmed) return
  try {
    const res = await apiRequest<{ recovery_codes: string[]; message: string }>('/api/v1/auth/totp/recovery-codes/regenerate', {
      method: 'POST',
      body: JSON.stringify({ password: totpActionPassword.value, code: totpActionCode.value }),
    })
    recoveryCodes.value = res.recovery_codes || []
    recoveryRemaining.value = recoveryCodes.value.length
    totpActionPassword.value = ''
    totpActionCode.value = ''
    message.value = res.message
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '重新產生救援碼失敗'
  }
}

async function disable() {
  errorMsg.value = ''
  message.value = ''
  if (!totpActionPassword.value || !totpActionCode.value) {
    errorMsg.value = '請先輸入目前密碼與 6 位數驗證碼'
    return
  }
  const confirmed = await confirm({
    title: '停用雙因素驗證',
    message: '確定要停用帳號的雙因素驗證（TOTP 2FA）嗎？',
    detail: '停用後登入將僅依賴密碼驗證，帳號安全性會降低。',
    confirmText: '確認停用',
    severity: 'warning',
  })
  if (!confirmed) return
  try {
    await apiRequest('/api/v1/auth/totp/disable', {
      method: 'POST',
      body: JSON.stringify({ password: totpActionPassword.value, code: totpActionCode.value }),
    })
    enabled.value = false
    totpActionPassword.value = ''
    totpActionCode.value = ''
    message.value = '已停用雙因素驗證'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '停用雙因素驗證失敗'
  }
}

async function createKey() {
  if (creatingKey.value) return
  apiKeyError.value = ''
  creatingKey.value = true
  try {
    const res = await apiRequest<{ raw_key: string }>('/api/v1/api-keys', {
      method: 'POST',
      body: JSON.stringify({
        name: newKeyName.value,
        scopes: newKeyScopes.value,
        expires_in_days: newKeyExpireDays.value || 0,
      }),
    })
    createdRawKey.value = res.raw_key
    newKeyName.value = ''
    newKeyScopes.value = []
    newKeyExpireDays.value = 0
    await load()
  } catch (err) {
    apiKeyError.value = err instanceof Error ? err.message : '建立 API 金鑰失敗'
  } finally {
    creatingKey.value = false
  }
}

async function deleteKey(k: APIKeyItem) {
  const confirmed = await confirmDelete({
    title: '撤銷 API 金鑰',
    message: `確定要撤銷 API 金鑰「${k.name}」（${k.prefix}...）嗎？`,
    detail: '撤銷後所有使用此金鑰的 WebDAV、S3、桌面同步或備份腳本將立即失效，且無法復原。',
    confirmText: '確認撤銷',
  })
  if (!confirmed) return
  apiKeyError.value = ''
  try {
    await apiRequest(`/api/v1/api-keys/${k.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    apiKeyError.value = err instanceof Error ? err.message : '撤銷 API 金鑰失敗'
  }
}

onMounted(load)

const sections = [
  { id: 'profile', title: '個人資料', icon: UserRound, group: '一般' },
  { id: 'appearance', title: '外觀與介面', icon: Palette },
  { id: 'region', title: '地區與時間', icon: Globe },
  { id: 'notifications', title: '通知設定', icon: Bell },
  { id: 'developer', title: '開發者模式', icon: CodeXml },
  { id: 'account', title: '帳號安全', icon: LockKeyhole, group: '安全性' },
  { id: 'devices', title: '登入裝置', icon: Monitor },
  { id: 'totp', title: '雙因素驗證', icon: ShieldCheck },
  { id: 'history', title: '歷史版本', icon: History, group: '儲存與資料' },
  { id: 'redeem', title: '兌換碼', icon: Gift },
  { id: 'traffic', title: '流量統計', icon: ChartColumn },
  { id: 'keys', title: 'API 金鑰', icon: KeyRound, group: '進階' },
  { id: 'connections', title: '外部連線', icon: Link2 },
  { id: 'apps', title: '應用程式', icon: Laptop },
]
const activeSection = ref('profile')
function jump(id: string) {
  document.getElementById('pref-'+id)?.scrollIntoView({block:'start'})
  activeSection.value = id
}
function trackSection() {
  // The final cards may be too short to reach the top of the viewport.
  if (window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 1) {
    const selected = document.getElementById('pref-'+activeSection.value)
    if (!selected || selected.getBoundingClientRect().top < 64)
      activeSection.value = desktop ? 'connections' : 'apps'
    return
  }
  let current = 'profile'
  for (const item of sections) {
    const target = document.getElementById('pref-'+item.id)
    if (target && target.getBoundingClientRect().top <= parseFloat(getComputedStyle(target).scrollMarginTop)+8)
      current = item.id
  }
  activeSection.value = current
}
onMounted(() => window.addEventListener('scroll', trackSection, { passive: true }))
onUnmounted(() => window.removeEventListener('scroll', trackSection))
</script>


