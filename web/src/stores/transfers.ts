import {useAuthStore} from './auth'
import { defineStore } from 'pinia'
import { ref, computed, watch } from 'vue'
import { apiRequest } from '@/api/client'
import {
  listPersistedUploads,
  type PersistedUpload,
  makeFileFingerprint,
  removePersistedUpload,
  savePersistedUpload,
} from '@/utils/transferDb'

export type TransferStatus =
  | 'queued'
  | 'uploading'
  | 'paused'
  | 'verifying'
  | 'completed'
  | 'failed'
  | 'cancelled'

export type UploadConflictAction = 'replace' | 'keep_both'

export type PrepareStage = 'scanning' | 'folders' | 'conflicts'

export interface PreparingUploadBatch {
  id: string
  label: string
  stage: PrepareStage
  detail: string
  processed: number
  total: number
  totalFiles: number
  startedAt: number
}

export interface TransferTask {
  id: string
  uploadId: string
  fileId: string // 上傳完成後對應的雲端檔案 ID，供傳輸中心直接查看預覽
  driveId: string
  parentId: string
  file: File | null
  record: PersistedUpload
  waiting?: boolean
  retryAt?: number
  fileName: string
  mimeType: string
  conflictAction: UploadConflictAction
  totalBytes: number
  uploadedBytes: number
  chunkSize: number
  totalChunks: number
  completedChunks: number[]
  status: TransferStatus
  verifyPercent: number
  speedBps: number
  etaSeconds: number
  errorMessage: string
  nodeBaseUrl: string
  uploadToken: string
  tokenIssuedAt: number
}

// 全域傳輸效能調校常數（針對 Cloudflare 免費 Tunnel 跨網域特性設計）
const DEFAULT_CHUNK_SIZE_MB = 8 // 8 MiB 兼顧 Tunnel 吞吐與抖動重傳成本，遠低於 100 MB 上限
const DEFAULT_CHUNK_CONCURRENCY = 4
const MAX_CONCURRENT_FILES = 2 // 避免一次多檔拖曳撐爆瀏覽器同源連線數與 cloudflared
const HASH_WORKER_POOL_SIZE = 2


const PROGRESS_THROTTLE_MS = 150
const SPEED_WINDOW_MS = 3000
const TOKEN_REFRESH_THRESHOLD_MS = 210_000

const hashWorkers: Array<Worker | null> = Array.from({ length: HASH_WORKER_POOL_SIZE }, () => null)
let hashWorkerCursor = 0
let hashSeq = 0
const pendingHashes = new Map<
  number,
  { workerIdx: number; resolve: (hex: string) => void; reject: (err: Error) => void }
>()

function getHashWorker(idx: number): Worker {
  let w = hashWorkers[idx]
  if (!w) {
    w = new Worker(new URL('../workers/hashWorker.ts', import.meta.url), { type: 'module' })
    w.onmessage = (e: MessageEvent<{ id: number; hex?: string; error?: string }>) => {
      const entry = pendingHashes.get(e.data.id)
      if (!entry) return
      pendingHashes.delete(e.data.id)
      if (e.data.error) entry.reject(new Error(e.data.error))
      else entry.resolve(e.data.hex || '')
    }
    w.onerror = () => {
      // Worker 異常時立即釋放等待中的 Promise，避免上傳永久卡死
      for (const [k, entry] of pendingHashes.entries()) {
        if (entry.workerIdx === idx) {
          pendingHashes.delete(k)
          entry.resolve('')
        }
      }
      hashWorkers[idx] = null
    }
    hashWorkers[idx] = w
  }
  return w
}

// 直接傳遞 Blob 給 Worker（零主執行緒記憶體拷貝），由 Worker 讀取並以硬體加速計算 SHA-256
function computeChunkSHA256(blob: Blob): Promise<string> {
  try {
    const workerIdx = hashWorkerCursor++ % HASH_WORKER_POOL_SIZE
    const worker = getHashWorker(workerIdx)
    const id = ++hashSeq
    return new Promise((resolve, reject) => {
      pendingHashes.set(id, { workerIdx, resolve, reject })
      worker.postMessage({ id, blob })
    })
  } catch {
    return Promise.resolve('')
  }
}

class ChunkUploadError extends Error {
  status: number
  retryable: boolean
  constructor(message: string, status: number, retryable: boolean) {
    super(message)
    this.status = status
    this.retryable = retryable
  }
}

// Cloudflare Tunnel 常見暫時性錯誤碼（網路中斷、限流、5xx、520-524 邊緣逾時）均允許自動重試
function isRetryableStatus(status: number): boolean {
  return status === 0 || status === 408 || status === 429 || (status >= 500 && status <= 529)
}

function uploadChunkWithXHR(options: {
  url: string
  headers: Record<string, string>
  body: Blob
  onProgress: (loadedBytes: number) => void
  onRegisterXhr: (xhr: XMLHttpRequest) => void
  onUnregisterXhr: (xhr: XMLHttpRequest) => void
}): Promise<void> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    options.onRegisterXhr(xhr)

    xhr.open('PUT', options.url, true)
    for (const [k, v] of Object.entries(options.headers)) {
      xhr.setRequestHeader(k, v)
    }

    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable) {
        options.onProgress(Math.min(ev.loaded, options.body.size))
      }
    }

    xhr.onload = () => {
      options.onUnregisterXhr(xhr)
      if (xhr.status >= 200 && xhr.status < 300) {
        options.onProgress(options.body.size)
        resolve()
        return
      }
      let msg = `分片上傳失敗 (${xhr.status})`
      try {
        const parsed = JSON.parse(xhr.responseText || '{}')
        if (parsed.error) msg = parsed.error
      } catch {
        // 忽略非 JSON 回應（例如 Cloudflare 502/524 HTML 頁面）
      }
      reject(new ChunkUploadError(msg, xhr.status, isRetryableStatus(xhr.status)))
    }

    xhr.onerror = () => {
      options.onUnregisterXhr(xhr)
      reject(new ChunkUploadError('網路連線中斷，正在嘗試重傳', 0, true))
    }

    xhr.onabort = () => {
      options.onUnregisterXhr(xhr)
      reject(new ChunkUploadError('ABORTED', -1, false))
    }

    xhr.send(options.body)
  })
}

