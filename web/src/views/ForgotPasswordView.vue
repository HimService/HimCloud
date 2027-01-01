<template>
  <main class="min-h-dvh grid place-items-center px-4 py-8 bg-slate-50 dark:bg-slate-950 text-slate-900 dark:text-white">
    <section class="w-full max-w-[420px] rounded-3xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-8 shadow-xl space-y-6">
      <header class="text-center space-y-1">
        <h1 class="text-2xl font-bold">{{ token ? '設定新密碼' : '忘記密碼' }}</h1>
        <p class="text-sm text-slate-500">
          {{ token ? '請為您的帳號設定一組至少 8 字元的新密碼' : '輸入您的帳號或電子郵件以接收重設連結' }}
        </p>
      </header>

      <form v-if="!token" class="space-y-4" @submit.prevent="requestReset">
        <div>
          <label class="block text-sm font-medium mb-1">帳號或電子郵件</label>
          <input v-model="identifier" required placeholder="輸入帳號或 Email" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm" />
        </div>
        <TurnstileWidget
          v-if="turnstileEnabled && turnstileSiteKey"
          ref="turnstileRef"
          v-model="turnstileToken"
          :site-key="turnstileSiteKey"
          @error="(m) => (errorMsg = m)"
        />
        <p v-if="notice" class="p-3 rounded-xl bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 text-sm">{{ notice }}</p>
        <p v-if="errorMsg" class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/60 text-rose-600 dark:text-rose-300 text-sm">{{ errorMsg }}</p>
        <button type="submit" :disabled="submitting" class="w-full py-3 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white font-semibold text-sm">
          {{ submitting ? '寄送中...' : '寄送重設密碼郵件' }}
        </button>
      </form>

      <form v-else class="space-y-4" @submit.prevent="confirmReset">
        <div>
          <label class="block text-sm font-medium mb-1">新密碼</label>
          <input v-model="newPassword" type="password" required minlength="8" placeholder="至少 8 個字元" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm" />
        </div>
        <TurnstileWidget
          v-if="turnstileEnabled && turnstileSiteKey"
          ref="turnstileRef"
          v-model="turnstileToken"
          :site-key="turnstileSiteKey"
          @error="(m) => (errorMsg = m)"
        />
        <p v-if="notice" class="p-3 rounded-xl bg-emerald-50 dark:bg-emerald-950/60 text-emerald-700 dark:text-emerald-300 text-sm">{{ notice }}</p>
        <p v-if="errorMsg" class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/60 text-rose-600 dark:text-rose-300 text-sm">{{ errorMsg }}</p>
        <button type="submit" :disabled="submitting" class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-700 disabled:opacity-60 text-white font-semibold text-sm">
          {{ submitting ? '更新中...' : '確認重設密碼' }}
        </button>
      </form>

      <div class="text-center text-xs text-slate-500">
        <RouterLink to="/login" class="text-blue-600 hover:underline font-medium">返回登入頁</RouterLink>
      </div>
    </section>
  </main>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { apiRequest } from '@/api/client'
import TurnstileWidget from '@/components/TurnstileWidget.vue'

const route = useRoute()
const token = computed(() => String(route.query.token || '').trim())

const identifier = ref('')
const newPassword = ref('')
const submitting = ref(false)
const notice = ref('')
const errorMsg = ref('')
const turnstileEnabled = ref(false)
const turnstileSiteKey = ref('')
const turnstileToken = ref('')
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)

onMounted(async () => {
  try {
    const res = await apiRequest<{
      features: {
        turnstile_enabled?: boolean
        turnstile_site_key?: string
        turnstile_protect_forgot?: boolean
      }
    }>('/api/v1/public/features')
    turnstileEnabled.value = Boolean(res.features.turnstile_enabled && res.features.turnstile_protect_forgot)
    turnstileSiteKey.value = res.features.turnstile_site_key || ''
  } catch {
    // 忽略公開開關讀取失敗
  }
})

async function requestReset() {
  submitting.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ message: string }>('/api/v1/auth/forgot-password', {
      method: 'POST',
      body: JSON.stringify({
        identifier: identifier.value,
        turnstile_token: turnstileToken.value || undefined,
      }),
    })
    notice.value = res.message
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '寄送失敗'
    turnstileRef.value?.reset()
  } finally {
    submitting.value = false
  }
}

async function confirmReset() {
  submitting.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ message: string }>('/api/v1/auth/reset-password', {
      method: 'POST',
      body: JSON.stringify({ token: token.value, new_password: newPassword.value }),
    })
    notice.value = res.message
    newPassword.value = ''
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '重設密碼失敗'
  } finally {
    submitting.value = false
  }
}
</script>
