<template>
  <div class="min-h-screen flex items-center justify-center p-4 bg-slate-100 dark:bg-slate-950">
    <div class="w-full max-w-md bg-white dark:bg-slate-900 rounded-2xl shadow-lg border border-slate-200 dark:border-slate-800 p-8">
      <div class="flex items-center gap-3 mb-6">
        <img v-if="brand.logo" :src="brand.logo" alt="" class="object-contain shrink-0 size-10" />
        <div v-else class="grid place-items-center bg-blue-600 text-white rounded-xl shrink-0 size-10">
          <ShieldCheck class="w-6 h-6" />
        </div>
        <div>
          <h1 class="text-xl font-bold">雙因素驗證 (2FA)</h1>
          <p class="text-sm text-slate-500">
            {{ brand.name }}
            <span v-if="username"> · {{ username }}</span>
          </p>
        </div>
      </div>

      <p class="text-sm text-slate-600 dark:text-slate-400 mb-5 leading-relaxed">
        此帳號已啟用雙因素驗證，請開啟您的驗證器應用程式（如 Google Authenticator、Authy）並輸入 6 位數動態驗證碼。
      </p>

      <form class="space-y-5" @submit.prevent="submit">
        <div>
          <label class="block text-sm font-medium mb-2">6 位數驗證碼</label>
          <div class="grid grid-cols-6 gap-2" @paste.prevent="handlePaste">
            <input
              v-for="(_, index) in digits"
              :key="index"
              :ref="(el) => setInputRef(el, index)"
              v-model="digits[index]"
              type="text"
              inputmode="numeric"
              :autocomplete="index === 0 ? 'one-time-code' : 'off'"
              maxlength="1"
              :disabled="submitting || expired"
              :aria-label="`第 ${index + 1} 位驗證碼`"
              class="w-full h-12 text-center text-lg font-semibold rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500 disabled:opacity-50"
              @input="handleInput(index, $event)"
              @keydown="handleKeydown(index, $event)"
            />
          </div>
          <div class="mt-2 flex items-center justify-between text-xs text-slate-500">
            <span>支援直接貼上完整 6 位數驗證碼</span>
            <span :class="remainingSeconds <= 30 ? 'text-amber-600 dark:text-amber-400 font-medium' : ''">
              {{ expired ? '驗證已逾時' : `剩餘 ${formattedCountdown}` }}
            </span>
          </div>
        </div>

        <p v-if="errorMsg" class="text-sm text-red-600 dark:text-red-400">{{ errorMsg }}</p>

        <div class="space-y-2.5">
          <button
            type="submit"
            :disabled="submitting || expired || code.length !== 6"
            class="w-full py-2.5 px-4 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium transition-colors"
          >
            {{ submitting ? '驗證中...' : '驗證並登入' }}
          </button>

          <button
            type="button"
            :disabled="submitting"
            class="w-full py-2.5 px-4 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800 text-sm font-medium flex items-center justify-center gap-1.5 transition-colors"
            @click="backToLogin"
          >
            <ArrowLeft class="w-4 h-4" />
            返回登入頁面
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { brand } from '@/branding'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, type ComponentPublicInstance } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, ShieldCheck } from 'lucide-vue-next'
import { ApiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const CODE_LENGTH = 6

const auth = useAuthStore()
const router = useRouter()

const digits = ref<string[]>(Array(CODE_LENGTH).fill(''))
const inputRefs = ref<(HTMLInputElement | null)[]>(Array(CODE_LENGTH).fill(null))
const submitting = ref(false)
const errorMsg = ref('')
const expired = ref(false)
const remainingSeconds = ref(0)

let countdownTimer: number | null = null

const username = computed(() => auth.pendingTwoFactor?.username || '')
const code = computed(() => digits.value.join(''))

const formattedCountdown = computed(() => {
  const sec = Math.max(0, remainingSeconds.value)
  const mm = String(Math.floor(sec / 60)).padStart(2, '0')
  const ss = String(sec % 60).padStart(2, '0')
  return `${mm}:${ss}`
})

function setInputRef(el: Element | ComponentPublicInstance | null, index: number) {
  inputRefs.value[index] = el instanceof HTMLInputElement ? el : null
}

function focusInput(index: number) {
  const clamped = Math.max(0, Math.min(CODE_LENGTH - 1, index))
  inputRefs.value[clamped]?.focus()
}

function handleInput(index: number, event: Event) {
  const target = event.target as HTMLInputElement
  const onlyDigits = target.value.replace(/\D/g, '')

  if (!onlyDigits) {
    digits.value[index] = ''
    return
  }

  // 若瀏覽器自動填入多碼（例如 iOS/Android One-Time Code），依序分配至各格
  if (onlyDigits.length > 1) {
    fillFromString(onlyDigits)
    return
  }

  digits.value[index] = onlyDigits[0]
  if (index < CODE_LENGTH - 1) {
    focusInput(index + 1)
  }

  if (code.value.length === CODE_LENGTH && !submitting.value && !expired.value) {
    void submit()
  }
}

function handleKeydown(index: number, event: KeyboardEvent) {
  if (event.key === 'Backspace') {
    if (digits.value[index]) {
      digits.value[index] = ''
    } else if (index > 0) {
      digits.value[index - 1] = ''
      focusInput(index - 1)
    }
    event.preventDefault()
    return
  }
  if (event.key === 'ArrowLeft' && index > 0) {
    focusInput(index - 1)
    event.preventDefault()
  } else if (event.key === 'ArrowRight' && index < CODE_LENGTH - 1) {
    focusInput(index + 1)
    event.preventDefault()
  }
}

function handlePaste(event: ClipboardEvent) {
  if (submitting.value || expired.value) return
  const text = event.clipboardData?.getData('text') || ''
  fillFromString(text)
}

function fillFromString(raw: string) {
  const cleaned = raw.replace(/\D/g, '').slice(0, CODE_LENGTH)
  if (!cleaned) return
  for (let i = 0; i < CODE_LENGTH; i++) {
    digits.value[i] = cleaned[i] || ''
  }
  if (cleaned.length === CODE_LENGTH) {
    focusInput(CODE_LENGTH - 1)
    void submit()
  } else {
    focusInput(cleaned.length)
  }
}

function resetInputs() {
  digits.value = Array(CODE_LENGTH).fill('')
  void nextTick(() => focusInput(0))
}

function syncCountdown() {
  if (!auth.pendingTwoFactor) {
    remainingSeconds.value = 0
    expired.value = true
    return
  }
  const diff = Math.ceil((auth.pendingTwoFactor.expiresAt - Date.now()) / 1000)
  remainingSeconds.value = Math.max(0, diff)
  if (diff <= 0) {
    expired.value = true
    errorMsg.value = '2FA 驗證工作階段已逾時，請返回重新登入'
    stopCountdown()
  }
}

function stopCountdown() {
  if (countdownTimer !== null) {
    window.clearInterval(countdownTimer)
    countdownTimer = null
  }
}

async function submit() {
  if (submitting.value || expired.value || code.value.length !== CODE_LENGTH) return
  submitting.value = true
  errorMsg.value = ''
  try {
    await auth.verifyTwoFactor(code.value)
    await router.push({ name: 'home' })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '驗證失敗'
    if (err instanceof ApiError && err.data?.challenge_expired) {
      expired.value = true
      auth.clearPendingTwoFactor()
      stopCountdown()
      return
    }
    resetInputs()
  } finally {
    submitting.value = false
  }
}

async function backToLogin() {
  auth.clearPendingTwoFactor()
  await router.push({ name: 'login' })
}

onMounted(() => {
  if (!auth.hasPendingTwoFactor) {
    void router.replace({ name: 'login' })
    return
  }
  syncCountdown()
  countdownTimer = window.setInterval(syncCountdown, 1000)
  void nextTick(() => focusInput(0))
})

onBeforeUnmount(() => {
  stopCountdown()
})
</script>
