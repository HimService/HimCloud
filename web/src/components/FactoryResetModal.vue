<template>
  <Teleport to="body">
    <Transition name="factory-reset-fade">
      <div
        v-if="open"
        class="fixed inset-0 z-[100] bg-black/60 backdrop-blur-[1px] flex items-center justify-center p-4"
        role="alertdialog"
        aria-modal="true"
        :aria-labelledby="TITLE_ID"
        :aria-describedby="DESC_ID"
      >
        <form
          class="bg-white dark:bg-slate-900 rounded-2xl max-w-md w-full p-6 shadow-2xl border border-slate-200 dark:border-slate-800 space-y-4"
          @submit.prevent="handleSubmit"
        >
          <!-- 標題與高風險警示圖示 -->
          <div class="flex items-start gap-3.5">
            <div class="shrink-0 w-10 h-10 rounded-xl flex items-center justify-center bg-rose-100 text-rose-600 dark:bg-rose-950/70 dark:text-rose-300">
              <ShieldAlert class="w-5 h-5" />
            </div>
            <div class="min-w-0 flex-1 space-y-1">
              <h3 :id="TITLE_ID" class="font-bold text-base text-slate-900 dark:text-slate-100">
                徹底回復原廠設定（Factory Reset）
              </h3>
              <p :id="DESC_ID" class="text-sm text-slate-600 dark:text-slate-300 leading-relaxed">
                此操作將永久清空所有資料庫、使用者、節點、檔案紀錄、備份與本機儲存物件！
              </p>
            </div>
          </div>

          <div class="px-3.5 py-2.5 rounded-xl text-xs leading-relaxed border bg-rose-50 dark:bg-rose-950/30 border-rose-200 dark:border-rose-900 text-rose-700 dark:text-rose-300">
            執行後伺服器將自動關閉，所有資料皆無法復原。請輸入確認字詞與管理員目前密碼完成身分驗證。
          </div>

          <!-- 錯誤訊息提示區 -->
          <div
            v-if="errorMessage"
            role="alert"
            class="px-3.5 py-2.5 rounded-xl text-xs leading-relaxed border bg-rose-100/80 dark:bg-rose-950/60 border-rose-300 dark:border-rose-800 text-rose-800 dark:text-rose-200 font-medium"
          >
            {{ errorMessage }}
          </div>

          <!-- 1. 確認字詞 -->
          <div class="space-y-1.5">
            <label :for="CONFIRM_INPUT_ID" class="block text-xs font-medium text-slate-600 dark:text-slate-300">
              請輸入大寫「{{ FACTORY_RESET_CONFIRM_WORD }}」以確認回復原廠設定
            </label>
            <input
              :id="CONFIRM_INPUT_ID"
              ref="confirmInputRef"
              v-model="confirmText"
              type="text"
              autocomplete="off"
              spellcheck="false"
              :disabled="submitting"
              :placeholder="FACTORY_RESET_CONFIRM_WORD"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-rose-500/40 disabled:opacity-50"
            />
          </div>

          <!-- 2. 管理員目前密碼 -->
          <div class="space-y-1.5">
            <label :for="PASSWORD_INPUT_ID" class="block text-xs font-medium text-slate-600 dark:text-slate-300">
              管理員目前密碼
            </label>
            <div class="relative">
              <input
                :id="PASSWORD_INPUT_ID"
                v-model="password"
                :type="showPassword ? 'text' : 'password'"
                autocomplete="current-password"
                :disabled="submitting"
                placeholder="請輸入目前登入管理員的密碼"
                class="w-full pl-3 pr-10 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-rose-500/40 disabled:opacity-50"
              />
              <button
                type="button"
                tabindex="-1"
                :disabled="submitting"
                class="absolute right-2.5 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                :aria-label="showPassword ? '隱藏密碼' : '顯示密碼'"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" class="w-4 h-4" />
                <Eye v-else class="w-4 h-4" />
              </button>
            </div>
          </div>

          <!-- 3. 雙因素驗證碼（僅在管理員啟用 2FA 或後端要求時顯示） -->
          <div v-if="totpEnabled" class="space-y-1.5">
            <label :for="TOTP_INPUT_ID" class="block text-xs font-medium text-slate-600 dark:text-slate-300">
              雙因素驗證碼（6 位數 2FA）
            </label>
            <input
              :id="TOTP_INPUT_ID"
              v-model="totpCode"
              type="text"
              inputmode="numeric"
              autocomplete="one-time-code"
              maxlength="8"
              :disabled="submitting"
              placeholder="請輸入驗證器上的 6 位數代碼"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono tracking-widest focus:outline-none focus:ring-2 focus:ring-rose-500/40 disabled:opacity-50"
            />
          </div>

          <!-- 操作按鈕列 -->
          <div class="flex items-center justify-end gap-2 pt-2">
            <button
              type="button"
              :disabled="submitting"
              class="px-4 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors disabled:opacity-40"
              @click="handleCancel"
            >
              取消
            </button>
            <button
              type="submit"
              :disabled="!validation.valid || submitting"
              class="px-4 py-2 text-sm rounded-lg font-medium text-white bg-rose-600 hover:bg-rose-700 transition-colors disabled:opacity-40 disabled:cursor-not-allowed inline-flex items-center gap-1.5"
            >
              <Loader2 v-if="submitting" class="w-4 h-4 animate-spin" />
              {{ submitting ? '驗證並清除中...' : '永久清除全部資料' }}
            </button>
          </div>
        </form>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Eye, EyeOff, Loader2, ShieldAlert } from 'lucide-vue-next'
