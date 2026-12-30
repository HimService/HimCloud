<script setup lang="ts">
import { ref } from 'vue'
import { Server, KeyRound, ShieldCheck, CheckCircle2, X, Loader2 } from 'lucide-vue-next'
import { desktopAPI, type ServerStatus } from '../api/bridge'
import { useDesktopStore } from '../stores/desktop'

const props = defineProps<{
  closable?: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const store = useDesktopStore()
const mode = ref<'password' | 'apikey'>('password')
const serverURL = ref('')
const label = ref('')
const identifier = ref('')
const password = ref('')
const apiKey = ref('')

// 2FA 兩階段挑戰狀態
const challengeToken = ref('')
const totpCode = ref('')
const serverInfo = ref<ServerStatus | null>(null)
const loading = ref(false)
const errorMsg = ref('')

async function testConnection() {
  errorMsg.value = ''
  serverInfo.value = null
  loading.value = true
  try {
    serverInfo.value = await desktopAPI.checkServer(serverURL.value)
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  } finally {
    loading.value = false
  }
}

async function submitLogin() {
  errorMsg.value = ''
  loading.value = true
  try {
    if (challengeToken.value) {
      await desktopAPI.complete2FA(serverURL.value, challengeToken.value, totpCode.value, label.value)
      await finishConnect()
      return
    }
    if (mode.value === 'apikey') {
      await desktopAPI.connectWithAPIKey(serverURL.value, apiKey.value, label.value)
      await finishConnect()
      return
    }
    const res = await desktopAPI.loginWithPassword(serverURL.value, identifier.value, password.value, label.value)
    if (res.requires_2fa && res.challenge_token) {
      challengeToken.value = res.challenge_token
      totpCode.value = ''
      return
    }
    await finishConnect()
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  } finally {
    loading.value = false
  }
}

function cancel2FA() {
  challengeToken.value = ''
  totpCode.value = ''
  errorMsg.value = ''
}

async function finishConnect() {
  await store.refreshAccounts()
  store.notify('已安全連線並將憑證加密存於 Windows 憑證管理員', 'success')
  store.showAddAccountModal = false
  emit('close')
}
</script>

<template>
  <div class="fixed inset-x-0 top-11 bottom-0 z-40 flex items-center justify-center bg-slate-950/60 backdrop-blur-xs p-4">
    <div
      class="w-full max-w-md rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 shadow-2xl overflow-hidden"
    >
      <div class="px-6 py-4 border-b border-slate-200/80 dark:border-slate-800 flex items-center justify-between">
        <div class="flex items-center gap-2.5">
          <div class="w-8 h-8 rounded-lg bg-blue-600 text-white flex items-center justify-center">
            <Server class="w-4 h-4" />
          </div>
          <div>
            <h2 class="text-sm font-semibold">連線 MyCloud 伺服器</h2>
            <p class="text-[11px] text-slate-500">憑證交由 Windows Credential Manager 加密保護</p>
          </div>
        </div>
        <button
          v-if="props.closable"
          @click="emit('close')"
          class="p-1.5 rounded-lg text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
        >
          <X class="w-4 h-4" />
        </button>
      </div>

      <form @submit.prevent="submitLogin" class="p-6 space-y-4">
        <!-- 伺服器網址 -->
        <div>
          <label class="block text-xs font-medium mb-1">伺服器根網址</label>
          <div class="flex gap-2">
            <input
              v-model="serverURL"
              type="text"
              :disabled="!!challengeToken"
              placeholder="https://drive.example.com 或 http://127.0.0.1:8080"
              class="flex-1 px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:border-blue-500 outline-none"
            />
            <button
              type="button"
              @click="testConnection"
              :disabled="loading || !!challengeToken"
              class="px-3 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 transition"
            >
              測試連線
            </button>
          </div>
          <div v-if="serverInfo" class="mt-1.5 flex items-center gap-1.5 text-[11px] text-emerald-600 dark:text-emerald-400">
            <CheckCircle2 class="w-3.5 h-3.5" />
            已連線至 {{ serverInfo.app_name || 'MyCloud' }}（v{{ serverInfo.version }} · {{ serverInfo.mode }}）
          </div>
        </div>

        <!-- 登入方式切換 -->
        <div v-if="!challengeToken" class="grid grid-cols-2 gap-1 p-1 rounded-lg bg-slate-100 dark:bg-slate-800 text-xs">
          <button
            type="button"
            @click="mode = 'password'"
            :class="[
              'py-1.5 rounded-md font-medium transition flex items-center justify-center gap-1.5',
              mode === 'password' ? 'bg-white dark:bg-slate-900 shadow-xs text-blue-600 dark:text-blue-400' : 'text-slate-500',
            ]"
          >
            <ShieldCheck class="w-3.5 h-3.5" /> 帳號密碼（支援 2FA）
          </button>
          <button
            type="button"
            @click="mode = 'apikey'"
            :class="[
              'py-1.5 rounded-md font-medium transition flex items-center justify-center gap-1.5',
              mode === 'apikey' ? 'bg-white dark:bg-slate-900 shadow-xs text-blue-600 dark:text-blue-400' : 'text-slate-500',
            ]"
          >
            <KeyRound class="w-3.5 h-3.5" /> 個人 API Key
          </button>
        </div>

        <!-- 2FA 驗證階段 -->
        <div v-if="challengeToken" class="space-y-3 p-3.5 rounded-xl bg-blue-50/70 dark:bg-blue-950/40 border border-blue-200 dark:border-blue-900">
          <div class="flex items-center justify-between gap-2">
            <div class="text-xs font-medium text-blue-800 dark:text-blue-200">
              此帳號已啟用雙因素驗證（2FA），請輸入驗證器 6 位數代碼或備用救援碼：
            </div>
            <button
              type="button"
              :disabled="loading"
              class="shrink-0 text-[11px] px-2 py-1 rounded-md border border-blue-300 dark:border-blue-700 text-blue-700 dark:text-blue-300 hover:bg-blue-100 dark:hover:bg-blue-900/50"
              @click="cancel2FA"
            >
              返回修改
            </button>
          </div>
          <input
            v-model="totpCode"
            type="text"
            autofocus
            placeholder="例如：123456"
            class="w-full px-3 py-2 text-sm tracking-widest rounded-lg border border-blue-300 dark:border-blue-700 bg-white dark:bg-slate-950 outline-none"
          />
        </div>

        <!-- 帳密表單 -->
        <template v-else-if="mode === 'password'">
          <div>
            <label class="block text-xs font-medium mb-1">帳號或 Email</label>
            <input
              v-model="identifier"
              type="text"
              required
              placeholder="admin"
              class="w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:border-blue-500 outline-none"
            />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">密碼</label>
            <input
              v-model="password"
              type="password"
              required
              placeholder="請輸入密碼"
              class="w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:border-blue-500 outline-none"
            />
          </div>
          <p class="text-[11px] text-slate-500">
            登入成功後會自動向伺服器申請一組桌面專屬 API Key，不會保存您的明文密碼。
          </p>
        </template>

        <!-- API Key 表單 -->
        <template v-else>
          <div>
            <label class="block text-xs font-medium mb-1">個人 API Key</label>
            <input
              v-model="apiKey"
              type="password"
              required
              placeholder="mc_..."
              class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:border-blue-500 outline-none"
            />
          </div>
        </template>

        <!-- 伺服器別名 -->
        <div>
          <label class="block text-xs font-medium mb-1">顯示名稱（選填）</label>
          <input
            v-model="label"
            type="text"
            placeholder="例如：公司 NAS / 個人雲端"
            class="w-full px-3 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:border-blue-500 outline-none"
          />
        </div>

        <div
          v-if="errorMsg"
          class="p-2.5 rounded-lg text-xs bg-red-50 text-red-700 dark:bg-red-950/60 dark:text-red-300 border border-red-200 dark:border-red-900"
        >
          {{ errorMsg }}
        </div>

        <button
          type="submit"
          :disabled="loading"
          class="w-full py-2.5 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white text-xs font-semibold flex items-center justify-center gap-2 transition"
        >
          <Loader2 v-if="loading" class="w-4 h-4 animate-spin" />
          {{ challengeToken ? '驗證並完成連線' : '連線至 MyCloud' }}
        </button>
      </form>
    </div>
  </div>
</template>
