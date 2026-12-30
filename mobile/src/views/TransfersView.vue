<script setup lang="ts">
import { CheckCircle2, Trash2, XCircle, Zap } from 'lucide-vue-next'
import { useTransferStore } from '@/stores/transferStore'
import { formatBytes } from '@/utils/format'

const transfers = useTransferStore()

function statusLabel(status: string): string {
  switch (status) {
    case 'queued':
      return '排隊中'
    case 'hashing':
      return '計算 SHA-256...'
    case 'uploading':
      return '分片上傳中'
    case 'verifying':
      return '伺服器校驗中'
    case 'done':
      return '已完成'
    case 'canceled':
      return '已取消'
    case 'error':
      return '失敗'
    default:
      return status
  }
}

function percent(done: number, total: number): number {
  if (total <= 0) return 100
  return Math.min(100, Math.round((done / total) * 100))
}
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-4">
    <header class="flex items-center justify-between pt-2">
      <h1 class="text-lg font-bold">傳輸中心</h1>
      <button
        v-if="transfers.tasks.length > 0"
        type="button"
        class="inline-flex items-center gap-1 text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200"
        @click="transfers.clearFinished()"
      >
        <Trash2 class="w-3.5 h-3.5" /> 清除已完成
      </button>
    </header>

    <div v-if="transfers.tasks.length === 0" class="py-16 text-center text-xs text-slate-400">
      目前沒有進行中或歷史傳輸任務
    </div>

    <ul v-else class="space-y-2.5">
      <li
        v-for="task in transfers.tasks"
        :key="task.id"
        class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-2"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <p class="text-sm font-medium truncate">{{ task.fileName }}</p>
            <p class="text-xs text-slate-500 mt-0.5">
              {{ statusLabel(task.status) }} · {{ formatBytes(task.uploadedBytes) }} / {{ formatBytes(task.totalBytes) }}
            </p>
          </div>
          <span
            v-if="task.instantHit"
            class="inline-flex items-center gap-0.5 px-2 py-0.5 rounded-full bg-amber-100 dark:bg-amber-950 text-amber-700 dark:text-amber-300 text-[10px] font-semibold shrink-0"
          >
            <Zap class="w-3 h-3" /> 秒傳
          </span>
          <CheckCircle2 v-else-if="task.status === 'done'" class="w-4 h-4 text-emerald-500 shrink-0" />
          <button
            v-else-if="['queued', 'hashing', 'uploading', 'verifying'].includes(task.status)"
            type="button"
            class="p-2.5 -mr-2 -mt-1.5 rounded-xl text-slate-400 hover:text-red-500 active:bg-red-50 dark:active:bg-red-950/40"
            aria-label="取消任務"
            @click="transfers.cancelTask(task.id)"
          >
            <XCircle class="w-5 h-5" />
          </button>
        </div>

        <div class="h-1.5 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
          <div
            class="h-full rounded-full transition-all"
            :class="task.status === 'error' ? 'bg-red-500' : task.status === 'done' ? 'bg-emerald-500' : 'bg-blue-600'"
            :style="{ width: `${percent(task.uploadedBytes, task.totalBytes)}%` }"
          />
        </div>

        <p v-if="task.errorMessage" class="text-xs text-red-500">{{ task.errorMessage }}</p>
      </li>
    </ul>
  </div>
</template>
