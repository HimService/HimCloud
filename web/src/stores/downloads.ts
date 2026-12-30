import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { apiRequest } from '@/api/client'
import { requestArchiveDownloadTicket, triggerBrowserDownload } from '@/utils/archiveDownload'

export type DownloadTaskKind = 'file' | 'archive'

export type DownloadTaskStatus =
  | 'preparing'
  | 'packing'
  | 'completed'
  | 'cancelled'
  | 'failed'

export interface ArchiveProgressResponse {
  archive_id: string
  file_name: string
  status: 'pending' | 'packing' | 'completed' | 'cancelled' | 'failed'
  total_entries: number
  processed_entries: number
  total_bytes: number
  processed_bytes: number
  current_entry?: string
  error_message?: string
}

export interface DownloadTask {
  id: string
  kind: DownloadTaskKind
  fileName: string
  status: DownloadTaskStatus
  totalEntries: number
  processedEntries: number
  totalBytes: number
  processedBytes: number
  currentEntry: string
  percent: number
  downloadUrl: string
  statusUrl: string
  errorMessage: string
  createdAt: number
}

const POLL_INTERVAL_MS = 400
const MAX_CONSECUTIVE_POLL_ERRORS = 10
const MAX_RETAINED_TASKS = 20

/**
 * 依據 Node 回報的即時快照計算打包進度百分比（0~100）。
 * 優先採用原始位元組進度，若全為空資料夾／0 位元組檔案則回退以項目數計算。
 */
export function computeArchivePercent(snap: {
  status: string
  total_entries: number
  processed_entries: number
  total_bytes: number
  processed_bytes: number
}): number {
  if (snap.status === 'completed') return 100
  if (snap.total_bytes > 0) {
    return Math.min(99, Math.max(0, Math.round((snap.processed_bytes / snap.total_bytes) * 100)))
  }
  if (snap.total_entries > 0) {
    return Math.min(99, Math.max(0, Math.round((snap.processed_entries / snap.total_entries) * 100)))
  }
  return 0
}

