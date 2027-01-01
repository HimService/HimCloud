<template>
  <main class="min-h-dvh grid place-items-center px-4 py-8 bg-slate-50 dark:bg-slate-950 text-slate-900 dark:text-white">
    <section class="w-full max-w-[420px] rounded-3xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-8 shadow-xl space-y-6">
      <header class="text-center space-y-1">
        <h1 class="text-2xl font-bold">建立新帳號</h1>
        <p class="text-sm text-slate-500">註冊 {{ brand.name }} 個人雲端硬碟</p>
      </header>

      <div v-if="loaded && !regEnabled" class="p-4 rounded-xl bg-amber-50 dark:bg-amber-950/40 text-amber-800 dark:text-amber-200 text-sm text-center space-y-3">
        <p>管理員目前未開放自助註冊，請聯繫系統管理員建立帳號。</p>
        <RouterLink to="/login" class="inline-block px-4 py-2 rounded-lg bg-blue-600 text-white text-xs font-medium">
          返回登入頁
        </RouterLink>
      </div>

      <form v-else class="space-y-4" @submit.prevent="submit">
        <div>
          <label class="block text-sm font-medium mb-1">使用者帳號</label>
          <input v-model="username" required minlength="3" maxlength="32" placeholder="至少 3 個字元" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm" />
        </div>
        <div>
          <label class="block text-sm font-medium mb-1">電子郵件</label>
          <input v-model="email" type="email" required placeholder="you@example.com" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm" />
        </div>
        <div>
          <label class="block text-sm font-medium mb-1">密碼</label>
          <input v-model="password" type="password" required minlength="8" placeholder="至少 8 個字元" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm" />
        </div>
        <div v-if="requireInvite || inviteCode">
          <label class="block text-sm font-medium mb-1">
            邀請碼 <span v-if="requireInvite" class="text-rose-500">*</span>
          </label>
          <input v-model="inviteCode" :required="requireInvite" placeholder="輸入管理員提供的邀請碼" class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm font-mono uppercase" />
        </div>

        <TurnstileWidget
          v-if="turnstileEnabled && turnstileSiteKey"
          ref="turnstileRef"
          v-model="turnstileToken"
          :site-key="turnstileSiteKey"
          @error="(m) => (errorMsg = m)"
        />

        <p v-if="errorMsg" class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/60 text-rose-600 dark:text-rose-300 text-sm">{{ errorMsg }}</p>

        <button type="submit" :disabled="submitting" class="w-full py-3 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white font-semibold text-sm">
          {{ submitting ? '註冊中...' : '立即註冊' }}
        </button>

        <div class="text-center text-xs text-slate-500">
          已經有帳號了？
          <RouterLink to="/login" class="text-blue-600 hover:underline font-medium">前往登入</RouterLink>
        </div>
      </form>
    </section>
  </main>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { brand } from '@/branding'
import { apiRequest } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import TurnstileWidget from '@/components/TurnstileWidget.vue'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()

const loaded = ref(false)
const regEnabled = ref(false)
const requireInvite = ref(true)
const username = ref('')
const email = ref('')
const password = ref('')
const inviteCode = ref(String(route.query.invite || ''))
const submitting = ref(false)
const errorMsg = ref('')
const turnstileEnabled = ref(false)
const turnstileSiteKey = ref('')
const turnstileToken = ref('')
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)

onMounted(async () => {
  try {
    const res = await apiRequest<{
      features: {
        registration_enabled: boolean
        registration_require_invite: boolean
        turnstile_enabled?: boolean
        turnstile_site_key?: string
        turnstile_protect_register?: boolean
      }
    }>('/api/v1/public/features')
    regEnabled.value = res.features.registration_enabled
    requireInvite.value = res.features.registration_require_invite
    turnstileEnabled.value = Boolean(res.features.turnstile_enabled && res.features.turnstile_protect_register)
    turnstileSiteKey.value = res.features.turnstile_site_key || ''
  } finally {
    loaded.value = true
  }
})

async function submit() {
  submitting.value = true
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({
        username: username.value,
        email: email.value,
        password: password.value,
        invite_code: inviteCode.value,
        turnstile_token: turnstileToken.value || undefined,
      }),
    })
    await auth.bootstrap()
    await router.push({ name: 'home' })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '註冊失敗'
    turnstileRef.value?.reset()
  } finally {
    submitting.value = false
  }
}
</script>
