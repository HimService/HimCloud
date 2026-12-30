<template>
  <div class="min-h-screen flex items-center justify-center p-4 bg-slate-100 dark:bg-slate-950">
    <div class="w-full max-w-lg bg-white dark:bg-slate-900 rounded-2xl shadow-lg border border-slate-200 dark:border-slate-800 p-8 space-y-5">
      <div class="flex items-center gap-3">
        <img v-if="brand.logo" :src="brand.logo" alt="" class="object-contain shrink-0 size-10" />
        <div v-else class="grid place-items-center bg-blue-600 text-white rounded-xl shrink-0 size-10">
          <UploadCloud class="w-5 h-5" />
        </div>
        <div>
          <h1 class="text-lg font-bold">{{ brand.name }} 檔案收集</h1>
          <p class="text-xs text-slate-500">僅支援安全上傳，您無法檢視他人已提交的檔案</p>
        </div>
      </div>

      <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>

      <form v-if="reqInfo" class="space-y-4" @submit.prevent="submitFile">
        <div v-if="reqInfo.has_password">
          <label class="block text-sm font-medium mb-1">收集連結密碼</label>
          <input
            v-model="password"
            type="password"
            required
            placeholder="請輸入收集連結密碼"
            class="w-full px-3.5 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>

        <label
          class="block p-8 rounded-xl border-2 border-dashed text-center cursor-pointer transition-colors"
          :class="
            isDragging
              ? 'border-blue-500 bg-blue-50/70 dark:bg-blue-950/40'
              : 'border-slate-300 dark:border-slate-700 hover:border-blue-500'
          "
          @dragover.prevent="isDragging = true"
          @dragleave.self="isDragging = false"
          @drop.prevent="onDropFile"
        >
          <div class="text-sm font-medium">
            {{ selectedFile ? selectedFile.name : isDragging ? '放開滑鼠即可選取檔案' : '點擊選擇或拖曳要提交的檔案至此處' }}
          </div>
          <div v-if="selectedFile" class="text-xs text-slate-400 mt-1">{{ formatBytes(selectedFile.size) }}</div>
          <input ref="fileInputRef" type="file" class="hidden" @change="onPickFile" />
        </label>

        <div v-if="progress > 0" class="space-y-1">
          <div class="flex justify-between text-xs text-slate-500">
            <span>{{ statusMsg }}</span>
            <span>{{ progress }}%</span>
          </div>
          <UsageBar label="上傳進度" :value="progress"/>
        </div>

        <button
          type="submit"
          :disabled="!selectedFile || uploading"
          class="w-full py-2.5 px-4 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
        >
          {{ uploading ? '上傳中...' : '提交檔案' }}
        </button>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import { brand } from '@/branding'
