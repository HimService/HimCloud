<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex gap-2"><button :class="downloadTab?'field':'action'" @click="downloadTab=false">上傳</button><button :class="downloadTab?'action':'field'" @click="downloadTab=true">下載與打包 ({{downloads.tasks.length}})</button></div>
    <section v-if="downloadTab" class="panel space-y-3">
      <h2 class="section-title">本次下載與打包</h2>
      <p class="text-sm text-slate-500">實際下載進度及暫停操作由瀏覽器管理。</p>
      <div v-for="d in downloads.tasks" :key="d.id" class="flex flex-wrap items-center gap-3 text-sm"><span class="flex-1 truncate">{{d.fileName}}</span>{{d.status==='completed'?'已交給瀏覽器':d.errorMessage||d.status}}<button v-if="d.downloadUrl" class="field" @click="downloads.retryBrowserDownload(d.id)">重新下載</button></div>
    </section>
    <div v-show="!downloadTab" class="space-y-6">
    <p v-if="transfers.missingCount" class="rounded-xl bg-blue-50 text-blue-800 dark:bg-blue-950 dark:text-blue-200 p-4 text-sm">
      上次有 {{ transfers.missingCount }} 個上傳未完成。請選取原檔，系統會核對節點進度並跳過已完成的分片。
    </p>
    <div
      v-if="transfers.preparingBatches.length > 0"
      class="rounded-2xl bg-white dark:bg-slate-900 border border-blue-200 dark:border-blue-900/60 p-4 space-y-2.5"
    >
      <div class="text-xs font-semibold text-blue-700 dark:text-blue-300">
        正在準備上傳佇列（{{ transfers.preparingBatches.length }} 批）
      </div>
      <div v-for="batch in transfers.preparingBatches" :key="batch.id" class="space-y-1">
        <div class="flex items-center justify-between text-xs gap-3">
          <span class="font-medium truncate">{{ batch.label }}</span>
          <span class="shrink-0 font-semibold text-blue-600 dark:text-blue-400">{{ batch.detail }}</span>
        </div>
        <div class="meter-track overflow-hidden">
          <div
            v-if="batch.total > 0"
            class="h-full rounded-full bg-blue-500 transition-all duration-200"
            :style="{ width: `${Math.min(100, Math.round((batch.processed / batch.total) * 100))}%` }"
          />
          <div v-else class="h-full w-1/3 rounded-full bg-blue-500/80 animate-pulse" />
        </div>
      </div>
    </div>
    <details class="panel text-sm"><summary class="cursor-pointer">此裝置的分塊重試設定</summary><div class="mt-4 flex gap-4 flex-wrap"><label>重試次數 <select v-model="attempts" class="field" @change="persistRetry"><option v-for="n in 9" :value="n-1" :key="n">{{n-1}}</option></select></label><label>初始間隔 <select v-model="delay" class="field" @change="persistRetry"><option v-for="n in [400,800,1500,3000,5000]" :value="n" :key="n">{{n}} ms</option></select></label></div></details>
    <!-- 頂部標題與批次控制列 -->
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">傳輸中心</h1>
        <p class="text-sm text-slate-500 mt-1">
          支援拖曳排序、同時傳輸數與上傳限速控制、即時速度曲線、桌面通知與關閉頁面前防中斷提醒
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <span
          class="px-2.5 py-1 rounded-full text-xs font-medium bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300"
        >
          傳輸模式：{{ modeLabel }}
        </span>
        <button
          type="button"
          class="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
          @click="transfers.pauseAll"
        >
          全部暫停
        </button>
        <button
          type="button"
          class="px-3 py-1.5 text-xs rounded-lg bg-blue-600 hover:bg-blue-700 text-white"
          @click="transfers.resumeAll"
        >
          全部繼續
        </button>
        <button
          v-if="transfers.failedCount > 0"
          type="button"
          class="px-3 py-1.5 text-xs rounded-lg bg-amber-600 hover:bg-amber-700 text-white"
          @click="transfers.retryAllFailed"
        >
          重試失敗 ({{ transfers.failedCount }})
        </button>
        <button
          v-if="transfers.completedCount > 0"
          type="button"
          class="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
          @click="transfers.clearCompleted"
        >
          清除已完成
        </button>
      </div>
    </div>

    <!-- 整體進度與即時速度曲線儀表板 -->
    <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-4 space-y-3">
        <div class="flex items-center justify-between text-xs text-slate-500">
          <span>整體傳輸進度</span>
          <span class="font-semibold text-blue-600 dark:text-blue-400">{{ transfers.overallPercent }}%</span>
        </div>
        <div class="meter-track">
          <div
            class="h-full bg-blue-600 rounded-full transition-all duration-300"
            :style="{ width: `${transfers.overallPercent}%` }"
          />
        </div>
        <div class="grid grid-cols-2 gap-2 pt-1 text-xs">
          <div class="p-2.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
            <div class="text-slate-400">即時總速度</div>
            <div class="font-bold text-sm mt-0.5 text-slate-800 dark:text-slate-100">
              {{ transfers.totalSpeedBps > 0 ? `${formatBytes(transfers.totalSpeedBps)}/s` : '0 B/s' }}
            </div>
          </div>
          <div class="p-2.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
            <div class="text-slate-400">預估剩餘時間</div>
            <div class="font-bold text-sm mt-0.5 text-slate-800 dark:text-slate-100">
              {{ formatEta(transfers.overallEtaSeconds) }}
            </div>
          </div>
        </div>
        <div class="flex items-center justify-between text-xs text-slate-500 pt-1">
          <span>進行中：{{ transfers.activeCount }}</span>
          <span>排隊中：{{ transfers.queuedCount }}</span>
          <span>已完成：{{ transfers.completedCount }}</span>
          <span :class="transfers.failedCount > 0 ? 'text-rose-600 font-semibold' : ''">
            失敗：{{ transfers.failedCount }}
          </span>
        </div>
      </div>

      <!-- 60 秒即時速度曲線 SVG -->
      <div class="lg:col-span-2 bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-4 flex flex-col justify-between gap-2">
        <div class="flex items-center justify-between text-xs">
          <span class="font-semibold text-slate-700 dark:text-slate-200">即時上傳速度曲線（最近 60 秒）</span>
          <span class="text-slate-400">
            峰值：{{ peakSpeedBps > 0 ? `${formatBytes(peakSpeedBps)}/s` : '—' }}
          </span>
        </div>
        <div class="w-full h-28 relative">
          <svg viewBox="0 0 600 100" preserveAspectRatio="none" class="w-full h-full overflow-visible">
            <defs>
              <linearGradient id="speedAreaGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stop-color="#2563eb" stop-opacity="0.32" />
                <stop offset="100%" stop-color="#2563eb" stop-opacity="0.02" />
              </linearGradient>
            </defs>
            <line x1="0" y1="25" x2="600" y2="25" stroke="currentColor" class="text-slate-100 dark:text-slate-800" stroke-width="1" />
            <line x1="0" y1="50" x2="600" y2="50" stroke="currentColor" class="text-slate-100 dark:text-slate-800" stroke-width="1" />
            <line x1="0" y1="75" x2="600" y2="75" stroke="currentColor" class="text-slate-100 dark:text-slate-800" stroke-width="1" />
            <path :d="speedAreaPath" fill="url(#speedAreaGrad)" />
            <path :d="speedLinePath" fill="none" stroke="#2563eb" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
          </svg>
        </div>
      </div>
    </div>

    <!-- 進階傳輸設定列 -->
    <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-4 flex flex-wrap items-center gap-4 text-xs">
      <label class="flex items-center gap-2 text-slate-600 dark:text-slate-300">
        <span class="rounded-lg bg-blue-50 dark:bg-blue-950 text-blue-600 dark:text-blue-300 px-2 py-1 font-medium">{{auth.plan?.name||"尚未取得"}} 方案</span><span>同時傳輸數</span>
        <select
          :value="transfers.maxConcurrentFiles"
          class="px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          @change="transfers.setMaxConcurrentFiles(Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-for="n in transfers.fileCap" :key="n" :value="n">{{ n }} 個檔案</option>
        </select>
      </label>

      <label class="flex items-center gap-2 text-slate-600 dark:text-slate-300">
        <span>上傳限速</span>
        <select
          :value="transfers.uploadSpeedLimitMBps"
          class="px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          @change="transfers.setUploadSpeedLimitMBps(Number(($event.target as HTMLSelectElement).value))"
        >
          <option v-if="!transfers.speedCap" :value="0">不限速</option>
          <option v-for="n in transfers.speedOptions" :key="n" :value="n">{{n}} MB/s{{n===transfers.speedCap?'（方案上限）':''}}</option>
        </select>
      </label>

      <label class="flex items-center gap-2 text-slate-600 dark:text-slate-300">
        <span>分片大小</span>
        <select
          v-model.number="transfers.chunkSizeMB"
          class="px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
        >
          <option v-if="transfers.canDisableChunking" :value="0">關閉分片（整檔直傳）</option>
          <option :value="1">1 MiB</option>
          <option :value="4">4 MiB</option>
          <option :value="8">8 MiB</option>
          <option :value="16">16 MiB</option>
          <option :value="32">32 MiB</option>
          <option :value="64">64 MiB</option>
        </select>
      </label>

      <label class="flex items-center gap-2 text-slate-600 dark:text-slate-300 cursor-pointer select-none ml-auto">
        <input
          type="checkbox"
          :checked="transfers.notifyOnComplete"
          class="rounded border-slate-300 text-blue-600 focus:ring-blue-500"
          @change="toggleDesktopNotify(($event.target as HTMLInputElement).checked)"
        />
        <span>傳輸完成桌面通知</span>
      </label>
    </div>

    <!-- 傳輸任務佇列（支援拖曳重排順序） -->
    <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
      <table class="w-full text-sm text-left">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
          <tr>
            <th class="px-3 py-3 w-12 text-center">順序</th>
            <th class="px-4 py-3">檔案</th>
            <th class="px-4 py-3">進度 / 分片</th>
            <th class="px-4 py-3">速度</th>
            <th class="px-4 py-3">剩餘時間</th>
            <th class="px-4 py-3">狀態</th>
            <th class="px-4 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="transfers.tasks.length === 0">
            <td colspan="7" class="px-5 py-12 text-center text-slate-400">
              目前沒有任何傳輸工作，前往雲端硬碟拖曳檔案即可開始上傳
            </td>
          </tr>
          <tr
            v-for="(t, idx) in transfers.tasks"
            :key="t.id"
            draggable="true"
            class="transition-colors"
            :class="dragOverIdx === idx ? 'bg-blue-50 dark:bg-blue-950/30' : 'hover:bg-slate-50/70 dark:hover:bg-slate-800/30'"
            @dragstart="onRowDragStart(idx)"
            @dragover.prevent="dragOverIdx = idx"
            @dragleave="onRowDragLeave(idx)"
            @drop.prevent="onRowDrop(idx)"
            @dragend="resetDrag"
          >
            <td class="px-3 py-3.5 text-center text-slate-400 cursor-grab select-none" title="拖曳調整傳輸順序">
              <div class="flex flex-col items-center gap-0.5">
                <span class="text-xs font-mono">⋮⋮</span>
                <div v-if="transfers.tasks.length > 1" class="flex items-center gap-1 text-[10px]">
                  <button
                    type="button"
                    class="hover:text-blue-600 disabled:opacity-30"
                    :disabled="idx === 0"
                    title="上移"
                    @click="transfers.moveTaskOrder(t.id, 'up')"
                  >
                    ▲
                  </button>
                  <button
                    type="button"
                    class="hover:text-blue-600 disabled:opacity-30"
                    :disabled="idx === transfers.tasks.length - 1"
                    title="下移"
                    @click="transfers.moveTaskOrder(t.id, 'down')"
                  >
                    ▼
                  </button>
                </div>
              </div>
            </td>
            <td class="px-4 py-3.5">
              <button
                v-if="t.status === 'completed' && t.fileId"
                type="button"
                class="font-medium truncate max-w-xs text-left hover:text-blue-600 hover:underline block"
                @click="openPreview(t)"
              >
                {{ t.fileName }}
              </button>
              <div v-else class="font-medium truncate max-w-xs">{{ t.fileName }}</div>
              <div class="text-xs text-slate-400">{{ formatBytes(t.totalBytes) }}</div>
              <div v-if="t.errorMessage" class="text-xs text-rose-500 mt-0.5">{{ t.errorMessage }}</div>
            </td>
            <td class="px-4 py-3.5 w-52">
              <div class="flex justify-between text-xs text-slate-500 mb-1">
                <span>{{ percent(t) }}%</span>
                <span>{{ t.completedChunks.length }} / {{ t.totalChunks }} 片</span>
              </div>
              <div class="meter-track">
                <div
                  class="h-full rounded-full transition-all"
                  :class="t.status === 'failed' ? 'bg-rose-500' : t.status === 'completed' ? 'bg-emerald-500' : 'bg-blue-600'"
                  :style="{ width: `${percent(t)}%` }"
                />
              </div>
            </td>
            <td class="px-4 py-3.5 text-slate-500 whitespace-nowrap">
              {{ t.speedBps > 0 ? `${formatBytes(t.speedBps)}/s` : '—' }}
            </td>
            <td class="px-4 py-3.5 text-slate-500 whitespace-nowrap">
              {{ formatEta(t.etaSeconds) }}
            </td>
            <td class="px-4 py-3.5 whitespace-nowrap">
              <span class="px-2.5 py-0.5 rounded-full text-xs font-medium" :class="badgeClass(t.status)">
                {{ statusText(t) }}
              </span>
            </td>
            <td class="px-4 py-3.5 text-right space-x-1 whitespace-nowrap">
              <button
                v-if="t.status === 'queued' && idx > 0"
                type="button"
                class="px-2 py-1 text-xs rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
                title="優先上傳"
                @click="transfers.moveTaskOrder(t.id, 'top')"
              >
                置頂
              </button>
              <button
                v-if="t.status === 'completed' && t.fileId"
                type="button"
                class="px-2.5 py-1 text-xs rounded border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30"
                @click="openPreview(t)"
              >
                查看
              </button>
              <button
                v-if="t.status === 'uploading' || t.status === 'queued'"
                type="button"
                class="px-2.5 py-1 text-xs rounded border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
                @click="transfers.pauseTask(t.id)"
              >
                暫停
              </button>
              <button
                v-if="t.status === 'paused' || t.status === 'failed'"
                type="button"
                class="px-2.5 py-1 text-xs rounded bg-blue-600 hover:bg-blue-700 text-white"
                @click="transfers.resumeTask(t.id)"
              >
                {{ !t.file ? '選取原檔續傳' : t.status === 'failed' ? '重試' : '繼續' }}
              </button>
              <button
                v-if="t.status !== 'completed' && t.status !== 'cancelled'"
                type="button"
                class="px-2.5 py-1 text-xs rounded text-rose-600 border border-rose-200 dark:border-rose-900 hover:bg-rose-50 dark:hover:bg-rose-950/30"
                @click="cancelTransfer(t)"
              >
                取消
              </button>
              <button
                v-if="t.status === 'completed' || t.status === 'cancelled'"
                type="button"
                class="px-2 py-1 text-xs rounded text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                @click="transfers.removeTask(t.id)"
              >
                移除
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <FilePreviewModal :file="previewFile" :allow-edit="true" @close="previewFile = null" />
    </div>
  </div>
</template>

<script setup lang="ts">
import {useDownloadStore} from '@/stores/downloads'
const downloads=useDownloadStore()
const downloadTab=retryRef(false)
import {ref as retryRef} from 'vue'
const attempts=retryRef(Number(localStorage.getItem('retryCount')??3)),delay=retryRef(Number(localStorage.getItem('retryDelay')??800))
function persistRetry(){localStorage.setItem('retryCount',String(attempts.value));localStorage.setItem('retryDelay',String(delay.value))}
import {useAuthStore} from '@/stores/auth'
import { computed, ref,onMounted } from 'vue'
import { formatBytes } from '@/api/client'
import { useTransferStore, type TransferTask, type TransferStatus } from '@/stores/transfers'
import { useConfirm } from '@/composables/useConfirm'
import FilePreviewModal, { type PreviewFileInput } from '@/components/FilePreviewModal.vue'

const auth=useAuthStore()
onMounted(()=>{void auth.loadUserDrives().catch(()=>{})})
const transfers = useTransferStore()
const { confirmDelete } = useConfirm()
const previewFile = ref<PreviewFileInput | null>(null)

const dragFromIdx = ref(-1)
const dragOverIdx = ref(-1)

const modeLabel = computed(() => {
  if (transfers.transferMode === 'direct') return '直連模式（可關閉分片）'
  if (transfers.transferMode === 'custom') return '自訂模式（可關閉分片）'
  return 'Cloudflare 模式（強制分片）'
})

const peakSpeedBps = computed(() => Math.max(0, ...transfers.speedHistory))

const speedPoints = computed(() => {
  const hist = transfers.speedHistory
  const maxVal = Math.max(1024 * 1024, ...hist) // 最低刻度 1 MiB/s 避免雜訊過度放大
  const stepX = 600 / Math.max(1, hist.length - 1)
  return hist.map((val, i) => {
    const x = Number((i * stepX).toFixed(1))
    const y = Number((96 - (val / maxVal) * 88).toFixed(1))
    return { x, y }
  })
})

const speedLinePath = computed(() => {
  const pts = speedPoints.value
  if (pts.length === 0) return ''
  return pts.map((p, idx) => `${idx === 0 ? 'M' : 'L'}${p.x},${p.y}`).join(' ')
})

const speedAreaPath = computed(() => {
  const pts = speedPoints.value
  if (pts.length === 0) return ''
  const line = speedLinePath.value
  return `${line} L600,100 L0,100 Z`
})

function onRowDragStart(idx: number) {
  dragFromIdx.value = idx
}

function onRowDragLeave(idx: number) {
  if (dragOverIdx.value === idx) {
    dragOverIdx.value = -1
  }
}

function onRowDrop(toIdx: number) {
  if (dragFromIdx.value >= 0 && dragFromIdx.value !== toIdx) {
    transfers.reorderTasks(dragFromIdx.value, toIdx)
  }
  resetDrag()
}

function resetDrag() {
  dragFromIdx.value = -1
  dragOverIdx.value = -1
}

async function toggleDesktopNotify(checked: boolean) {
  const ok = await transfers.setNotifyOnComplete(checked)
  if (checked && !ok) {
    window.alert('瀏覽器未授與桌面通知權限，請於網址列通知設定中開啟。')
  }
}

function openPreview(t: TransferTask) {
  if (!t.fileId) return
  previewFile.value = {
    id: t.fileId,
    name: t.fileName,
    mime_type: t.mimeType,
  }
}

async function cancelTransfer(t: TransferTask) {
  const confirmed = await confirmDelete({
    title: '取消上傳任務',
    message: `確定要取消「${t.fileName}」的上傳工作嗎？`,
    detail: '取消後將中止目前傳輸，並刪除伺服器端尚未完成的暫存分片與斷點續傳紀錄。',
    confirmText: '確認取消任務',
  })
  if (!confirmed) return
  await transfers.cancelTask(t.id)
}

function formatEta(seconds: number): string {
  if (!seconds || seconds <= 0) return '—'
  if (seconds < 60) return `${seconds} 秒`
  const mins = Math.floor(seconds / 60)
  const secs = seconds % 60
  if (mins < 60) return `${mins} 分 ${secs} 秒`
  const hrs = Math.floor(mins / 60)
  return `${hrs} 小時 ${mins % 60} 分`
}

function percent(t: TransferTask): number {
  if (t.status === 'completed') return 100
  if (t.totalBytes <= 0) return t.completedChunks.length > 0 ? 100 : 0
  return Math.min(99, Math.round((t.uploadedBytes / t.totalBytes) * 100))
}

function statusText(t: TransferTask): string {
  if (t.status === 'paused' && !t.file) return '等待原檔'
  if (t.status === 'paused' && t.waiting) return '等待網路'
  if (t.status === 'verifying' && t.verifyPercent > 0) {
    return `校驗中 ${t.verifyPercent}%`
  }
  const map: Record<TransferStatus, string> = {
    queued: '排隊中',
    uploading: '上傳中',
    paused: '已暫停',
    verifying: '校驗中',
    completed: '已完成',
    failed: '失敗',
    cancelled: '已取消',
  }
  return map[t.status]
}

function badgeClass(s: TransferStatus): string {
  switch (s) {
    case 'completed':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
    case 'uploading':
    case 'verifying':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
    case 'failed':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
    default:
      return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
  }
}
</script>
