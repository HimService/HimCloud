<template>
  <Transition name="download-tray">
    <aside
      v-if="downloads.hasTasks"
      aria-live="polite"
      class="fixed right-5 bottom-20 lg:bottom-5 z-40 w-[370px] max-w-[calc(100vw-2rem)] rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-2xl overflow-hidden"
    >
      <!-- 頂部深色標題列（類似 Google 雲端硬碟右下角浮動視窗） -->
      <div
        class="px-4 py-3 bg-slate-900 dark:bg-slate-800 text-white flex items-center justify-between gap-2 cursor-pointer select-none"
        @click="downloads.toggleMinimized"
      >
        <div class="flex items-center gap-2.5 min-w-0">
          <Loader2 v-if="downloads.activeCount > 0" class="w-4 h-4 text-blue-400 animate-spin shrink-0" />
          <CheckCircle2 v-else class="w-4 h-4 text-emerald-400 shrink-0" />
          <span class="text-sm font-semibold truncate">{{ downloads.headerSummary }}</span>
        </div>

        <div class="flex items-center gap-1 shrink-0" @click.stop>
          <button
            type="button"
            class="p-1 rounded-lg hover:bg-white/10 text-slate-300 hover:text-white transition-colors"
            :title="downloads.minimized ? '展開視窗' : '最小化視窗'"
            :aria-expanded="!downloads.minimized"
            @click="downloads.toggleMinimized"
          >
            <ChevronUp v-if="downloads.minimized" class="w-4 h-4" />
            <ChevronDown v-else class="w-4 h-4" />
          </button>
          <button
            type="button"
            class="p-1 rounded-lg hover:bg-white/10 text-slate-300 hover:text-white transition-colors"
            title="關閉並清除清單"
            @click="downloads.clearAll"
          >
            <X class="w-4 h-4" />
          </button>
        </div>
      </div>

      <!-- 任務清單 -->
      <div
        v-show="!downloads.minimized"
        class="max-h-72 overflow-y-auto divide-y divide-slate-100 dark:divide-slate-800"
      >
        <div
          v-for="task in downloads.tasks"
          :key="task.id"
          class="px-4 py-3 flex items-start gap-3 hover:bg-slate-50/80 dark:hover:bg-slate-800/40 transition-colors"
        >
          <!-- 類型圖示 -->
          <div
            class="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 mt-0.5"
            :class="iconContainerClass(task)"
          >
            <FileArchive v-if="task.kind === 'archive'" class="w-4 h-4" />
            <FileDown v-else class="w-4 h-4" />
          </div>

          <!-- 內容與進度 -->
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex items-center justify-between gap-2">
              <div class="text-sm font-medium text-slate-800 dark:text-slate-100 truncate" :title="task.fileName">
                {{ task.fileName }}
              </div>
              <span
                v-if="task.status === 'packing' || task.status === 'downloading'"
                class="text-xs font-bold text-blue-600 dark:text-blue-400 shrink-0 tabular-nums"
              >
                {{ task.percent }}%
              </span>
            </div>

            <!-- 狀態文字 -->
            <div class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
              <template v-if="task.status === 'preparing'">
                {{ task.kind === 'archive' ? '正在清點資料夾內容並建立打包清單...' : '正在取得安全下載憑證...' }}
              </template>
              <template v-else-if="task.status === 'packing'">
                <div>
                  正在壓縮打包
                  <span v-if="task.totalEntries > 0">
                    · {{ task.processedEntries }} / {{ task.totalEntries }} 項
                  </span>
                  <span v-if="task.totalBytes > 0">
                    · {{ formatBytes(task.processedBytes) }} / {{ formatBytes(task.totalBytes) }}
                  </span>
                </div>
                <div
                  v-if="task.currentEntry"
                  class="text-[11px] text-slate-400 truncate mt-0.5 font-mono"
                  :title="task.currentEntry"
                >
                  正在處理：{{ task.currentEntry }}
                </div>
              </template>
              <template v-else-if="task.status === 'downloading'">
                <div>
                  分段續傳下載中
                  <span v-if="task.totalBytes > 0">
                    · {{ formatBytes(task.processedBytes) }} / {{ formatBytes(task.totalBytes) }}
                  </span>
                </div>
                <div v-if="task.retries && task.retries > 0" class="text-[11px] text-amber-600 dark:text-amber-400 mt-0.5">
                  已自動斷線續傳重試 {{ task.retries }} 次
                </div>
              </template>
              <template v-else-if="task.status === 'completed'">
                <span class="text-emerald-600 dark:text-emerald-400 font-medium">
                  {{ task.kind === 'archive' ? 'ZIP 打包完成，已交付瀏覽器下載' : '已開始瀏覽器下載' }}
                </span>
                <span v-if="task.totalBytes > 0" class="ml-1 text-slate-400">
                  ({{ formatBytes(task.totalBytes) }})
                </span>
              </template>
              <template v-else-if="task.status === 'cancelled'">
                <span class="text-amber-600 dark:text-amber-400">{{ task.errorMessage || '下載已取消' }}</span>
              </template>
              <template v-else>
                <span class="text-rose-600 dark:text-rose-400">{{ task.errorMessage || '下載失敗' }}</span>
              </template>
            </div>

            <!-- 進度條 -->
            <UsageBar v-if="task.status === 'preparing' || task.status === 'packing' || task.status === 'downloading'" :pending="task.status==='preparing'" :value="task.percent" label="下載進度"/>
          </div>

          <!-- 右側狀態／操作 -->
          <div class="flex items-center gap-1 shrink-0 mt-0.5">
            <button
              v-if="task.status === 'completed' && task.downloadUrl"
              type="button"
              class="p-1.5 rounded-lg text-slate-400 hover:text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/40 transition-colors"
              title="重新觸發瀏覽器下載"
              @click="downloads.retryBrowserDownload(task.id)"
            >
              <RotateCw class="w-3.5 h-3.5" />
            </button>
            <CheckCircle2
              v-if="task.status === 'completed'"
              class="w-4 h-4 text-emerald-500 shrink-0"
            />
            <AlertCircle
              v-else-if="task.status === 'failed' || task.status === 'cancelled'"
              class="w-4 h-4 text-rose-500 shrink-0"
            />
            <button
              type="button"
              class="p-1 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
              title="移除此項目"
              @click="downloads.dismissTask(task.id)"
            >
              <X class="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </div>
    </aside>
  </Transition>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import {
  Loader2,
  CheckCircle2,
  AlertCircle,
  ChevronDown,
  ChevronUp,
  X,
  FileArchive,
  FileDown,
  RotateCw,
} from 'lucide-vue-next'
import { formatBytes } from '@/api/client'
import { useDownloadStore, type DownloadTask } from '@/stores/downloads'

const downloads = useDownloadStore()

function iconContainerClass(task: DownloadTask): string {
  if (task.status === 'failed') {
    return 'bg-rose-50 text-rose-600 dark:bg-rose-950/60 dark:text-rose-400'
  }
  if (task.status === 'completed') {
    return 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/60 dark:text-emerald-400'
  }
  return task.kind === 'archive'
    ? 'bg-blue-50 text-blue-600 dark:bg-blue-950/60 dark:text-blue-400'
    : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
}
</script>

<style scoped>
.download-tray-enter-active,
.download-tray-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}

.download-tray-enter-from,
.download-tray-leave-to {
  opacity: 0;
  transform: translateY(12px);
}
</style>
