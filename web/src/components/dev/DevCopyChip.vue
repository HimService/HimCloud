<template>
  <!-- 開發者快速複製膠囊：點擊即複製，阻止冒泡避免觸發外層卡片的開啟事件 -->
  <button
    type="button"
    class="inline-flex max-w-full items-center gap-1.5 rounded-md border px-2 py-0.5 text-[11px] font-mono transition-colors"
    :class="stateClass"
    :title="`點擊複製${label}：\n${value}`"
    @click.stop.prevent="copy"
    @keydown.enter.stop
    @keydown.space.stop
  >
    <Check v-if="state === 'copied'" class="size-3 shrink-0" />
    <Copy v-else class="size-3 shrink-0" />
    <span class="shrink-0 font-sans font-medium">{{ label }}</span>
    <span v-if="!long" class="truncate opacity-75">{{ value }}</span>
    <span v-if="state === 'copied'" class="shrink-0 font-sans">已複製</span>
    <span v-else-if="state === 'failed'" class="shrink-0 font-sans">複製失敗</span>
  </button>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { Check, Copy } from 'lucide-vue-next'
import { copyToClipboard } from '@/utils/clipboard'

const props = defineProps<{
  label: string
  value: string
  /** 長指令（如 cURL）只顯示標籤，避免撐破版面 */
  long?: boolean
}>()

/** 「已複製 / 失敗」提示停留時間（毫秒） */
const FEEDBACK_DURATION_MS = 1800

const state = ref<'idle' | 'copied' | 'failed'>('idle')
let resetTimer = 0

async function copy() {
  const ok = await copyToClipboard(props.value)
  state.value = ok ? 'copied' : 'failed'
  window.clearTimeout(resetTimer)
  resetTimer = window.setTimeout(() => (state.value = 'idle'), FEEDBACK_DURATION_MS)
}

onBeforeUnmount(() => window.clearTimeout(resetTimer))

const stateClass = computed(() => {
  if (state.value === 'copied') return 'border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'
  if (state.value === 'failed') return 'border-rose-300 bg-rose-50 text-rose-700 dark:border-rose-700 dark:bg-rose-950/50 dark:text-rose-300'
  return 'border-slate-200 bg-slate-50 text-slate-600 hover:border-blue-300 hover:text-blue-700 dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-300 dark:hover:border-blue-700 dark:hover:text-blue-300'
})
</script>
