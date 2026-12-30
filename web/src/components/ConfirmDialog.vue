<template>
  <Teleport to="body">
    <Transition name="confirm-fade">
      <div
        v-if="confirmStore.current"
        class="fixed inset-0 z-[100] bg-black/60 backdrop-blur-[1px] flex items-center justify-center p-4"
        role="alertdialog"
        aria-modal="true"
        :aria-labelledby="TITLE_ELEMENT_ID"
        :aria-describedby="DESC_ELEMENT_ID"
        @click.self="onBackdropClick"
      >
        <div
          class="bg-white dark:bg-slate-900 rounded-2xl max-w-md w-full p-6 shadow-2xl border border-slate-200 dark:border-slate-800 space-y-4"
        >
          <!-- 標題與風險圖示 -->
          <div class="flex items-start gap-3.5">
            <div
              class="shrink-0 w-10 h-10 rounded-xl flex items-center justify-center"
              :class="iconContainerClass"
            >
              <ShieldAlert v-if="confirmStore.current.severity === 'danger'" class="w-5 h-5" />
              <AlertTriangle v-else-if="confirmStore.current.severity === 'warning'" class="w-5 h-5" />
              <Info v-else class="w-5 h-5" />
            </div>

            <div class="min-w-0 flex-1 space-y-1">
              <h3 :id="TITLE_ELEMENT_ID" class="font-bold text-base text-slate-900 dark:text-slate-100">
                {{ confirmStore.current.title }}
              </h3>
              <p :id="DESC_ELEMENT_ID" class="text-sm text-slate-600 dark:text-slate-300 leading-relaxed whitespace-pre-line break-words">
                {{ confirmStore.current.message }}
              </p>
            </div>
          </div>

          <!-- 補充警示區塊（例如目標清單或不可復原提醒） -->
          <div
            v-if="confirmStore.current.detail"
            class="px-3.5 py-2.5 rounded-xl text-xs leading-relaxed border whitespace-pre-line break-words"
            :class="detailBoxClass"
          >
            {{ confirmStore.current.detail }}
          </div>

          <!-- 高風險操作關鍵字輸入防呆 -->
          <div v-if="confirmStore.current.requireText" class="space-y-1.5">
            <label :for="INPUT_ELEMENT_ID" class="block text-xs font-medium text-slate-600 dark:text-slate-300">
              {{ confirmStore.current.requireTextLabel }}
            </label>
            <input
              :id="INPUT_ELEMENT_ID"
              ref="requireInputRef"
              v-model="typedText"
              type="text"
              autocomplete="off"
              spellcheck="false"
              :placeholder="confirmStore.current.requireText"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-rose-500/40"
              @keydown.enter.prevent="onConfirmClick"
            />
          </div>

          <!-- 操作按鈕列：預設聚焦於「取消」以避免誤按 Enter 觸發危險操作 -->
          <div class="flex items-center justify-end gap-2 pt-2">
            <button
              ref="cancelButtonRef"
              type="button"
              class="px-4 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
              @click="onCancelClick"
            >
              {{ confirmStore.current.cancelText }}
            </button>
            <button
              type="button"
              :disabled="!canConfirm"
              class="px-4 py-2 text-sm rounded-lg font-medium text-white transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
              :class="confirmButtonClass"
              @click="onConfirmClick"
            >
              {{ confirmStore.current.confirmText }}
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { AlertTriangle, Info, ShieldAlert } from 'lucide-vue-next'
import { useConfirmStore } from '@/stores/confirm'

const TITLE_ELEMENT_ID = 'global-confirm-dialog-title'
const DESC_ELEMENT_ID = 'global-confirm-dialog-desc'
const INPUT_ELEMENT_ID = 'global-confirm-dialog-input'

const confirmStore = useConfirmStore()
const typedText = ref('')
const cancelButtonRef = ref<HTMLButtonElement | null>(null)
const requireInputRef = ref<HTMLInputElement | null>(null)

const canConfirm = computed(() => {
  const req = confirmStore.current
  if (!req) return false
  if (!req.requireText) return true
  return typedText.value.trim() === req.requireText
})

const iconContainerClass = computed(() => {
  switch (confirmStore.current?.severity) {
    case 'warning':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-950/70 dark:text-amber-300'
    case 'info':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
    default:
      return 'bg-rose-100 text-rose-600 dark:bg-rose-950/70 dark:text-rose-300'
  }
})

const detailBoxClass = computed(() => {
  switch (confirmStore.current?.severity) {
    case 'warning':
      return 'bg-amber-50 dark:bg-amber-950/30 border-amber-200 dark:border-amber-900 text-amber-800 dark:text-amber-200'
    case 'info':
      return 'bg-blue-50 dark:bg-blue-950/30 border-blue-200 dark:border-blue-900 text-blue-800 dark:text-blue-200'
    default:
      return 'bg-rose-50 dark:bg-rose-950/30 border-rose-200 dark:border-rose-900 text-rose-700 dark:text-rose-300'
  }
})

const confirmButtonClass = computed(() => {
  switch (confirmStore.current?.severity) {
    case 'warning':
      return 'bg-amber-600 hover:bg-amber-700'
    case 'info':
      return 'bg-blue-600 hover:bg-blue-700'
    default:
      return 'bg-rose-600 hover:bg-rose-700'
  }
})

function onCancelClick() {
  confirmStore.resolveCurrent(false)
}

function onConfirmClick() {
  if (!canConfirm.value) return
  confirmStore.resolveCurrent(true)
}

function onBackdropClick() {
  if (confirmStore.current?.closeOnBackdrop) {
    confirmStore.resolveCurrent(false)
  }
}

// 在捕獲階段優先攔截 Escape 鍵，確保僅關閉二次確認視窗而不會連帶關閉底層 Modal
function handleGlobalKeydown(event: KeyboardEvent) {
  if (!confirmStore.isOpen) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopImmediatePropagation()
    confirmStore.resolveCurrent(false)
  }
}

// 每次切換或開啟新確認請求時重置輸入並妥善配置焦點，避免誤按 Enter 觸發刪除
watch(
  () => confirmStore.current,
  async (req) => {
    typedText.value = ''
    if (!req) return
    await nextTick()
    if (req.requireText && requireInputRef.value) {
      requireInputRef.value.focus()
    } else if (cancelButtonRef.value) {
      cancelButtonRef.value.focus()
    }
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
.confirm-fade-enter-active,
.confirm-fade-leave-active {
  transition: opacity 160ms ease;
}

.confirm-fade-enter-from,
.confirm-fade-leave-to {
  opacity: 0;
}
</style>
