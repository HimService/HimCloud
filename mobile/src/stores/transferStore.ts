import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import type { TransferTask } from '@/domain/models'
import { uploadFileChunked } from '@/services/uploadService'
import { useSessionStore } from './sessionStore'
import { useSettingsStore } from './settingsStore'

export const useTransferStore = defineStore('transfer', () => {
  const session = useSessionStore()
  const settings = useSettingsStore()

  const tasks = ref<TransferTask[]>([])
  const controllers = new Map<string, AbortController>()
  const canceledIds = new Set<string>()

  const activeCount = computed(
    () => tasks.value.filter((t) => ['queued', 'hashing', 'uploading', 'verifying'].includes(t.status)).length,
  )

  async function enqueueFiles(
    driveId: string,
    parentId: string,
    fileList: File[],
    onCompleted?: () => Promise<void> | void,
  ): Promise<void> {
    if (!session.isAuthenticated || fileList.length === 0) return
    const client = session.getClient()

    // 先將整批選取的檔案一次加入佇列並配置 AbortController，讓使用者可檢視完整進度並隨時取消排隊中任務
    const batchEntries = fileList.map((file) => {
      const id = crypto.randomUUID ? crypto.randomUUID() : `up_${Date.now()}_${Math.random()}`
      const task: TransferTask = {
        id,
        fileName: file.name,
        driveId,
        parentId,
        totalBytes: file.size,
        uploadedBytes: 0,
        status: 'queued',
        createdAt: new Date().toISOString(),
      }
      const controller = new AbortController()
      controllers.set(id, controller)
      return { id, file, task, controller }
    })

    for (let i = batchEntries.length - 1; i >= 0; i--) {
      tasks.value.unshift(batchEntries[i].task)
    }

    for (const { id, file, controller } of batchEntries) {
      if (canceledIds.has(id) || controller.signal.aborted) {
        updateTask(id, { status: 'canceled', errorMessage: '已取消' })
        controllers.delete(id)
        canceledIds.delete(id)
        continue
      }

      try {
        const result = await uploadFileChunked(client, {
          driveId,
          parentId,
          file,
          fileName: file.name,
          mimeType: file.type,
          chunkSizeBytes: settings.settings.chunkSizeBytes,
          signal: controller.signal,
          onStageChange: (stage) => {
            updateTask(id, { status: stage })
          },
          onProgress: (uploadedBytes) => {
            updateTask(id, { uploadedBytes })
          },
        })
        updateTask(id, {
          status: 'done',
          uploadedBytes: file.size,
          instantHit: result.instantHit,
          finishedAt: new Date().toISOString(),
        })
      } catch (err) {
        if ((err instanceof DOMException && err.name === 'AbortError') || controller.signal.aborted) {
          updateTask(id, { status: 'canceled', errorMessage: '已取消' })
        } else {
          updateTask(id, {
            status: 'error',
            errorMessage: err instanceof Error ? err.message : '上傳失敗',
          })
        }
      } finally {
        controllers.delete(id)
        canceledIds.delete(id)
      }
    }

    await onCompleted?.()
  }

  function cancelTask(taskId: string) {
    canceledIds.add(taskId)
    const ctrl = controllers.get(taskId)
    if (ctrl) {
      ctrl.abort()
    }
    const target = tasks.value.find((t) => t.id === taskId)
    if (target && target.status === 'queued') {
      updateTask(taskId, { status: 'canceled', errorMessage: '已取消' })
    }
  }

  function cancelAll() {
    for (const t of tasks.value) {
      if (['queued', 'hashing', 'uploading', 'verifying'].includes(t.status)) {
        cancelTask(t.id)
      }
    }
  }

  function clearFinished() {
    tasks.value = tasks.value.filter((t) => !['done', 'canceled', 'error'].includes(t.status))
  }

  function updateTask(id: string, patch: Partial<TransferTask>) {
    const idx = tasks.value.findIndex((t) => t.id === id)
    if (idx >= 0) {
      tasks.value[idx] = { ...tasks.value[idx], ...patch }
    }
  }

  return {
    tasks,
    activeCount,
    enqueueFiles,
    cancelTask,
    cancelAll,
    clearFinished,
  }
})
