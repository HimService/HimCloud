<script setup lang="ts">
import {
  ArrowDownUp,
  Upload,
  Download,
  FolderOpen,
  ExternalLink,
  XCircle,
  Trash2,
  Zap,
} from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI, formatBytes, type TransferRecord } from '../api/bridge'

const store = useDesktopStore()

function percent(t: TransferRecord): number {
  if (t.status === 'completed') return 100
  if (!t.total_bytes || t.total_bytes <= 0) return 0
  return Math.min(100, Math.round((t.done_bytes / t.total_bytes) * 100))
}

async function clearFinished() {
  await desktopAPI.clearFinishedTransfers()
  store.transfers = (await desktopAPI.listTransfers()) ?? []
  store.notify('已清除已完成與已取消的傳輸紀錄', 'info')
}
</script>

<template>
  <div class="h-full overflow-y-auto p-6 space-y-5">
    <div class="flex items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-bold flex items-center gap-2">
          <ArrowDownUp class="w-5 h-5 text-blue-600" /> 原生傳輸佇列
        </h1>
        <p class="text-xs text-slate-500 mt-0.5">
          Go 原生多執行緒背景傳輸引擎：支援 SHA-256 秒傳、分片校驗與 HTTP Range 斷點續傳
        </p>
      </div>
      <button
        @click="clearFinished"
        class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium flex items-center gap-1.5"
      >
        <Trash2 class="w-3.5 h-3.5" /> 清除已完成
      </button>
    </div>

    <div
      v-if="store.transfers.length === 0"
      class="p-12 rounded-2xl border border-dashed border-slate-300 dark:border-slate-700 text-center text-slate-400"
    >
      <ArrowDownUp class="w-10 h-10 mx-auto mb-2 opacity-40" />
      <div class="text-sm font-medium">目前沒有傳輸任務</div>
      <div class="text-xs mt-1">在「雲端硬碟」中上傳或下載檔案時，任務會顯示於此處並在背景持續執行</div>
    </div>

    <div v-else class="space-y-3">
      <div
        v-for="t in store.transfers"
        :key="t.id"
        class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 space-y-2.5"
      >
        <div class="flex items-center justify-between gap-3">
          <div class="flex items-center gap-2.5 min-w-0">
            <div
              :class="[
                'w-8 h-8 rounded-lg flex items-center justify-center shrink-0',
                t.direction === 'upload'
                  ? 'bg-blue-50 text-blue-600 dark:bg-blue-950/70 dark:text-blue-300'
                  : 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/70 dark:text-emerald-300',
              ]"
            >
              <Upload v-if="t.direction === 'upload'" class="w-4 h-4" />
              <Download v-else class="w-4 h-4" />
            </div>
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="text-xs font-semibold truncate">{{ t.file_name }}</span>
                <span
                  v-if="t.instant_hit"
                  class="text-[10px] px-1.5 py-0.5 rounded bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300 inline-flex items-center gap-0.5"
                >
                  <Zap class="w-2.5 h-2.5" /> 秒傳命中
                </span>
              </div>
              <div class="text-[11px] text-slate-500 truncate">{{ t.local_path }}</div>
            </div>
          </div>

          <div class="flex items-center gap-1.5 shrink-0">
            <button
              v-if="t.status === 'running' || t.status === 'queued'"
              @click="desktopAPI.cancelTransfer(t.id)"
              class="px-2.5 py-1 rounded-lg text-xs text-red-600 hover:bg-red-50 dark:hover:bg-red-950/60 flex items-center gap-1"
            >
              <XCircle class="w-3.5 h-3.5" /> 取消
            </button>
            <template v-else-if="t.status === 'completed'">
              <button
                @click="desktopAPI.openInFileManager(t.local_path)"
                class="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
              >
                <FolderOpen class="w-3.5 h-3.5" /> 顯示位置
              </button>
              <button
                @click="desktopAPI.openWithDefaultApp(t.local_path)"
                class="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
              >
                <ExternalLink class="w-3.5 h-3.5" /> 開啟
              </button>
            </template>
          </div>
        </div>

        <!-- 進度條與狀態列 -->
        <div class="space-y-1">
          <div class="h-1.5 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
            <div
              :class="[
                'h-full rounded-full transition-all duration-300',
                t.status === 'failed'
                  ? 'bg-red-500'
                  : t.status === 'completed'
                    ? 'bg-emerald-500'
                    : t.status === 'cancelled'
                      ? 'bg-slate-400'
                      : 'bg-blue-600',
              ]"
              :style="{ width: percent(t) + '%' }"
            />
          </div>
          <div class="flex items-center justify-between text-[11px] text-slate-500">
            <span>
              {{ formatBytes(t.done_bytes) }} / {{ formatBytes(t.total_bytes) }}
              <template v-if="t.status === 'running' && t.speed_bps > 0">
                · {{ formatBytes(t.speed_bps) }}/s
              </template>
            </span>
            <span
              :class="
                t.status === 'failed'
                  ? 'text-red-500'
                  : t.status === 'completed'
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : ''
              "
            >
              {{
                t.status === 'queued'
                  ? '排隊中'
                  : t.status === 'running'
                    ? `${percent(t)}%`
                    : t.status === 'completed'
                      ? '已完成'
                      : t.status === 'cancelled'
                        ? '已取消'
                        : `失敗：${t.error_message}`
              }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