import { ApiError, apiRequest } from '@/api/client'
import {
  FACTORY_RESET_CONFIRM_WORD,
  buildFactoryResetPayload,
  validateFactoryResetForm,
} from '@/utils/factoryReset'

const TITLE_ID = 'factory-reset-modal-title'
const DESC_ID = 'factory-reset-modal-desc'
const CONFIRM_INPUT_ID = 'factory-reset-confirm-input'
const PASSWORD_INPUT_ID = 'factory-reset-password-input'
const TOTP_INPUT_ID = 'factory-reset-totp-input'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'completed', message: string): void
}>()

const confirmInputRef = ref<HTMLInputElement | null>(null)
const confirmText = ref('')
const password = ref('')
const totpCode = ref('')
const totpEnabled = ref(false)
const showPassword = ref(false)
const submitting = ref(false)
const errorMessage = ref('')

const validation = computed(() =>
  validateFactoryResetForm({
    confirmText: confirmText.value,
    password: password.value,
    totpEnabled: totpEnabled.value,
    totpCode: totpCode.value,
  }),
)

/**
 * 重置表單所有暫存輸入，避免敏感密碼殘留在元件記憶體中。
 */
function resetForm() {
  confirmText.value = ''
  password.value = ''
  totpCode.value = ''
  showPassword.value = false
  errorMessage.value = ''
  submitting.value = false
}

/**
 * 檢查目前管理員是否啟用 2FA，以便在送出前就主動呈現驗證碼欄位。
 */
async function checkTotpStatus() {
  try {
    const status = await apiRequest<{ enabled: boolean }>('/api/v1/auth/totp/status', {
      cache: 'no-store',
    })
    totpEnabled.value = Boolean(status.enabled)
  } catch {
    // 狀態查詢失敗時不阻斷流程；若後端要求 2FA，送出錯誤回應時會自動展開欄位
    totpEnabled.value = false
  }
}

function handleCancel() {
  if (submitting.value) return
  resetForm()
  emit('close')
}

async function handleSubmit() {
  if (submitting.value) return
  if (!validation.value.valid) {
    errorMessage.value = validation.value.reason
    return
  }

  submitting.value = true
  errorMessage.value = ''
  try {
    const payload = buildFactoryResetPayload({
      confirmText: confirmText.value,
      password: password.value,
      totpEnabled: totpEnabled.value,
      totpCode: totpCode.value,
    })
    const res = await apiRequest<{ message: string }>('/api/v1/admin/factory-reset', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    resetForm()
    emit('completed', res.message)
    emit('close')
  } catch (err) {
    if (err instanceof ApiError) {
      errorMessage.value = err.message
      // 若後端回報 401（雙因素驗證碼錯誤），自動展開 2FA 輸入欄供使用者補填
      if (err.status === 401) {
        totpEnabled.value = true
      }
    } else if (err instanceof Error) {
      errorMessage.value = err.message
    } else {
      errorMessage.value = '回復原廠設定失敗，請稍後再試'
    }
  } finally {
    submitting.value = false
  }
}

function handleGlobalKeydown(event: KeyboardEvent) {
  if (!props.open || submitting.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopImmediatePropagation()
    handleCancel()
  }
}

watch(
  () => props.open,
  async (isOpen) => {
    if (!isOpen) {
      resetForm()
      return
    }
    resetForm()
    void checkTotpStatus()
    await nextTick()
    confirmInputRef.value?.focus()
  },
)

onMounted(() => {
  window.addEventListener('keydown', handleGlobalKeydown, true)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleGlobalKeydown, true)
})
</script>

<style scoped>
.factory-reset-fade-enter-active,
.factory-reset-fade-leave-active {
  transition: opacity 160ms ease;
}

.factory-reset-fade-enter-from,
.factory-reset-fade-leave-to {
  opacity: 0;
}
</style>
