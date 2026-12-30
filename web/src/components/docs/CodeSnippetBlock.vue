<template>
  <div class="rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-950 text-slate-100 overflow-hidden">
    <!-- 頂部語言切換與複製按鈕列 -->
    <div class="flex items-center justify-between gap-2 px-3 py-2 bg-slate-900 border-b border-slate-800">
      <div class="flex items-center gap-1 overflow-x-auto">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="px-2.5 py-1 rounded-md text-xs font-medium whitespace-nowrap transition-colors"
          :class="
            activeTabId === tab.id
              ? 'bg-blue-600 text-white'
              : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800'
          "
          @click="activeTabId = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium text-slate-300 hover:text-white hover:bg-slate-800 transition-colors shrink-0"
        :title="copied ? '已複製' : '複製程式碼'"
        @click="copyCurrentCode"
      >
        <Check v-if="copied" class="w-3.5 h-3.5 text-emerald-400" />
        <Copy v-else class="w-3.5 h-3.5" />
        <span>{{ copied ? '已複製' : copyError ? '複製失敗' : '複製' }}</span>
      </button>
    </div>

    <!-- 程式碼內容 -->
    <pre class="p-4 text-xs leading-relaxed font-mono overflow-x-auto text-slate-100"><code>{{ activeTab?.code || '' }}</code></pre>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Check, Copy } from 'lucide-vue-next'
import type { CodeTab } from '@/data/apiDocs'

const props = defineProps<{
  tabs: CodeTab[]
}>()

const activeTabId = ref(props.tabs[0]?.id ?? '')
const copied = ref(false)
const copyError = ref(false)
let resetTimer: number | undefined

// 當外部 tabs 變動且目前分頁不存在時，自動切回第一個分頁
watch(
  () => props.tabs,
  (nextTabs) => {
    if (!nextTabs.some((t) => t.id === activeTabId.value)) {
      activeTabId.value = nextTabs[0]?.id ?? ''
    }
  }
)

const activeTab = computed(() => props.tabs.find((t) => t.id === activeTabId.value) ?? props.tabs[0])

async function copyCurrentCode() {
  const text = activeTab.value?.code ?? ''
  if (!text) return
  copyError.value = false

  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text)
    } else {
      // HTTP 本機環境（非 HTTPS）下的 Clipboard 相容回退方案
      const textarea = document.createElement('textarea')
      textarea.value = text
      textarea.style.position = 'fixed'
      textarea.style.opacity = '0'
      document.body.appendChild(textarea)
      textarea.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(textarea)
      if (!ok) throw new Error('execCommand copy failed')
    }
    copied.value = true
  } catch {
    copyError.value = true
  }

  if (resetTimer) window.clearTimeout(resetTimer)
  resetTimer = window.setTimeout(() => {
    copied.value = false
    copyError.value = false
  }, 2000)
}
</script>
