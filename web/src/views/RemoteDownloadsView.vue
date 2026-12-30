<template>
  <div class="max-w-4xl mx-auto space-y-6">
    <div>
      <h1 class="text-2xl font-bold">離線下載</h1>
      <p class="text-sm text-slate-500 mt-1">
        貼上公開 HTTP/HTTPS 檔案連結，由伺服器背景下載並直接存入您的雲端硬碟
      </p>
    </div>

    <div v-if="loaded && !enabled" class="p-6 rounded-2xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-amber-800 dark:text-amber-200 text-sm">
      管理員目前已停用離線下載功能。如需使用，請至管理員面板的「功能與限制」開啟。
    </div>

    <form v-else class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4" @submit.prevent="submit">
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label class="block text-xs text-slate-500 mb-1">目標硬碟</label>
          <select v-model="driveId" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950">
            <option v-for="d in auth.drives" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">儲存檔名（選填，留空自動偵測）</label>
          <input v-model="fileName" type="text" placeholder="例如：backup.tar.gz" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
      </div>

      <div>
        <label class="block text-xs text-slate-500 mb-1">
          下載網址（HTTP / HTTPS）
          <span v-if="maxSizeMB > 0" class="text-slate-400">· 單檔上限 {{ maxSizeMB }} MiB</span>
        </label>
        <input v-model="url" type="url" required placeholder="https://example.com/file.zip" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono" />
      </div>

      <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>

      <button type="submit" :disabled="submitting" class="px-5 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white text-sm font-semibold">
        {{ submitting ? '建立任務中...' : '開始離線下載' }}
      </button>
    </form>

    <div class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-3">
      <div class="flex items-center justify-between">
        <h2 class="font-semibold">下載任務列表</h2>
        <button type="button" class="text-xs text-blue-600 hover:underline" @click="loadTasks">重新整理</button>
      </div>
      <div v-if="tasks.length === 0" class="py-8 text-center text-sm text-slate-400">目前沒有離線下載任務</div>
      <div v-for="t in tasks" :key="t.id" class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-2">
        <div class="flex items-center justify-between gap-2">
          <div class="min-w-0">
            <div class="font-medium text-sm truncate">{{ t.file_name || t.url }}</div>
            <div class="text-xs text-slate-400 truncate font-mono">{{ t.url }}</div>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <span class="px-2.5 py-0.5 rounded-full text-xs font-medium" :class="statusClass(t.status)">
              {{ statusText(t.status) }}
            </span>
            <button type="button" class="text-xs px-2.5 py-1 rounded border border-slate-300 dark:border-slate-700 hover:text-rose-600" @click="cancelOrDelete(t.id)">
              {{ t.status === 'queued' || t.status === 'downloading' ? '取消' : '移除' }}
            </button>
          </div>
        </div>
        <div class="flex items-center justify-between text-xs text-slate-500">
          <span>
            已下載 {{ formatBytes(t.downloaded_bytes) }}
            <template v-if="t.total_bytes > 0"> / {{ formatBytes(t.total_bytes) }}</template>
          </span>
          <span v-if="t.error_message" class="text-rose-500">{{ t.error_message }}</span>
        </div>
        <div v-if="t.status === 'downloading' && t.total_bytes > 0" class="h-1.5 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
          <div class="h-full bg-blue-600 transition-all" :style="{ width: Math.min(100, (t.downloaded_bytes / t.total_bytes) * 100) + '%' }" />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { apiRequest, formatBytes } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

interface RemoteTask {
  id: string
  drive_id: string
  url: string
  file_name: string
  status: string
  total_bytes: number
  downloaded_bytes: number
  error_message?: string
}

const auth = useAuthStore()
const loaded = ref(false)
const enabled = ref(false)
const maxSizeMB = ref(0)
const driveId = ref('')
const url = ref('')
const fileName = ref('')
const submitting = ref(false)
const errorMsg = ref('')
const tasks = ref<RemoteTask[]>([])
let timer = 0

function statusText(st: string) {
  return ({ queued: '排隊中', downloading: '下載中', completed: '已完成', failed: '失敗', canceled: '已取消' } as Record<string, string>)[st] || st
}
function statusClass(st: string) {
  if (st === 'completed') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
  if (st === 'failed' || st === 'canceled') return 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
  return 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
}

async function loadTasks() {
  const res = await apiRequest<{ tasks: RemoteTask[] }>('/api/v1/remote-downloads')
  tasks.value = res.tasks || []
}

async function submit() {
  submitting.value = true
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/remote-downloads', {
      method: 'POST',
      body: JSON.stringify({
        drive_id: driveId.value,
        url: url.value,
        file_name: fileName.value,
      }),
    })
    url.value = ''
    fileName.value = ''
    await loadTasks()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立任務失敗'
  } finally {
    submitting.value = false
  }
}

async function cancelOrDelete(id: string) {
  await apiRequest(`/api/v1/remote-downloads/${id}`, { method: 'DELETE' })
  await loadTasks()
}

onMounted(async () => {
  if (auth.drives.length > 0) driveId.value = auth.drives[0].id
  try {
    const f = await apiRequest<{ features: { remote_download_enabled: boolean; remote_download_max_size_mb: number } }>('/api/v1/public/features')
    enabled.value = f.features.remote_download_enabled
    maxSizeMB.value = f.features.remote_download_max_size_mb || 0
    await loadTasks()
  } finally {
    loaded.value = true
  }
  timer = window.setInterval(() => {
    if (tasks.value.some((t) => t.status === 'queued' || t.status === 'downloading')) {
      void loadTasks()
    }
  }, 2500)
})

onUnmounted(() => {
  clearInterval(timer)
})
</script>