import { ref, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { UploadCloud } from 'lucide-vue-next'
import { apiRequest, formatBytes } from '@/api/client'

const route = useRoute()
const reqInfo = ref<{ token: string; has_password: boolean } | null>(null)
const transferMode = ref<string>('cloudflare')
const password = ref('')
const selectedFile = ref<File | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const isDragging = ref(false)
const uploading = ref(false)
const progress = ref(0)
const statusMsg = ref('')
const errorMsg = ref('')

onMounted(async () => {
  try {
    const reqToken = encodeURIComponent(String(route.params.token || ''))
    const [reqRes, setupRes] = await Promise.all([
      apiRequest<{ request: { token: string; has_password: boolean } }>(
        `/api/v1/public/requests/${reqToken}`,
      ),
      apiRequest<{ transfer_mode?: string }>('/api/v1/setup/status').catch(() => ({ transfer_mode: 'cloudflare' })),
    ])
    reqInfo.value = reqRes.request
    if (setupRes.transfer_mode) {
      transferMode.value = setupRes.transfer_mode
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '收集連結無效'
  }
})

function onPickFile(e: Event) {
  const input = e.target as HTMLInputElement
  if (input.files && input.files[0]) {
    selectedFile.value = input.files[0]
    errorMsg.value = ''
  }
}

function onDropFile(e: DragEvent) {
  isDragging.value = false
  const file = e.dataTransfer?.files?.[0]
  if (file) {
    selectedFile.value = file
    errorMsg.value = ''
  }
}

async function submitFile() {
  if (!selectedFile.value) return
  uploading.value = true
  errorMsg.value = ''
  progress.value = 1
  statusMsg.value = '正在建立上傳工作...'

  try {
    const file = selectedFile.value
    const disableChunking = transferMode.value === 'direct'
    const chunkSize = disableChunking ? 0 : 8 * 1024 * 1024
    const reqToken = encodeURIComponent(String(route.params.token || ''))
    const init = await apiRequest<{
      upload: { id: string; chunk_size: number; total_chunks: number }
      node_base_url: string
      upload_token: string
    }>(`/api/v1/public/requests/${reqToken}/uploads`, {
      method: 'POST',
      body: JSON.stringify({
        password: password.value,
        file_name: file.name,
        mime_type: file.type || 'application/octet-stream',
        total_bytes: file.size,
        chunk_size: chunkSize,
        disable_chunking: disableChunking,
      }),
    })

    const totalChunks = init.upload.total_chunks
    const chunkEndpoint = `${init.node_base_url}/uploads/chunk`
    const inFlight = new Map<number, number>()
    let completedBytes = 0
    let completedCount = 0
    let cursor = 0

    const updateProgress = () => {
      let inFlightSum = 0
      for (const v of inFlight.values()) inFlightSum += v
      const totalSent = Math.min(file.size, completedBytes + inFlightSum)
      progress.value = file.size > 0 ? Math.min(95, Math.max(1, Math.round((totalSent / file.size) * 95))) : 95
      statusMsg.value = `上傳中（已完成 ${completedCount} / ${totalChunks} 片）`
    }

    const sendChunk = (idx: number): Promise<void> => {
      const start = idx * init.upload.chunk_size
      const end = Math.min(file.size, start + init.upload.chunk_size)
      const slice = file.slice(start, end)

      const runAttempt = (attempt: number): Promise<void> =>
        new Promise((resolve, reject) => {
          const xhr = new XMLHttpRequest()
          xhr.open('PUT', chunkEndpoint, true)
          xhr.setRequestHeader('Authorization', `Bearer ${init.upload_token}`)
          xhr.setRequestHeader('Content-Type', 'application/octet-stream')
          xhr.setRequestHeader('X-Upload-ID', init.upload.id)
          xhr.setRequestHeader('X-Chunk-Index', String(idx))

          xhr.upload.onprogress = (ev) => {
            if (ev.lengthComputable) {
              inFlight.set(idx, Math.min(ev.loaded, slice.size))
              updateProgress()
            }
          }
          xhr.onload = () => {
            inFlight.delete(idx)
            if (xhr.status >= 200 && xhr.status < 300) {
              completedBytes += slice.size
              completedCount++
              updateProgress()
              resolve()
              return
            }
            if (xhr.status === 405) {
              reject(new Error('目標儲存節點版本過舊，請更新 Node 服務'))
              return
            }
            const retryable = xhr.status === 408 || xhr.status === 429 || (xhr.status >= 500 && xhr.status <= 529)
            if (retryable && attempt < 3) {
              setTimeout(() => runAttempt(attempt + 1).then(resolve, reject), 800 * Math.pow(2, attempt))
            } else {
              reject(new Error(`分片 ${idx + 1} 上傳失敗 (${xhr.status})`))
            }
          }
          xhr.onerror = () => {
            inFlight.delete(idx)
            if (attempt < 3) {
              setTimeout(() => runAttempt(attempt + 1).then(resolve, reject), 800 * Math.pow(2, attempt))
            } else {
              reject(new Error(`分片 ${idx + 1} 網路中斷`))
            }
          }
          xhr.send(slice)
        })

      return runAttempt(0)
    }

    const workerCount = Math.min(3, Math.max(1, totalChunks))
    await Promise.all(
      Array.from({ length: workerCount }, async () => {
        while (cursor < totalChunks) {
          const idx = cursor++
          await sendChunk(idx)
        }
      }),
    )

    statusMsg.value = '送出背景校驗...'
    const compRes = await fetch(`${init.node_base_url}/uploads/${encodeURIComponent(init.upload.id)}/complete`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${init.upload_token}` },
    })
    if (!compRes.ok) {
      throw new Error(`完成上傳校驗失敗 (${compRes.status})`)
    }
    progress.value = 100
    statusMsg.value = '檔案已成功提交！'
    selectedFile.value = null
    if (fileInputRef.value) {
      fileInputRef.value.value = ''
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '提交失敗'
  } finally {
    uploading.value = false
  }
}
</script>