function createTaskId(): string {
  return `dl-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

export const useDownloadStore = defineStore('downloads', () => {
  const tasks = ref<DownloadTask[]>([])
  const minimized = ref(false)

  // 管理每筆 ZIP 封存任務的輪詢計時器與連續失敗次數
  const pollTimers = new Map<string, ReturnType<typeof setTimeout>>()
  const pollErrors = new Map<string, number>()

  const hasTasks = computed(() => tasks.value.length > 0)

  const activeCount = computed(
    () => tasks.value.filter((t) => t.status === 'preparing' || t.status === 'packing').length,
  )

  const headerSummary = computed(() => {
    const packing = tasks.value.filter((t) => t.kind === 'archive' && (t.status === 'preparing' || t.status === 'packing')).length
    const active = activeCount.value
    if (packing > 0) {
      return `正在壓縮打包 ${packing} 個項目...`
    }
    if (active > 0) {
      return `正在準備下載 ${active} 個項目...`
    }
    const failed = tasks.value.filter((t) => t.status === 'failed').length
    const completed = tasks.value.filter((t) => t.status === 'completed').length
    if (failed > 0 && completed === 0) {
      return `${failed} 個下載項目失敗`
    }
    if (completed > 0) {
      return `已完成 ${completed} 個下載項目`
    }
    return '下載活動'
  })

  function stopPolling(taskId: string) {
    const timer = pollTimers.get(taskId)
    if (timer) {
      clearTimeout(timer)
      pollTimers.delete(taskId)
    }
    pollErrors.delete(taskId)
  }

  function trimOldTasks() {
    if (tasks.value.length <= MAX_RETAINED_TASKS) return
    for (let i = tasks.value.length - 1; i >= 0 && tasks.value.length > MAX_RETAINED_TASKS; i--) {
      const t = tasks.value[i]
      if (t.status === 'completed' || t.status === 'failed' || t.status === 'cancelled') {
        stopPolling(t.id)
        tasks.value.splice(i, 1)
      }
    }
  }

  function pushTask(partial: Omit<DownloadTask, 'id' | 'createdAt'>): DownloadTask {
    const task: DownloadTask = {
      id: createTaskId(),
      createdAt: Date.now(),
      ...partial,
    }
    tasks.value.unshift(task)
    minimized.value = false
    trimOldTasks()
    return tasks.value[0]
  }

  function scheduleArchivePoll(taskId: string) {
    stopPolling(taskId)
    const timer = setTimeout(() => {
      void pollArchiveStatus(taskId)
    }, POLL_INTERVAL_MS)
    pollTimers.set(taskId, timer)
  }

  async function pollArchiveStatus(taskId: string) {
    const task = tasks.value.find((t) => t.id === taskId)
    if (!task || !task.statusUrl) {
      stopPolling(taskId)
      return
    }
    if (task.status === 'completed' || task.status === 'failed' || task.status === 'cancelled') {
      stopPolling(taskId)
      return
    }

    try {
      const res = await fetch(task.statusUrl, { credentials: 'same-origin' })
      if (!res.ok) {
        throw new Error(`HTTP ${res.status}`)
      }
      const snap = (await res.json()) as ArchiveProgressResponse
      pollErrors.set(taskId, 0)

      task.totalEntries = snap.total_entries
      task.processedEntries = snap.processed_entries
      task.totalBytes = snap.total_bytes || task.totalBytes
      task.processedBytes = snap.processed_bytes
      task.currentEntry = snap.current_entry || ''
      task.percent = computeArchivePercent(snap)

      if (snap.status === 'completed') {
        task.status = 'completed'
        task.percent = 100
        task.currentEntry = ''
        stopPolling(taskId)
        return
      }
      if (snap.status === 'cancelled') {
        task.status = 'cancelled'
        task.errorMessage = snap.error_message || '已取消打包下載'
        stopPolling(taskId)
        return
      }
      if (snap.status === 'failed') {
        task.status = 'failed'
        task.errorMessage = snap.error_message || '打包過程中發生錯誤'
        stopPolling(taskId)
        return
      }

      // pending 或 packing 皆維持 packing 狀態並繼續輪詢
      task.status = 'packing'
      scheduleArchivePoll(taskId)
    } catch {
      const errCount = (pollErrors.get(taskId) || 0) + 1
      pollErrors.set(taskId, errCount)
      if (errCount >= MAX_CONSECUTIVE_POLL_ERRORS) {
        // 輪詢失敗不代表瀏覽器下載失敗，僅停止進度追蹤並提示使用者查看瀏覽器下載列
        task.status = 'completed'
        task.currentEntry = ''
        stopPolling(taskId)
        return
      }
      scheduleArchivePoll(taskId)
    }
  }

  /**
   * 發起單一檔案下載並在右下角浮動視窗顯示狀態。
   */
  async function startFileDownload(fileId: string, fileName: string, sizeBytes = 0): Promise<void> {
    const task = pushTask({
      kind: 'file',
      fileName,
      status: 'preparing',
      totalEntries: 1,
      processedEntries: 0,
      totalBytes: sizeBytes,
      processedBytes: 0,
      currentEntry: '',
      percent: 0,
      downloadUrl: '',
      statusUrl: '',
      errorMessage: '',
    })

    try {
      const res = await apiRequest<{ url: string }>(`/api/v1/files/${fileId}/download-ticket`, {
        method: 'POST',
        body: JSON.stringify({ purpose: 'download' }),
      })
      task.downloadUrl = res.url
      triggerBrowserDownload(res.url, fileName)
      task.processedEntries = 1
      task.processedBytes = sizeBytes
      task.percent = 100
      task.status = 'completed'
    } catch (err) {
      task.status = 'failed'
      task.errorMessage = err instanceof Error ? err.message : '取得下載連結失敗'
      throw err
    }
  }

  /**
   * 發起資料夾或多選檔案 ZIP 打包下載，並於右下角浮動視窗即時追蹤 Node 端打包進度。
   */
  async function startArchiveDownload(fileIds: string[], archiveName?: string): Promise<void> {
    const displayName = archiveName?.trim() || '打包下載.zip'
    const task = pushTask({
      kind: 'archive',
      fileName: displayName,
      status: 'preparing',
      totalEntries: 0,
      processedEntries: 0,
      totalBytes: 0,
      processedBytes: 0,
      currentEntry: '',
      percent: 0,
      downloadUrl: '',
      statusUrl: '',
      errorMessage: '',
    })

    try {
      const ticket = await requestArchiveDownloadTicket(fileIds, archiveName)
      task.fileName = ticket.file_name || displayName
      task.totalEntries = ticket.entry_count
      task.totalBytes = ticket.total_bytes
      task.downloadUrl = ticket.url
      task.statusUrl = ticket.status_url || ''
      task.status = 'packing'

      triggerBrowserDownload(ticket.url, task.fileName)

      if (task.statusUrl) {
        scheduleArchivePoll(task.id)
      } else {
        task.status = 'completed'
        task.percent = 100
      }
    } catch (err) {
      task.status = 'failed'
      task.errorMessage = err instanceof Error ? err.message : '打包 ZIP 下載失敗'
      throw err
    }
  }

  function retryBrowserDownload(taskId: string) {
    const task = tasks.value.find((t) => t.id === taskId)
    if (!task || !task.downloadUrl) return
    triggerBrowserDownload(task.downloadUrl, task.fileName)
    if (task.kind === 'archive' && task.statusUrl) {
      task.status = 'packing'
      task.percent = 0
      task.processedEntries = 0
      task.processedBytes = 0
      task.errorMessage = ''
      scheduleArchivePoll(task.id)
    }
  }

  function dismissTask(taskId: string) {
    stopPolling(taskId)
    tasks.value = tasks.value.filter((t) => t.id !== taskId)
  }

  function clearAll() {
    for (const t of tasks.value) {
      stopPolling(t.id)
    }
    tasks.value = []
    minimized.value = false
  }

  function toggleMinimized() {
    minimized.value = !minimized.value
  }

  return {
    tasks,
    minimized,
    hasTasks,
    activeCount,
    headerSummary,
    startFileDownload,
    startArchiveDownload,
    retryBrowserDownload,
    dismissTask,
    clearAll,
    toggleMinimized,
  }
})
