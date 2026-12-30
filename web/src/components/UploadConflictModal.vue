<template>
  <div
    v-if="visible && current"
    class="fixed inset-0 z-[70] bg-black/60 backdrop-blur-[1px] flex items-center justify-center p-4"
  >
    <div class="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-2xl max-w-lg w-full p-6 space-y-4 shadow-2xl">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <div class="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-semibold bg-amber-100 text-amber-800 dark:bg-amber-900/50 dark:text-amber-200 mb-2">
            偵測到同名檔案
            <span v-if="totalConflicts > 1">（第 {{ currentIndex + 1 }} / {{ totalConflicts }} 個）</span>
          </div>
          <h3 class="font-bold text-base break-all text-slate-900 dark:text-slate-100">
            {{ current.file.name }}
          </h3>
          <p v-if="current.folderLabel" class="text-xs text-slate-400 mt-0.5 truncate">
            目標位置：{{ current.folderLabel }}
          </p>
        </div>
        <button
          type="button"
          class="text-xs px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 shrink-0 whitespace-nowrap"
          @click="emitDecision('skip')"
        >
          略過
        </button>
      </div>

      <!-- 新舊檔案資訊對比 -->
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
        <div class="p-3 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700 space-y-1">
          <div class="font-semibold text-slate-500 dark:text-slate-400">雲端現有檔案</div>
          <div class="font-medium text-slate-800 dark:text-slate-200">{{ formatBytes(current.existingSizeBytes) }}</div>
          <div class="text-slate-400">{{ formatTime(current.existingUpdatedAt) }}</div>
        </div>
        <div class="p-3 rounded-xl bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200 dark:border-blue-800 space-y-1">
          <div class="font-semibold text-blue-600 dark:text-blue-400">準備上傳的新檔案</div>
          <div class="font-medium text-slate-800 dark:text-slate-200">{{ formatBytes(current.file.size) }}</div>
          <div class="text-slate-400">{{ formatTime(current.file.lastModified) }}</div>
        </div>
      </div>

      <!-- 操作選項說明 -->
      <div class="space-y-2 text-xs text-slate-500 dark:text-slate-400">
        <div>
          <span class="font-semibold text-slate-700 dark:text-slate-200">取代：</span>
          以新檔案取代現有檔案，舊檔案會自動保留為歷史版本（可隨時回滾）。
        </div>
        <div>
          <span class="font-semibold text-slate-700 dark:text-slate-200">另存（保留兩者）：</span>
          保留原檔，並將新檔案另存為
          <code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-800 dark:text-slate-200 font-mono">
            {{ current.suggestedName }}
          </code>
          。
        </div>
      </div>

      <!-- 批次套用勾選 -->
      <label
        v-if="remainingCount > 0"
        class="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300 select-none cursor-pointer pt-1"
      >
        <input v-model="applyToAll" type="checkbox" class="rounded border-slate-300 text-blue-600 focus:ring-blue-500" />
        <span>套用此決定至後續所有同名衝突（剩餘 {{ remainingCount }} 個）</span>
      </label>

      <div class="flex flex-wrap items-center justify-end gap-2 pt-2 border-t border-slate-100 dark:border-slate-800">
        <button type="button" class="field" @click="emitDecision('newer')">僅取代較舊檔案</button>
        <button
          type="button"
          class="px-3.5 py-2 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 whitespace-nowrap"
          @click="emitDecision('skip')"
        >
          略過此檔
        </button>
        <button
          type="button"
          class="px-3.5 py-2 text-xs font-medium rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white whitespace-nowrap"
          @click="emitDecision('keep_both')"
        >
          另存為「{{ current.suggestedName }}」
        </button>
        <button
          type="button"
          class="px-3.5 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 text-white whitespace-nowrap"
          @click="emitDecision('replace')"
        >
          取代（保留歷史版本）
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'

export type ConflictChoice = 'replace' | 'keep_both' | 'skip' | 'newer'

export interface UploadConflictEntry {
  file: File
  parentId: string
  folderLabel: string
  existingFileId: string
  existingSizeBytes: number
  existingUpdatedAt: string
  suggestedName: string
}

const props = defineProps<{
  visible: boolean
  current: UploadConflictEntry | null
  currentIndex: number
  totalConflicts: number
}>()

const emit = defineEmits<{
  decide: [payload: { choice: ConflictChoice; applyToAll: boolean }]
}>()

const applyToAll = ref(false)

const remainingCount = computed(() => Math.max(0, props.totalConflicts - props.currentIndex - 1))

watch(
  () => props.visible,
  (open) => {
    if (open) {
      applyToAll.value = false
    }
  },
)

function emitDecision(choice: ConflictChoice) {
  emit('decide', { choice, applyToAll: applyToAll.value })
}

function formatBytes(bytes: number): string {
  if (!bytes) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = bytes
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

function formatTime(val: string | number): string {
  if (!val) return '—'
  const d = new Date(val)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('zh-TW')
}
</script>
