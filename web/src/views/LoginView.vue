<template>
  <main class="sky relative isolate grid grid-cols-1 min-h-dvh place-items-center px-4 py-8 text-slate-900 dark:text-white">
    <img v-if="brand.background" :src="brand.background" alt="" class="absolute inset-0 -z-10 size-full object-cover" />
    <svg v-else aria-hidden="true" viewBox="0 0 1600 700" preserveAspectRatio="none" class="absolute inset-0 -z-10 size-full dark:opacity-30">
      <defs>
        <linearGradient id="mist" x2="0" y2="1">
          <stop stop-color="#93bdf6"/>
          <stop offset=".67" stop-color="#effaff"/>
        </linearGradient>
        <linearGradient id="ridge" x2=".2" y2="1">
          <stop stop-color="#619bf0"/>
          <stop offset="1" stop-color="#c4e7ff"/>
        </linearGradient>
      </defs>
      <path fill="url(#mist)" d="M0 332 95 356 183 318 225 325 321 279 377 312 414 316 540 390 830 430 1070 378 1200 303 1242 311 1372 247 1470 304 1600 323V700H0Z"/>
      <path fill="url(#ridge)" d="M0 298 Q110 315 227 396T460 463L860 540 1150 446 1270 397 1320 392 1470 348 1600 293V700H0Z"/>
      <path fill="#5794ea" opacity=".58" d="M0 416Q110 413 302 512T755 607Q1100 599 1310 509T1600 406V700H0Z"/>
      <path fill="#3577dc" opacity=".65" d="M0 477C217 512 355 650 790 674S1360 503 1600 502V700H0Z"/>
      <path fill="#255bc1" opacity=".72" d="M0 555Q123 569 291 647L474 700H0ZM1100 700Q1380 659 1600 552V700Z"/>
    </svg>
    <section class="w-full max-w-[420px] rounded-3xl border border-white bg-white px-6 py-9 shadow-[0_20px_65px_-18px_#193f7840,0_2px_8px_#163f8010] sm:p-10 dark:border-slate-700 dark:bg-slate-900">
      <header class="mb-8 text-center">
        <img v-if="brand.logo" :src="brand.logo" alt="" class="object-contain shrink-0 mx-auto mb-4 size-14" />
        <div v-else class="grid place-items-center bg-linear-to-br from-blue-400 via-blue-500 to-blue-700 text-white rounded-2xl shadow-lg shadow-blue-500/25 shrink-0 mx-auto mb-4 size-14">
          <Cloud :size="32" aria-hidden="true" />
        </div>
        <h1 class="wrap-anywhere text-[26px] font-bold tracking-tight">{{ brand.name }}</h1>
        <p class="mt-1 text-sm text-slate-500 dark:text-slate-300">{{ brand.welcome }}</p>
      </header>
      <form class="grid grid-cols-1 gap-5" @submit.prevent="submit">
        <div>
          <label for="identifier">帳號或電子郵件</label>
          <div class="field">
            <UserRound aria-hidden="true" />
            <input id="identifier" v-model="identifier" required autocomplete="username" autocapitalize="none" spellcheck="false" placeholder="輸入帳號或電子郵件" />
          </div>
        </div>
        <div>
          <label for="password">密碼</label>
          <div class="field">
            <LockKeyhole aria-hidden="true" />
            <input id="password" v-model="password" :type="visible ? 'text' : 'password'" required autocomplete="current-password" placeholder="輸入密碼" />
            <button type="button" :aria-label="visible ? '隱藏密碼' : '顯示密碼'" class="grid size-11 shrink-0 cursor-pointer place-items-center rounded-lg hover:text-blue-500" @click="visible = !visible">
              <component :is="visible ? EyeOff : Eye" :size="18" />
            </button>
          </div>
        </div>
        <TurnstileWidget
          v-if="publicFeatures.turnstile_enabled && publicFeatures.turnstile_protect_login && publicFeatures.turnstile_site_key"
          ref="turnstileRef"
          v-model="turnstileToken"
          :site-key="publicFeatures.turnstile_site_key"
          @error="(m) => (errorMsg = m)"
        />
        <p v-if="errorMsg" role="alert" class="rounded-lg bg-red-50 p-3 text-sm text-red-700 dark:bg-red-950 dark:text-red-200">{{ errorMsg }}</p>
        <button type="submit" :disabled="submitting" class="mt-1 flex h-12 cursor-pointer items-center justify-center gap-2 rounded-xl bg-blue-600 font-semibold text-white shadow-md shadow-blue-600/20 transition-colors hover:bg-blue-700 focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-blue-500 disabled:cursor-wait disabled:opacity-70">
          {{ submitting ? '驗證中…' : '登入' }}
          <LoaderCircle v-if="submitting" class="motion-safe:animate-spin" :size="18" />
          <ArrowRight v-else :size="18" />
        </button>
      </form>
      <div v-if="publicFeatures.registration_enabled || publicFeatures.password_reset_enabled" class="mt-5 flex items-center justify-between text-xs text-slate-500">
        <RouterLink v-if="publicFeatures.registration_enabled" to="/register" class="text-blue-600 hover:underline font-medium">建立新帳號</RouterLink>
        <span v-else />
        <RouterLink v-if="publicFeatures.password_reset_enabled" to="/forgot-password" class="text-blue-600 hover:underline font-medium">忘記密碼？</RouterLink>
      </div>
      <p v-if="brand.footer" class="mt-6 text-xs text-center text-slate-500 wrap-anywhere">{{ brand.footer }}</p>
    </section>
  </main>
