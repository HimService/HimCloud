<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, CloudDownload, Plus, RefreshCw, Trash2 } from 'lucide-vue-next'
import type { RemoteDownloadTask } from '@/domain/models'
import { useSessionStore } from '@/stores/sessionStore'
import { formatBytes, formatDateTime } from '@/utils/format'

const router = useRouter()
const session = useSessionStore()

const tasks = ref<RemoteDownloadTask[]>([])
const loading = ref(false)
const submitting = ref(false)
const errorMsg = ref('')
const toastMsg = ref('')

const targetDriveId = ref('')
const urlInput = ref('')
const customFileName = ref('')

function showToast(msg: string) {
  toastMsg.value = msg
  setTimeout(() => {
    if (toastMsg.value === msg) toastMsg.value = ''
  }, 2600)
}

async function loadTasks() {
  loading.value = true
  errorMsg.value = ''
  try {
    tasks.value = await session.getClient().listRemoteDownloads()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '無法讀取離線下載任務（請確認管理員已開啟離線下載功能）'
  } finally {
    loading.value = false
  }
}

async function handleSubmit() {
  const lines = urlInput.value
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (lines.length === 0) return

  const driveId = targetDriveId.value || session.drives[0]?.id
  if (!driveId) {
    errorMsg.value = '請先選擇目標硬碟'
    return
  }

  submitting.value = true
  errorMsg.value = ''
  let okCount = 0
  try {
    const client = session.getClient()
    for (const line of lines) {
      await client.createRemoteDownload(driveId, '', line, lines.length === 1 ? customFileName.value : '')
      okCount++
    }
    urlInput.value = ''
    customFileName.value = ''
    showToast(`已建立 ${okCount} 筆離線下載任務`)
    await loadTasks()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立離線下載失敗'
  } finally {
    submitting.value = false
  }
}

async function handleDelete(id: string) {
  try {
    await session.getClient().deleteRemoteDownload(id)
    showToast('已移除離線下載任務')
    await loadTasks()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '移除任務失敗'
  }
}

function progressPct(t: RemoteDownloadTask): number {
  if (t.status === 'completed') return 100
  if (!t.total_bytes || t.total_bytes <= 0) return 0
  return Math.min(100, Math.round((t.downloaded_bytes / t.total_bytes) * 100))
}

onMounted(async () => {
  targetDriveId.value = session.drives[0]?.id ?? ''
  await loadTasks()
})
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-4">
    <header class="flex items-center justify-between gap-2 pt-2">
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="p-2 -ml-2 rounded-xl hover:bg-slate-200/70 dark:hover:bg-slate-800"
          aria-label="返回"
          @click="router.back()"
        >
          <ArrowLeft class="w-5 h-5" />
        </button>
        <h1 class="text-lg font-bold">離線下載</h1>
      </div>
      <button
        type="button"
        class="p-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800"
        aria-label="重新整理"
        @click="loadTasks"
      >
        <RefreshCw class="w-4 h-4" :class="loading ? 'animate-spin' : ''" />
      </button>
    </header>

    <!-- 新增任務表單 -->
    <form
      class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3"
      @submit.prevent="handleSubmit"
    >
      <div class="flex items-center gap-1.5 text-sm font-semibold">
        <CloudDownload class="w-4 h-4 text-blue-500" />
        提交遠端下載連結（支援多行批次）
      </div>

      <select
        v-model="targetDriveId"
        class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
      >
        <option v-for="d in session.drives" :key="d.id" :value="d.id">{{ d.name }}</option>
      </select>

      <textarea
        v-model="urlInput"
        rows="3"
        required
        placeholder="貼上 http:// 或 https:// 檔案直連網址（每行一筆）..."
        class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-xs font-mono focus:outline-none focus:border-blue-500"
      />

      <input
        v-model="customFileName"
        type="text"
        placeholder="自訂存檔名稱（選填，僅單一連結生效）"
        class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-xs focus:outline-none focus:border-blue-500"
      />

      <button
        type="submit"
        :disabled="submitting"
        class="w-full py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold inline-flex items-center justify-center gap-1.5 disabled:opacity-50"
      >
        <Plus class="w-4 h-4" />
        {{ submitting ? '提交中...' : '開始伺服器離線下載' }}
      </button>
    </form>

    <div v-if="toastMsg" class="rounded-xl bg-slate-900 dark:bg-blue-600 text-white text-xs py-2 px-3 text-center">
      {{ toastMsg }}
    </div>
    <div v-if="errorMsg" class="rounded-xl bg-red-50 dark:bg-red-950/40 text-red-600 dark:text-red-400 text-xs p-3">
      {{ errorMsg }}
    </div>

    <!-- 任務清單 -->
    <section class="space-y-2.5">
      <h2 class="text-sm font-semibold text-slate-700 dark:text-slate-200">任務列表（{{ tasks.length }}）</h2>
      <div v-if="loading && tasks.length === 0" class="py-10 text-center text-xs text-slate-400">載入中...</div>
      <div v-else-if="tasks.length === 0" class="py-10 text-center text-xs text-slate-400">
        目前尚無離線下載任務
      </div>
      <ul v-else class="space-y-2.5">
        <li
          v-for="task in tasks"
          :key="task.id"
          class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-2"
        >
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <p class="text-sm font-semibold truncate">{{ task.file_name || task.url }}</p>
              <p class="text-[11px] text-slate-400 truncate mt-0.5">{{ task.url }}</p>
            </div>
            <button
              type="button"
              class="p-1.5 text-slate-400 hover:text-red-500 shrink-0"
              aria-label="刪除任務"
              @click="handleDelete(task.id)"
            >
              <Trash2 class="w-4 h-4" />
            </button>
          </div>
          <div class="flex items-center justify-between text-xs text-slate-500">
            <span>狀態：{{ task.status }}</span>
            <span>
              {{ formatBytes(task.downloaded_bytes) }}
              <template v-if="task.total_bytes > 0"> / {{ formatBytes(task.total_bytes) }}</template>
            </span>
          </div>
          <div class="h-1.5 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
            <div
              class="h-full rounded-full transition-all"
              :class="task.status === 'failed' ? 'bg-red-500' : task.status === 'completed' ? 'bg-emerald-500' : 'bg-blue-600'"
              :style="{ width: `${progressPct(task)}%` }"
            />
          </div>
          <p v-if="task.error_message" class="text-xs text-red-500">{{ task.error_message }}</p>
          <p class="text-[10px] text-slate-400">建立於 {{ formatDateTime(task.created_at) }}</p>
        </li>
      </ul>
    </section>
  </div>
</template>
