<template>
  <Teleport to="body">
    <div
      v-if="store.current"
      class="fixed inset-0 z-[110] bg-slate-950/60 backdrop-blur-[1px] flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      @click.self="store.cancel()"
    >
      <form
        class="w-full max-w-md rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-2xl p-6 space-y-4"
        @submit.prevent="handleSubmit"
      >
        <div class="space-y-1.5">
          <h3 :id="titleId" class="text-base font-bold text-slate-900 dark:text-slate-100">
            {{ store.current.title }}
          </h3>
          <p v-if="store.current.message" class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
            {{ store.current.message }}
          </p>
        </div>

        <div class="space-y-3">
          <div class="relative">
            <input
              ref="primaryInputRef"
              v-model="value"
              :type="effectiveInputType"
              :placeholder="store.current.placeholder"
              autocomplete="off"
              class="w-full px-3.5 py-2.5 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500"
              :class="store.current.inputType === 'password' ? 'pr-10' : ''"
            />
            <button
              v-if="store.current.inputType === 'password'"
              type="button"
              class="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
              :aria-label="showPassword ? '隱藏密碼' : '顯示密碼'"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" class="w-4 h-4" />
              <Eye v-else class="w-4 h-4" />
            </button>
          </div>

          <div v-if="store.current.requireConfirm" class="relative">
            <input
              v-model="confirmValue"
              :type="effectiveInputType"
              :placeholder="store.current.confirmPlaceholder"
              autocomplete="off"
              class="w-full px-3.5 py-2.5 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500"
              :class="store.current.inputType === 'password' ? 'pr-10' : ''"
            />
          </div>

          <p v-if="errorMsg" role="alert" class="text-xs text-rose-600 dark:text-rose-400 font-medium">
            {{ errorMsg }}
          </p>
        </div>

        <div class="flex justify-end gap-2 pt-1">
          <button
            type="button"
            class="px-4 py-2 text-xs font-medium rounded-xl border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
            @click="store.cancel()"
          >
            {{ store.current.cancelText }}
          </button>
          <button
            type="submit"
            class="px-4 py-2 text-xs font-medium rounded-xl bg-blue-600 hover:bg-blue-700 text-white shadow-sm"
          >
            {{ store.current.confirmText }}
          </button>
        </div>
      </form>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { Eye, EyeOff } from 'lucide-vue-next'
import { useInputDialogStore } from '@/stores/inputDialog'

const store = useInputDialogStore()
const titleId = 'mycloud-input-dialog-title'
const primaryInputRef = ref<HTMLInputElement | null>(null)
const value = ref('')
const confirmValue = ref('')
const showPassword = ref(false)
const errorMsg = ref('')

const effectiveInputType = computed(() => {
  if (store.current?.inputType === 'password') {
    return showPassword.value ? 'text' : 'password'
  }
  return 'text'
})

watch(
  () => store.current,
  async (req) => {
    errorMsg.value = ''
    showPassword.value = false
    confirmValue.value = ''
    value.value = req?.initialValue ?? ''
    if (req) {
      await nextTick()
      primaryInputRef.value?.focus()
      if (req.inputType === 'text' && req.initialValue) {
        // 重新命名檔案時預設選取主檔名（不含副檔名），貼近桌面檔案總管習慣
        const dotIdx = req.initialValue.lastIndexOf('.')
        if (dotIdx > 0) {
          primaryInputRef.value?.setSelectionRange(0, dotIdx)
        } else {
          primaryInputRef.value?.select()
        }
      }
    }
  },
)

function handleSubmit() {
  const req = store.current
  if (!req) return
  errorMsg.value = ''

  const raw = req.inputType === 'password' ? value.value : value.value.trim()
  if (!req.allowEmpty && raw.length === 0) {
    errorMsg.value = req.inputType === 'password' ? '請輸入密碼' : '此欄位不可為空'
    primaryInputRef.value?.focus()
    return
  }

  if (raw.length > 0 && req.minLength > 0 && raw.length < req.minLength) {
    errorMsg.value = `至少需要輸入 ${req.minLength} 個字元`
    primaryInputRef.value?.focus()
    return
  }

  if (req.requireConfirm && value.value !== confirmValue.value) {
    errorMsg.value = '兩次輸入的內容不一致，請重新確認'
    return
  }

  if (req.validator) {
    const customErr = req.validator(raw)
    if (customErr) {
      errorMsg.value = customErr
      primaryInputRef.value?.focus()
      return
    }
  }

  store.submit(raw)
}

function handleKeydown(e: KeyboardEvent) {
  if (!store.isOpen) return
  if (e.key === 'Escape') {
    e.preventDefault()
    e.stopImmediatePropagation()
    store.cancel()
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown, true)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown, true)
})
</script>