const MAX_BROWSER_HASH_BYTES = 64 * 1024 * 1024 // 超過 64 MiB 整檔直傳時跳過瀏覽器端雜湊，避免整檔載入 RAM

const SPEED_HISTORY_LENGTH = 60
const PREF_MAX_CONCURRENT_KEY = 'mycloud_transfer_max_concurrent'
const PREF_SPEED_LIMIT_KEY = 'mycloud_transfer_speed_limit_mbps'
const PREF_NOTIFY_COMPLETE_KEY = 'mycloud_transfer_notify_complete'

function readIntPref(key: string, fallback: number, min: number, max: number): number {
  try {
    const raw = localStorage.getItem(key)
    if (raw === null) return fallback
    const parsed = Number(raw)
    if (!Number.isFinite(parsed)) return fallback
    return Math.min(max, Math.max(min, Math.round(parsed)))
  } catch {
    return fallback
  }
}

function readBoolPref(key: string, fallback: boolean): boolean {
  try {
    const raw = localStorage.getItem(key)
    if (raw === null) return fallback
    return raw === 'true'
  } catch {
    return fallback
  }
}

export type TransferMode = 'cloudflare' | 'direct' | 'custom'

export const useTransferStore = defineStore('transfers', () => {
  const tasks = ref<TransferTask[]>([])
  const preparingBatches = ref<PreparingUploadBatch[]>([])
  const transferMode = ref<TransferMode>('cloudflare')
  const concurrency = ref(DEFAULT_CHUNK_CONCURRENCY)
  // 依帳號方案限制同時上傳的檔案數量
  const auth=useAuthStore()
  const fileCap=computed(()=>Math.max(1,auth.plan?.max_concurrency||1))
  const speedCap=computed(()=>Math.max(0,auth.plan?.max_upload_mbps??1))
  const preferredFiles=ref(readIntPref(PREF_MAX_CONCURRENT_KEY,MAX_CONCURRENT_FILES,1,Number.MAX_SAFE_INTEGER))
  const maxConcurrentFiles=computed(()=>Math.min(fileCap.value,preferredFiles.value))
  // 上傳限速（MiB/s，0 表示不限速）
  const preferredSpeed=ref(readIntPref(PREF_SPEED_LIMIT_KEY,0,0,Number.MAX_SAFE_INTEGER))
  const uploadSpeedLimitMBps=computed(()=>speedCap.value?Math.min(preferredSpeed.value||speedCap.value,speedCap.value):preferredSpeed.value)
  const speedOptions=computed(()=>[...new Set([1,2,5,10,20,25,50,100,200,500,speedCap.value,uploadSpeedLimitMBps.value])].filter(n=>n>0&&(!speedCap.value||n<=speedCap.value)).sort((a,b)=>a-b))
  // 傳輸完成桌面通知開關
  const notifyOnComplete = ref(readBoolPref(PREF_NOTIFY_COMPLETE_KEY, false))
  // 最近 60 秒即時總傳輸速度（bytes/sec），供速度曲線圖繪製
  const speedHistory = ref<number[]>(Array.from({ length: SPEED_HISTORY_LENGTH }, () => 0))
  // chunkSizeMB === 0 表示「關閉分片（整檔串流直傳）」，僅在 direct / custom 模式下允許
  const chunkSizeMB = ref(DEFAULT_CHUNK_SIZE_MB)
  const onAnyCompleted = ref<(() => void) | null>(null)
  let sseSource: EventSource | null = null
  let configApplied = false
  let speedSamplerTimer: ReturnType<typeof setInterval> | null = null
  let nextAllowedSendAt = 0

  const canDisableChunking = computed(() => transferMode.value !== 'cloudflare')

  function setMaxConcurrentFiles(val: number) {
    const clamped = Math.min(fileCap.value, Math.max(1, Math.round(val || 1)))
    preferredFiles.value = clamped
    try {
      localStorage.setItem(PREF_MAX_CONCURRENT_KEY, String(clamped))
    } catch {
      // 忽略
    }
    scheduleNextQueuedTasks()
  }

  function setUploadSpeedLimitMBps(val: number) {
    const clamped = Math.min(speedCap.value||Number.MAX_SAFE_INTEGER,Math.max(0,Math.round(val||0)))
    preferredSpeed.value = clamped
    nextAllowedSendAt = 0
    try {
      localStorage.setItem(PREF_SPEED_LIMIT_KEY, String(clamped))
    } catch {
      // 忽略
    }
  }

  async function setNotifyOnComplete(enabled: boolean): Promise<boolean> {
    if (enabled && typeof window !== 'undefined' && 'Notification' in window) {
      if (Notification.permission === 'default') {
        const perm = await Notification.requestPermission()
        if (perm !== 'granted') {
          notifyOnComplete.value = false
          return false
        }
      } else if (Notification.permission === 'denied') {
        notifyOnComplete.value = false
        return false
      }
    }
    notifyOnComplete.value = enabled
    try {
      localStorage.setItem(PREF_NOTIFY_COMPLETE_KEY, String(enabled))
    } catch {
      // 忽略
    }
    return notifyOnComplete.value
  }

  function sendCompletionNotification(fileName: string) {
    if (!notifyOnComplete.value || typeof window === 'undefined' || !('Notification' in window)) return
    if (Notification.permission !== 'granted') return
    try {
      new Notification('MyCloud 上傳完成', {
        body: `檔案「${fileName}」已完成上傳與完整性校驗。`,
      })
    } catch {
      // 忽略通知權限例外
    }
  }

  // 上傳節流器：當使用者設定限速時，依分片大小計算下一次可發送時間窗，避免瞬間衝破頻寬上限
  async function throttleChunkSend(chunkBytes: number, task: TransferTask): Promise<void> {
    const limitMBps = uploadSpeedLimitMBps.value
    if (limitMBps <= 0 || chunkBytes <= 0) return
    const limitBps = limitMBps * 1024 * 1024
    const now = Date.now()
    const waitMs = Math.max(0, nextAllowedSendAt - now)
    const durationMs = Math.ceil((chunkBytes / limitBps) * 1000)
    nextAllowedSendAt = Math.max(now, nextAllowedSendAt) + durationMs
    if (waitMs > 0) {
      await new Promise((resolve) => setTimeout(resolve, waitMs))
      if (task.status !== 'uploading') return
    }
  }

  function ensureSpeedSampler() {
    if (speedSamplerTimer !== null || typeof window === 'undefined') return
    speedSamplerTimer = setInterval(() => {
      const hasActive = tasks.value.some((t) => t.status === 'uploading' || t.status === 'verifying')
      const totalBps = tasks.value.reduce((acc, t) => acc + (t.status === 'uploading' ? t.speedBps : 0), 0)
      if (!hasActive && totalBps === 0 && speedHistory.value.every((v) => v === 0)) {
        if (speedSamplerTimer !== null) {
          clearInterval(speedSamplerTimer)
          speedSamplerTimer = null
        }
        return
      }
      speedHistory.value = [...speedHistory.value.slice(1), totalBps]
    }, 1000)
  }

  // 關閉分頁／重新整理前提醒：只要仍有上傳中、校驗中或準備中任務就觸發瀏覽器確認
  if (typeof window !== 'undefined') {
    window.addEventListener('beforeunload', (e: BeforeUnloadEvent) => {
      if (activeCount.value > 0 || preparingBatches.value.length > 0) {
        e.preventDefault()
        e.returnValue = ''
      }
    })
  }

  function applyServerTransferConfig(cfg: { mode?: string; chunkSizeMB?: number; concurrency?: number }) {
    const normalizedMode: TransferMode =
      cfg.mode === 'direct' || cfg.mode === 'custom' ? cfg.mode : 'cloudflare'
    transferMode.value = normalizedMode

    if (cfg.concurrency && cfg.concurrency >= 1 && cfg.concurrency <= 16) {
      concurrency.value = cfg.concurrency
    }

    if (!configApplied) {
      configApplied = true
      if (normalizedMode === 'direct') {
        chunkSizeMB.value = 0 // 直連模式預設關閉分片，走單一串流直傳
      } else if (normalizedMode === 'cloudflare') {
        const mb = cfg.chunkSizeMB && cfg.chunkSizeMB >= 1 ? Math.min(64, cfg.chunkSizeMB) : DEFAULT_CHUNK_SIZE_MB
        chunkSizeMB.value = mb
      } else if (cfg.chunkSizeMB && cfg.chunkSizeMB >= 1) {
        chunkSizeMB.value = cfg.chunkSizeMB
      }
    } else if (normalizedMode === 'cloudflare' && chunkSizeMB.value <= 0) {
      chunkSizeMB.value = DEFAULT_CHUNK_SIZE_MB
    }
  }

  // 追蹤每個任務進行中的 XHR，讓「暫停／取消」可立即中斷傳輸
  const activeTaskXhrs = new Map<string, Set<XMLHttpRequest>>()
  // 單飛鎖：避免同一個 uploadId 的多個併發分片同時觸發 refresh-token
  const tokenRefreshInFlight = new Map<string, Promise<void>>()

  const isPreparing = computed(() => preparingBatches.value.length > 0)
  const preparingFileCount = computed(() =>
    preparingBatches.value.reduce((acc, b) => acc + Math.max(0, b.totalFiles), 0),
  )

  function beginPrepareBatch(options: {
    label: string
    stage: PrepareStage
    detail: string
    totalFiles?: number
    total?: number
  }): string {
    const id = crypto.randomUUID ? crypto.randomUUID() : `prep-${Date.now()}-${Math.random()}`
    preparingBatches.value.push({
      id,
      label: options.label,
      stage: options.stage,
      detail: options.detail,
      processed: 0,
      total: options.total ?? 0,
      totalFiles: options.totalFiles ?? 0,
      startedAt: Date.now(),
    })
    return id
  }

  function updatePrepareBatch(
    id: string,
    patch: Partial<Pick<PreparingUploadBatch, 'label' | 'stage' | 'detail' | 'processed' | 'total' | 'totalFiles'>>,
  ) {
    const target = preparingBatches.value.find((b) => b.id === id)
    if (!target) return
    Object.assign(target, patch)
  }

  function endPrepareBatch(id: string) {
    const idx = preparingBatches.value.findIndex((b) => b.id === id)
    if (idx >= 0) {
      preparingBatches.value.splice(idx, 1)
    }
  }

  const activeCount = computed(() =>
    tasks.value.filter((t) => t.status === 'uploading' || t.status === 'verifying' || t.status === 'queued').length,
  )
  const totalSpeedBps = computed(() =>
    tasks.value.reduce((acc, t) => acc + (t.status === 'uploading' ? t.speedBps : 0), 0),
  )
  const failedCount = computed(() => tasks.value.filter((t) => t.status === 'failed').length)
  const completedCount = computed(() => tasks.value.filter((t) => t.status === 'completed').length)
  const queuedCount = computed(() => tasks.value.filter((t) => t.status === 'queued').length)
  const overallPercent = computed(() => {
    const activeTasks = tasks.value.filter((t) => t.status !== 'cancelled')
    if (activeTasks.length === 0) return 0
    const total = activeTasks.reduce((acc, t) => acc + Math.max(1, t.totalBytes), 0)
    const done = activeTasks.reduce(
      (acc, t) => acc + (t.status === 'completed' ? Math.max(1, t.totalBytes) : Math.min(t.totalBytes, t.uploadedBytes)),
      0,
    )
    return Math.min(100, Math.round((done / total) * 100))
  })
  const overallEtaSeconds = computed(() => {
    if (totalSpeedBps.value <= 0) return 0
    const remainingBytes = tasks.value
      .filter((t) => t.status === 'uploading' || t.status === 'queued')
      .reduce((acc, t) => acc + Math.max(0, t.totalBytes - t.uploadedBytes), 0)
    return remainingBytes > 0 ? Math.ceil(remainingBytes / totalSpeedBps.value) : 0
  })

  function abortTaskXhrs(taskId: string) {
    const set = activeTaskXhrs.get(taskId)
    if (!set) return
    for (const xhr of Array.from(set)) {
      try {
        xhr.abort()
      } catch {
        // 忽略
      }
    }
    set.clear()
  }

  function scheduleNextQueuedTasks() {
    if (!navigator.onLine) return
    const uploadingCount = tasks.value.filter((t) => t.status === 'uploading').length
    const availableSlots = maxConcurrentFiles.value - uploadingCount
    if (availableSlots <= 0) return

    // 依清單由上而下順序啟動排隊任務，讓「拖曳排序／置頂／上移」直接決定優先權
    const queued = tasks.value.filter((t) => t.status === 'queued' && !activeTaskXhrs.has(t.id))
    if (queued.length > 0) {
      ensureSpeedSampler()
    }
    for (let i = 0; i < Math.min(availableSlots, queued.length); i++) {
      void startTask(queued[i])
    }
  }

  function connectSSE() {
    if (sseSource) return
    sseSource = new EventSource('/api/v1/events', { withCredentials: true })
    sseSource.addEventListener('protection.status',(ev:MessageEvent)=>{
      if(!('Notification' in window)||Notification.permission!=='granted'||localStorage.getItem('mycloud-protection-alerts')!=='yes')return
      try{
        const {title,message}=JSON.parse(ev.data).data
        new Notification(title,{body:message})
      } catch { /* Browser may require a service worker. */ }
    })
    sseSource.addEventListener('upload.progress', (ev: MessageEvent) => {
      try {
        const parsed = JSON.parse(ev.data)
        const uploadId = parsed?.data?.upload_id
        const bytesVerified = Number(parsed?.data?.bytes_verified || 0)
        const totalBytes = Number(parsed?.data?.total_bytes || 0)
        const task = tasks.value.find((t) => t.uploadId === uploadId)
        if (task && task.status === 'verifying' && totalBytes > 0) {
          task.verifyPercent = Math.min(99, Math.round((bytesVerified / totalBytes) * 100))
        }
      } catch {
        // 忽略格式異常事件
      }
    })
    sseSource.addEventListener('upload.completed', (ev: MessageEvent) => {
      try {
        const parsed = JSON.parse(ev.data)
        const uploadId = parsed?.data?.upload_id
        const fileObj = parsed?.data?.file
        const task = tasks.value.find((t) => t.uploadId === uploadId)
        if (task) {
          task.status = 'completed'
          void removePersistedUpload(task.record.fingerprint)
          task.verifyPercent = 100
          task.uploadedBytes = task.totalBytes
          task.speedBps = 0
          task.etaSeconds = 0
          if (fileObj?.id) task.fileId = fileObj.id
          sendCompletionNotification(task.fileName)
          onAnyCompleted.value?.()
        }
      } catch {
        // 忽略格式異常事件
      }
    })
    sseSource.addEventListener('upload.failed', (ev: MessageEvent) => {
      try {
        const parsed = JSON.parse(ev.data)
        const uploadId = parsed?.data?.upload_id
        const task = tasks.value.find((t) => t.uploadId === uploadId)
        if (task) {
          task.status = 'failed'
          task.errorMessage = parsed?.data?.error || '伺服器整檔校驗失敗'
        }
      } catch {
        // 忽略
      }
    })
  }

  const missingCount = computed(() => tasks.value.filter(t => !t.file && t.status === 'paused').length)

  function checkpoint(t: TransferTask, confirmedBytes: number) {
    Object.assign(t.record, { uploadId: t.uploadId, nodeBaseUrl: t.nodeBaseUrl, fileName: t.fileName,
      totalChunks: t.totalChunks, chunkSize: t.chunkSize, confirmedBytes, updatedAt: Date.now() })
    return savePersistedUpload({ ...t.record })
  }

  function attachFile(t: TransferTask, file: File) {
    const r = t.record
    if (r.owner !== auth.user?.id || t.status !== 'paused') return
    if (file.name !== r.originalName || file.size !== r.size || file.lastModified !== r.modified) {
      t.errorMessage = '檔名、大小或修改時間不符，請選取原檔「' + r.originalName + '」'
      return
    }
    t.file = file
    t.mimeType = file.type || t.mimeType
    connectSSE()
    resumeTask(t.id)
  }

  async function syncSession(t: TransferTask) {
    const initial = t.status
    await ensureFreshToken(t, true)
    const res = await fetch(t.nodeBaseUrl + '/uploads/' + t.uploadId + '/status', {
      headers: { Authorization: 'Bearer ' + t.uploadToken }, cache: 'no-store',
    })
    if (!res.ok) throw new Error('無法取得分片進度，請稍後重試')
    const st = await res.json()
    if (t.status !== initial || (initial === 'paused' && t.file)) return
    if (['completed', 'cancelled', 'expired', 'failed'].includes(st.status)) {
      t.status = st.status === 'completed' ? 'completed' : 'cancelled'
      if (t.status === 'completed') t.uploadedBytes = t.totalBytes
      await removePersistedUpload(t.record.fingerprint)
      return
    }
    if (st.status === 'verifying') {
      t.status = 'verifying'
      void pollVerificationStatus(t)
      return
    }
    if (st.total_bytes !== t.totalBytes || st.chunk_size !== t.chunkSize || !Array.isArray(st.completed_chunks))
      throw new Error('節點分片資訊不符，已保留原進度')
    t.completedChunks = st.completed_chunks
    t.uploadedBytes = st.uploaded_bytes
    await checkpoint(t, t.uploadedBytes)
  }

  async function restoreUploads(owner: string) {
    const records = (await listPersistedUploads()).filter(r => !r.owner || r.owner === owner)
      .sort((a,b) => Number(!!b.owner) - Number(!!a.owner) || b.updatedAt - a.updatedAt)
    const pending: TransferTask[] = []
    for (const r of records) {
      if (auth.user?.id !== owner) return
      if (!r.owner) {
        // 舊版沒有帳號欄位，先由 Panel 確認擁有者。
        try {
          const { upload: u } = await apiRequest<{upload: {user_id:string;drive_id:string;parent_id:string;file_name:string;total_bytes:number}}>('/api/v1/uploads/' + r.uploadId)
          if (u.user_id !== owner || auth.user?.id !== owner) continue
          const prefix = u.drive_id + ':' + u.parent_id + ':'
          const parts = r.fingerprint.slice(prefix.length).split(':')
          const modified = Number(parts.pop())
          if (!r.fingerprint.startsWith(prefix) || Number(parts.pop()) !== u.total_bytes) continue
          Object.assign(r, { owner, driveId:u.drive_id, parentId:u.parent_id, originalName:parts.join(':'), modified, size:u.total_bytes, fileName:u.file_name })
        } catch { continue }
      }
      if (!r.driveId || r.size === undefined || !r.originalName || tasks.value.some(t =>
        t.record.fingerprint === r.fingerprint || (r.uploadId && t.uploadId === r.uploadId))) continue
      tasks.value.push({
        id: 'restore-' + r.fingerprint, record:r, file:null, fileName:r.fileName || r.originalName,
        driveId:r.driveId, parentId:r.parentId || '', uploadId:r.uploadId, fileId:'', mimeType:'application/octet-stream',
        conflictAction:r.conflictAction || 'replace', totalBytes:r.size, uploadedBytes:r.confirmedBytes || 0,
        chunkSize:r.chunkSize, totalChunks:r.totalChunks, completedChunks:[], status:'paused',
        verifyPercent:0, speedBps:0, etaSeconds:0, errorMessage:'', nodeBaseUrl:r.nodeBaseUrl, uploadToken:'', tokenIssuedAt:0,
      })
      if (r.uploadId) pending.push(tasks.value[tasks.value.length - 1])
    }
    async function refresh() {
      while (pending.length && auth.user?.id === owner) {
        const t = pending.shift()!
        if (t.file || t.status !== 'paused') continue
        try {
          const { upload } = await apiRequest<{upload:{status:string}}>('/api/v1/uploads/' + t.uploadId)
          if (t.file || t.status !== 'paused') continue
          if (['completed','cancelled','expired','failed'].includes(upload.status)) {
            removeTask(t.id)
            await removePersistedUpload(t.record.fingerprint)
          } else if (upload.status === 'verifying') {
            t.status = 'verifying'
            void pollVerificationStatus(t)
          } else await syncSession(t)
        } catch {
          if (!t.file) t.errorMessage = '暫時無法同步，已保留進度，續傳時會再確認'
        }
      }
    }
    await Promise.all(Array.from({length:3}, refresh))
  }

  function networkChanged() {
    for (const t of tasks.value) {
      if (!navigator.onLine && t.status === 'uploading') {
        t.waiting = true
        pauseTask(t.id)
      } else if (navigator.onLine && (t.waiting || t.retryAt) && !activeTaskXhrs.has(t.id)) {
        resumeTask(t.id)
      }
    }
    scheduleNextQueuedTasks()
  }

  watch(() => auth.user?.id, (owner, previous) => {
    if (previous) {
      for (const t of tasks.value) {
        t.status = 'cancelled'
        abortTaskXhrs(t.id)
      }
      tasks.value = []
      preparingBatches.value = []
      sseSource?.close()
      sseSource = null
    }
    if (owner) void restoreUploads(owner)
  }, { immediate:true, flush:'sync' })

  function enqueueFiles(
    driveId: string,
    parentId: string,
    fileList: FileList | File[],
    conflictAction: UploadConflictAction = 'replace',
  ) {
    connectSSE()
    const files = Array.from(fileList)
    const disableChunking = canDisableChunking.value && chunkSizeMB.value === 0
    for (const file of files) {
      const owner = auth.user?.id
      if (!owner) return
      const fingerprint = owner + ':' + makeFileFingerprint(driveId, parentId, file)
      const prior = tasks.value.find(t => (t.record.fingerprint === fingerprint || owner + ':' + t.record.fingerprint === fingerprint) && !['completed','cancelled'].includes(t.status))
      if (prior) {
        if (!prior.file && prior.status === 'paused') attachFile(prior, file)
        else if (prior.status === 'failed' || prior.status === 'paused') resumeTask(prior.id)
        continue
      }
      const cSize = disableChunking
        ? Math.max(1, file.size)
        : Math.min(64, Math.max(1, chunkSizeMB.value || DEFAULT_CHUNK_SIZE_MB)) * 1024 * 1024
      const totalChunks = disableChunking || file.size === 0 ? 1 : Math.ceil(file.size / cSize)
      const taskId = crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${Math.random()}`
      const rawTask: TransferTask = {
        id: taskId,
        record: { owner, fingerprint, driveId, parentId, originalName: file.name, fileName: file.name,
          modified: file.lastModified, size: file.size, conflictAction, uploadId: '', nodeBaseUrl: '',
          chunkSize: cSize, totalChunks, updatedAt: Date.now() },
        uploadId: '',
        fileId: '',
        driveId,
        parentId,
        file,
        fileName: file.name,
        mimeType: file.type || 'application/octet-stream',
        conflictAction,
        totalBytes: file.size,
        uploadedBytes: 0,
        chunkSize: cSize,
        totalChunks,
        completedChunks: [],
        status: 'queued',
        verifyPercent: 0,
        speedBps: 0,
        etaSeconds: 0,
        errorMessage: '',
        nodeBaseUrl: '',
        uploadToken: '',
        tokenIssuedAt: 0,
      }
      tasks.value.unshift(rawTask)
      void savePersistedUpload(rawTask.record)
    }
    scheduleNextQueuedTasks()
  }

  async function ensureFreshToken(task: TransferTask, force = false): Promise<void> {
    if (!force && Date.now() - task.tokenIssuedAt < TOKEN_REFRESH_THRESHOLD_MS && task.uploadToken) {
      return
    }
    const existing = tokenRefreshInFlight.get(task.uploadId)
    if (existing) {
      return existing
    }
    const req = (async () => {
      const res = await apiRequest<{ upload_token: string }>(`/api/v1/uploads/${task.uploadId}/refresh-token`, {
        method: 'POST',
      })
      task.uploadToken = res.upload_token
      task.tokenIssuedAt = Date.now()
    })()
    tokenRefreshInFlight.set(task.uploadId, req)
    try {
      await req
    } finally {
      tokenRefreshInFlight.delete(task.uploadId)
    }
  }

  async function startTask(task: TransferTask) {
    if (task.status === 'cancelled' || task.status === 'completed' || task.status === 'uploading') return
    task.status = 'uploading'
    task.errorMessage = ''
    task.verifyPercent = 0

    const file = task.file
    if (!file) { task.status = 'paused'; return }
    const xhrSet = new Set<XMLHttpRequest>()
    activeTaskXhrs.set(task.id, xhrSet)

    try {
      if (task.uploadId) await syncSession(task)
      if (task.status !== 'uploading') return

      // 1. 建立全新上傳工作
      if (!task.uploadId) {
        const isDirectSingleShot = canDisableChunking.value && task.totalChunks === 1 && task.chunkSize >= task.totalBytes
        const init = await apiRequest<{
          upload: { id: string; file_name?: string; chunk_size: number; total_chunks: number }
          node_base_url: string
          upload_token: string
        }>('/api/v1/uploads', {
          method: 'POST',
          body: JSON.stringify({
            drive_id: task.driveId,
            parent_id: task.parentId,
            file_name: task.fileName,
            mime_type: task.mimeType,
            total_bytes: task.totalBytes,
            chunk_size: isDirectSingleShot ? 0 : task.chunkSize,
            disable_chunking: isDirectSingleShot,
            conflict_action: task.conflictAction || 'replace',
          }),
        })
        task.uploadId = init.upload.id
        if (init.upload.file_name) {
          task.fileName = init.upload.file_name
        }
        task.chunkSize = init.upload.chunk_size
        task.totalChunks = init.upload.total_chunks
        task.nodeBaseUrl = init.node_base_url
        task.uploadToken = init.upload_token
        task.tokenIssuedAt = Date.now()

        if ((task.status as TransferStatus) === 'cancelled') return
        await checkpoint(task, 0)
      }

      if (task.status !== 'uploading') return

      // 2. 並行上傳剩餘分片（XHR 即時進度 + 滑動視窗測速 + 自動重試 + 固定 URL 減少 CORS Preflight）
      const doneSet = new Set(task.completedChunks)
      const pendingIndices: number[] = []
      for (let i = 0; i < task.totalChunks; i++) {
        if (!doneSet.has(i)) pendingIndices.push(i)
      }

      let completedBytes = task.uploadedBytes
      const inFlightBytes = new Map<number, number>()
      const speedSamples: Array<{ ts: number; bytes: number }> = [{ ts: Date.now(), bytes: completedBytes }]
      let lastUiUpdate = 0

      const syncProgress = (force = false) => {
        const now = Date.now()
        if (!force && now - lastUiUpdate < PROGRESS_THROTTLE_MS) return
        lastUiUpdate = now

        let inFlightSum = 0
        for (const v of inFlightBytes.values()) inFlightSum += v
        const currentTotal = Math.min(task.totalBytes, completedBytes + inFlightSum)
        task.uploadedBytes = currentTotal

        speedSamples.push({ ts: now, bytes: currentTotal })
        const cutoff = now - SPEED_WINDOW_MS
        while (speedSamples.length > 2 && speedSamples[0].ts < cutoff) {
          speedSamples.shift()
        }
        const oldest = speedSamples[0]
        const dtSec = Math.max(0.15, (now - oldest.ts) / 1000)
        const deltaBytes = Math.max(0, currentTotal - oldest.bytes)
        task.speedBps = deltaBytes / dtSec
        task.etaSeconds = task.speedBps > 0 ? Math.ceil((task.totalBytes - currentTotal) / task.speedBps) : 0
      }

      let stopped = false
      let cursor = 0
      const chunkEndpoint = `${task.nodeBaseUrl}/uploads/chunk`

      const uploadOneChunk = async (idx: number) => {
        const start = idx * task.chunkSize
        const end = Math.min(task.totalBytes, start + task.chunkSize)
        const slice = file.slice(start, end)
        // 整檔直傳大檔（>64 MiB）跳過瀏覽器端雜湊，由底層直接串流送出並交由 Node 端校驗
        const sha256Hex = slice.size <= MAX_BROWSER_HASH_BYTES ? await computeChunkSHA256(slice) : ''

        const MAX_CHUNK_RETRIES=Math.min(8,Math.max(0,Number(localStorage.getItem('retryCount')??3)))
        const RETRY_BASE_DELAY_MS=Math.min(5000,Math.max(200,Number(localStorage.getItem('retryDelay')??800)))
        for (let attempt = 0; attempt <= MAX_CHUNK_RETRIES; attempt++) {
          if (stopped || task.status !== 'uploading') return

          while(!navigator.onLine && task.status==='uploading')await new Promise(r=>setTimeout(r,1000))
          await throttleChunkSend(slice.size, task)
          if (stopped || task.status !== 'uploading') return

          await ensureFreshToken(task, attempt > 0)
          if (stopped || task.status !== 'uploading') return

          const headers: Record<string, string> = {
            Authorization: `Bearer ${task.uploadToken}`,
            'Content-Type': 'application/octet-stream',
            'X-Upload-ID': task.uploadId,
            'X-Chunk-Index': String(idx),
          }
          if (sha256Hex) {
            headers['X-Chunk-SHA256'] = sha256Hex
          }

          inFlightBytes.set(idx, 0)
          try {
            await uploadChunkWithXHR({
              url: chunkEndpoint,
              headers,
              body: slice,
              onProgress: (loaded) => {
                inFlightBytes.set(idx, loaded)
                syncProgress(false)
              },
              onRegisterXhr: (xhr) => xhrSet.add(xhr),
              onUnregisterXhr: (xhr) => xhrSet.delete(xhr),
            })

            inFlightBytes.delete(idx)
            completedBytes = Math.min(task.totalBytes, completedBytes + slice.size)
            task.completedChunks.push(idx)
            if (task.status === 'uploading') void checkpoint(task, completedBytes)
            syncProgress(true)
            return
          } catch (err) {
            inFlightBytes.delete(idx)
            syncProgress(true)

            if (err instanceof ChunkUploadError && err.message === 'ABORTED') {
              return
            }
            if (err instanceof ChunkUploadError && err.status === 405) {
              throw new Error('目標儲存節點版本過舊（不支援固定分片端點），請更新 Node 服務')
            }
            // Token 過期（401）時立即強制刷新重試一次
            if (err instanceof ChunkUploadError && err.status === 401 && attempt < MAX_CHUNK_RETRIES) {
              await ensureFreshToken(task, true)
              continue
            }
            const canRetry = err instanceof ChunkUploadError && err.retryable && attempt < MAX_CHUNK_RETRIES
            if (!canRetry) {
              throw err
            }
            const backoff = RETRY_BASE_DELAY_MS * Math.pow(2, attempt)
            await new Promise((r) => setTimeout(r, Math.min(30000,backoff)))
          }
        }
      }

      const workerLoop = async () => {
        while (!stopped && cursor < pendingIndices.length) {
          if (stopped || task.status !== 'uploading') return
          const idx = pendingIndices[cursor++]
          await uploadOneChunk(idx)
        }
      }

      const workers = Array.from({ length: Math.min(concurrency.value, Math.max(1, pendingIndices.length)) }, () =>
        workerLoop(),
      )
      try {
        await Promise.all(workers)
      } catch (error) {
        stopped = true
        abortTaskXhrs(task.id)
        // 讓舊的分片工作結束，避免重試後寫回同一個任務。
        await Promise.allSettled(workers)
        throw error
      }

      if (task.status !== 'uploading') return

      // 3. 通知 Node 進入非同步背景複驗與整檔 SHA-256（202 Accepted）
      await ensureFreshToken(task)
      if (task.status !== 'uploading') return
      const completeRes = await fetch(`${task.nodeBaseUrl}/uploads/${task.uploadId}/complete`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${task.uploadToken}` },
      })
      if (!completeRes.ok && completeRes.status !== 202) {
        const errData = await completeRes.json().catch(() => ({}))
        throw new Error(errData.error || '送出完成校驗請求失敗')
      }

      if (task.status !== 'uploading') return
      task.status = 'verifying'
      task.verifyPercent = 0
      task.speedBps = 0
      task.etaSeconds = 0

      void pollVerificationStatus(task)
    } catch (err) {
      const currentStatus = task.status as TransferStatus
      if (currentStatus !== 'uploading') return
      if (!navigator.onLine) { networkChanged(); return }
      if (task.uploadId && (err instanceof TypeError || (err instanceof ChunkUploadError && err.status === 0))) {
        task.status = 'paused'
        task.speedBps = 0
        task.errorMessage = '暫時無法連線，稍後自動續傳'
        const retryAt = task.retryAt = Date.now() + 15000
        setTimeout(() => {
          if (task.status === 'paused' && task.retryAt === retryAt) resumeTask(task.id)
        }, 15000)
        return
      }
      abortTaskXhrs(task.id)
      task.status = 'failed'
      task.speedBps = 0
      task.etaSeconds = 0
      task.errorMessage = err instanceof Error ? err.message : '上傳失敗'
    } finally {
      activeTaskXhrs.delete(task.id)
      if (task.waiting && navigator.onLine) resumeTask(task.id)
      scheduleNextQueuedTasks()
    }
  }

  async function pollVerificationStatus(task: TransferTask) {
    for (let i = 0; i < 180; i++) {
      if (task.status !== 'verifying') return
      await new Promise((r) => setTimeout(r, 800))
      if (task.status !== 'verifying') return
      try {
        const res = await apiRequest<{ upload: { status: string; file_id?: string; error_message?: string } }>(
          `/api/v1/uploads/${task.uploadId}`,
        )
        if (res.upload.status === 'completed') {
          task.status = 'completed'
          void removePersistedUpload(task.record.fingerprint)
          task.verifyPercent = 100
          task.uploadedBytes = task.totalBytes
          if (res.upload.file_id) task.fileId = res.upload.file_id
          sendCompletionNotification(task.fileName)
          onAnyCompleted.value?.()
          return
        }
        if (res.upload.status === 'failed') {
          task.status = 'failed'
          task.errorMessage = res.upload.error_message || '背景完整性校驗失敗'
          return
        }
      } catch {
        // 繼續重試
      }
    }
  }

  function pauseTask(id: string) {
    const task = tasks.value.find((t) => t.id === id)
    if (task && (task.status === 'uploading' || task.status === 'queued')) {
      task.status = 'paused'
      task.speedBps = 0
      task.etaSeconds = 0
      abortTaskXhrs(task.id)
      scheduleNextQueuedTasks()
    }
  }

  function resumeTask(id: string) {
    const task = tasks.value.find((t) => t.id === id)
    if (task && (task.status === 'paused' || task.status === 'failed')) {
      if (!task.file) {
        const input = document.createElement('input')
        input.type = 'file'
        input.onchange = () => {
          const file = input.files?.[0]
          if (file) attachFile(task, file)
        }
        input.click()
        return
      }
      task.waiting = false
      task.retryAt = undefined
      task.status = 'queued'
      task.errorMessage = ''
      scheduleNextQueuedTasks()
    }
  }

  async function cancelTask(id: string) {
    const task = tasks.value.find((t) => t.id === id)
    if (!task) return
    task.status = 'cancelled'
    task.speedBps = 0
    task.etaSeconds = 0
    abortTaskXhrs(task.id)
    scheduleNextQueuedTasks()
    await removePersistedUpload(task.record.fingerprint)
    if (task.uploadId) {
      try {
        await apiRequest(`/api/v1/uploads/${task.uploadId}`, { method: 'DELETE' })
      } catch {
        // 忽略
      }
    }
  }

  function pauseAll() {
    tasks.value.forEach((t) => {
      if (t.status === 'uploading' || t.status === 'queued') pauseTask(t.id)
    })
  }

  function resumeAll() {
    tasks.value.forEach((t) => {
      if (t.file && (t.status === 'paused' || t.status === 'failed')) resumeTask(t.id)
    })
  }

  function retryAllFailed() {
    tasks.value.forEach((t) => {
      if (t.file && t.status === 'failed') resumeTask(t.id)
    })
  }

  function clearCompleted() {
    tasks.value = tasks.value.filter((t) => t.status !== 'completed' && t.status !== 'cancelled')
  }

  function removeTask(id: string) {
    const idx = tasks.value.findIndex((t) => t.id === id)
    if (idx < 0) return
    const t = tasks.value[idx]
    if (t.status === 'uploading' || t.status === 'verifying') return
    tasks.value.splice(idx, 1)
  }

  function moveTaskOrder(id: string, direction: 'up' | 'down' | 'top') {
    const idx = tasks.value.findIndex((t) => t.id === id)
    if (idx < 0) return
    let targetIdx = idx
    if (direction === 'top') targetIdx = 0
    else if (direction === 'up') targetIdx = Math.max(0, idx - 1)
    else if (direction === 'down') targetIdx = Math.min(tasks.value.length - 1, idx + 1)
    if (targetIdx === idx) return
    const [item] = tasks.value.splice(idx, 1)
    tasks.value.splice(targetIdx, 0, item)
  }

  function reorderTasks(fromIndex: number, toIndex: number) {
    if (
      fromIndex === toIndex ||
      fromIndex < 0 ||
      toIndex < 0 ||
      fromIndex >= tasks.value.length ||
      toIndex >= tasks.value.length
    ) {
      return
    }
    const [item] = tasks.value.splice(fromIndex, 1)
    tasks.value.splice(toIndex, 0, item)
  }

  return {
    tasks, preparingBatches, isPreparing, preparingFileCount, missingCount, networkChanged,
    beginPrepareBatch, updatePrepareBatch, endPrepareBatch,
    transferMode,
    canDisableChunking,
    concurrency,
    fileCap,speedCap,speedOptions,
    maxConcurrentFiles,
    uploadSpeedLimitMBps,
    notifyOnComplete,
    speedHistory,
    chunkSizeMB,
    activeCount,
    totalSpeedBps,
    failedCount,
    completedCount,
    queuedCount,
    overallPercent,
    overallEtaSeconds,
    onAnyCompleted,
    applyServerTransferConfig,
    setMaxConcurrentFiles,
    setUploadSpeedLimitMBps,
    setNotifyOnComplete,
    enqueueFiles,
    pauseTask,
    resumeTask,
    cancelTask,
    pauseAll,
    resumeAll,
    retryAllFailed,
    clearCompleted,
    removeTask,
    moveTaskOrder,
    reorderTasks,
  }
})
