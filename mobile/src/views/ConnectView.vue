<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Cloud, KeyRound, Lock, Server, ShieldCheck } from 'lucide-vue-next'
import { useSessionStore } from '@/stores/sessionStore'

const router = useRouter()
const session = useSessionStore()

const authTab = ref<'password' | 'apikey'>('password')
const serverUrl = ref('')
const identifier = ref('')
const password = ref('')
const apiKey = ref('')
const serverLabel = ref('')

// 2FA 狀態
const challengeToken = ref('')
const totpCode = ref('')
const errorMessage = ref('')

async function handleSubmit() {
  errorMessage.value = ''
  try {
    if (authTab.value === 'apikey') {
      await session.connectWithApiKey(serverUrl.value, apiKey.value, serverLabel.value)
      await router.replace({ name: 'home' })
      return
    }

    if (challengeToken.value) {
      await session.complete2FALogin(serverUrl.value, challengeToken.value, totpCode.value)
      await router.replace({ name: 'home' })
      return
    }

    const result = await session.loginWithPassword(serverUrl.value, identifier.value, password.value)
    if (result.requires2FA) {
      challengeToken.value = result.challengeToken
      return
    }
    await router.replace({ name: 'home' })
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '連線失敗，請檢查伺服器網址與憑證'
  }
}

function reset2FA() {
  challengeToken.value = ''
  totpCode.value = ''
  errorMessage.value = ''
}
</script>

<template>
  <div class="safe-top flex-1 flex flex-col justify-center px-5 py-8 max-w-md w-full mx-auto">
    <div class="text-center mb-8">
      <div
        class="w-16 h-16 rounded-2xl bg-blue-600 text-white mx-auto flex items-center justify-center shadow-lg shadow-blue-600/25 mb-4"
      >
        <Cloud class="w-9 h-9" />
      </div>
      <h1 class="text-2xl font-bold tracking-tight">MyCloud Mobile</h1>
      <p class="text-sm text-slate-500 dark:text-slate-400 mt-1">
        連線至您的自架 MyCloud 伺服器
      </p>
    </div>

    <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-5 shadow-sm">
      <!-- 切換登入模式 -->
      <div v-if="!challengeToken" class="grid grid-cols-2 gap-1 p-1 rounded-xl bg-slate-100 dark:bg-slate-800 mb-5">
        <button
          type="button"
          class="py-2 rounded-lg text-xs font-semibold transition-all"
          :class="
            authTab === 'password'
              ? 'bg-white dark:bg-slate-900 text-blue-600 dark:text-blue-400 shadow-xs'
              : 'text-slate-500 dark:text-slate-400'
          "
          @click="authTab = 'password'"
        >
          帳號密碼登入
        </button>
        <button
          type="button"
          class="py-2 rounded-lg text-xs font-semibold transition-all"
          :class="
            authTab === 'apikey'
              ? 'bg-white dark:bg-slate-900 text-blue-600 dark:text-blue-400 shadow-xs'
              : 'text-slate-500 dark:text-slate-400'
          "
          @click="authTab = 'apikey'"
        >
          API Key 直連
        </button>
      </div>

      <form class="space-y-4" @submit.prevent="handleSubmit">
        <div>
          <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
            伺服器網址
          </label>
          <div class="relative">
            <Server class="w-4 h-4 text-slate-400 absolute left-3 top-3" />
            <input
              v-model="serverUrl"
              type="text"
              inputmode="url"
              autocapitalize="off"
              autocorrect="off"
              required
              :disabled="Boolean(challengeToken)"
              placeholder="cloud.example.com 或 192.168.1.10:8080"
              class="w-full pl-9 pr-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm focus:outline-none focus:border-blue-500 disabled:opacity-60"
            />
          </div>
        </div>

        <!-- 2FA 驗證碼輸入階段 -->
        <template v-if="challengeToken">
          <div class="p-3 rounded-xl bg-blue-50 dark:bg-blue-950/50 text-xs text-blue-700 dark:text-blue-300 flex gap-2">
            <ShieldCheck class="w-4 h-4 shrink-0 mt-0.5" />
            <span>此帳號已啟用兩步驟驗證，請輸入驗證器 6 位數驗證碼或一次性備用救援碼。</span>
          </div>
          <div>
            <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
              2FA 驗證碼 / 救援碼
            </label>
            <input
              v-model="totpCode"
              type="text"
              required
              autocomplete="one-time-code"
              placeholder="123456"
              class="w-full px-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm tracking-widest text-center font-mono focus:outline-none focus:border-blue-500"
            />
          </div>
          <button
            type="button"
            class="text-xs text-slate-500 hover:underline"
            @click="reset2FA"
          >
            返回重新輸入帳號密碼
          </button>
        </template>

        <!-- 帳號密碼表單 -->
        <template v-else-if="authTab === 'password'">
          <div>
            <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
              帳號或 Email
            </label>
            <input
              v-model="identifier"
              type="text"
              required
              autocomplete="username"
              placeholder="admin 或 user@example.com"
              class="w-full px-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm focus:outline-none focus:border-blue-500"
            />
          </div>
          <div>
            <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
              密碼
            </label>
            <div class="relative">
              <Lock class="w-4 h-4 text-slate-400 absolute left-3 top-3" />
              <input
                v-model="password"
                type="password"
                required
                autocomplete="current-password"
                placeholder="輸入登入密碼"
                class="w-full pl-9 pr-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm focus:outline-none focus:border-blue-500"
              />
            </div>
          </div>
        </template>

        <!-- API Key 直連表單 -->
        <template v-else>
          <div>
            <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
              個人 API Key（需具備 read / write 權限）
            </label>
            <div class="relative">
              <KeyRound class="w-4 h-4 text-slate-400 absolute left-3 top-3" />
              <input
                v-model="apiKey"
                type="password"
                required
                placeholder="mc_xxxxxxxxxxxxxxxx"
                class="w-full pl-9 pr-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm font-mono focus:outline-none focus:border-blue-500"
              />
            </div>
          </div>
          <div>
            <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
              伺服器暱稱（選填）
            </label>
            <input
              v-model="serverLabel"
              type="text"
              placeholder="例如：家用 NAS"
              class="w-full px-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm focus:outline-none focus:border-blue-500"
            />
          </div>
        </template>

        <p
          v-if="errorMessage"
          class="text-xs text-red-600 dark:text-red-400 bg-red-50 dark:bg-red-950/40 rounded-xl px-3 py-2"
        >
          {{ errorMessage }}
        </p>

        <button
          type="submit"
          :disabled="session.loading"
          class="w-full py-3 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold shadow-sm disabled:opacity-50 transition-colors"
        >
          {{ session.loading ? '連線驗證中...' : challengeToken ? '驗證並登入' : '連線伺服器' }}
        </button>
      </form>
    </div>

    <button
      v-if="session.servers.length > 0"
      type="button"
      class="mt-4 text-xs text-center text-slate-500 hover:text-blue-600"
      @click="router.replace({ name: 'home' })"
    >
      返回已連線伺服器（{{ session.activeServer?.name }}）
    </button>
  </div>
</template>