</template>

<style scoped>
@reference "tailwindcss";
.sky {
  background: radial-gradient(circle at 77% 30%, #fff 0 3vw, transparent 3.1vw),
    linear-gradient(#c7e3ff, #f5fbff 49%, #fff);
}
.sky:where(.dark *) { background: #0b1933; }
label { @apply mb-2 block text-sm font-semibold; }
.field {
  @apply flex items-center gap-3 rounded-xl border border-slate-300 pl-4 text-slate-500 transition-shadow focus-within:border-blue-500 focus-within:text-blue-600 focus-within:ring-4 focus-within:ring-blue-500/10;
}
.field > svg { @apply size-[18px] shrink-0; }
input { @apply h-12 min-w-0 flex-1 text-base text-slate-900 outline-none placeholder:text-slate-400 sm:text-sm; }
.field:where(.dark *):not(:focus-within) { border-color: #475569; color: #94a3b8; }
input:where(.dark *) { color: white; }
</style>

<script setup lang="ts">
import { brand } from '@/branding'
import { ref, onMounted } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { Cloud, UserRound, LockKeyhole, Eye, EyeOff, ArrowRight, LoaderCircle } from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'
import { apiRequest } from '@/api/client'
import TurnstileWidget from '@/components/TurnstileWidget.vue'

const auth = useAuthStore()
const router = useRouter()

const identifier = ref('')
const visible = ref(false)
const password = ref('')
const submitting = ref(false)
const errorMsg = ref('')
const turnstileToken = ref('')
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)
const publicFeatures = ref({
  registration_enabled: false,
  password_reset_enabled: false,
  turnstile_enabled: false,
  turnstile_site_key: '',
  turnstile_protect_login: false,
})

onMounted(async () => {
  try {
    const res = await apiRequest<{
      features: {
        registration_enabled: boolean
        password_reset_enabled: boolean
        turnstile_enabled?: boolean
        turnstile_site_key?: string
        turnstile_protect_login?: boolean
      }
    }>('/api/v1/public/features')
    publicFeatures.value = {
      registration_enabled: Boolean(res.features.registration_enabled),
      password_reset_enabled: Boolean(res.features.password_reset_enabled),
      turnstile_enabled: Boolean(res.features.turnstile_enabled),
      turnstile_site_key: res.features.turnstile_site_key || '',
      turnstile_protect_login: Boolean(res.features.turnstile_protect_login),
    }
  } catch {
    // 忽略公開開關查詢失敗
  }
})

async function submit() {
  submitting.value = true
  errorMsg.value = ''
  try {
    const result = await auth.login(identifier.value, password.value, turnstileToken.value || undefined)
    if (result.totpRequired) {
      await router.push({ name: 'login-2fa' })
      return
    }
    await router.push({ name: 'home' })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '登入失敗'
    turnstileRef.value?.reset()
  } finally {
    submitting.value = false
  }
}
</script>
