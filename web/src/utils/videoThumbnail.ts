/**
 * 影片縮圖前端擷取模組
 * 當儲存節點未啟用 FFmpeg 影片縮圖外掛時，透過離屏 <video> + <canvas>
 * 以 HTTP Range 僅讀取必要片段擷取影片預覽圖，並內建並發控制與 LRU 記憶體快取。
 */

const MAX_CONCURRENT_CAPTURES = 2
const MAX_CACHE_ENTRIES = 120
const THUMBNAIL_MAX_WIDTH = 360
const THUMBNAIL_JPEG_QUALITY = 0.78
const CAPTURE_TIMEOUT_MS = 10_000
const SEEK_RATIO = 0.1
const MAX_SEEK_SECONDS = 1.0
const MIN_SEEK_SECONDS = 0.1
const SHORT_VIDEO_THRESHOLD_SEC = 0.3

const IMAGE_THUMB_EXT_RE = /\.(png|jpe?g|gif)$/i
const VIDEO_EXT_RE = /\.(mp4|m4v|webm|mov|ogv|mkv|avi)$/i

const thumbnailCache = new Map<string, string>()
const pendingCaptures = new Map<string, Promise<string>>()
const waitQueue: Array<() => void> = []
let activeCaptureCount = 0

/** 判斷檔案是否支援後端圖片縮圖。 */
export function isImageThumbFile(name: string, mimeType?: string): boolean {
  if (IMAGE_THUMB_EXT_RE.test(name)) return true
  const mime = (mimeType || '').toLowerCase()
  return mime === 'image/png' || mime === 'image/jpeg' || mime === 'image/gif'
}

/** 判斷檔案是否為影片檔案。 */
export function isVideoFile(name: string, mimeType?: string): boolean {
  if (VIDEO_EXT_RE.test(name)) return true
  return (mimeType || '').toLowerCase().startsWith('video/')
}

/**
 * 依據影片總長度計算建議擷取秒數：
 * 避開片頭第 0 秒常見的全黑畫面，同時避免極短影片 seek 超過片長而失敗。
 */
export function computeSeekTime(duration: number): number {
  if (!Number.isFinite(duration) || duration <= SHORT_VIDEO_THRESHOLD_SEC) {
    return 0
  }
  return Math.min(MAX_SEEK_SECONDS, Math.max(MIN_SEEK_SECONDS, duration * SEEK_RATIO))
}

/** 計算等比例縮放後的縮圖尺寸，確保寬高至少為 1px。 */
export function computeScaledSize(
  videoWidth: number,
  videoHeight: number,
  maxWidth = THUMBNAIL_MAX_WIDTH,
): { width: number; height: number } {
  if (videoWidth <= 0 || videoHeight <= 0) {
    return { width: 0, height: 0 }
  }
  const targetMax = maxWidth > 0 ? maxWidth : THUMBNAIL_MAX_WIDTH
  if (videoWidth <= targetMax) {
    return { width: Math.round(videoWidth), height: Math.round(videoHeight) }
  }
  const scale = targetMax / videoWidth
  return {
    width: targetMax,
    height: Math.max(1, Math.round(videoHeight * scale)),
  }
}

/** 讀取記憶體快取中的影片縮圖（命中時更新 LRU 順序）。 */
export function getCachedVideoThumbnail(cacheKey: string): string | undefined {
  const cached = thumbnailCache.get(cacheKey)
  if (!cached) return undefined
  thumbnailCache.delete(cacheKey)
  thumbnailCache.set(cacheKey, cached)
  return cached
}

function setCachedVideoThumbnail(cacheKey: string, dataUrl: string): void {
  if (!dataUrl) return
  if (thumbnailCache.has(cacheKey)) {
    thumbnailCache.delete(cacheKey)
  } else if (thumbnailCache.size >= MAX_CACHE_ENTRIES) {
    const oldestKey = thumbnailCache.keys().next().value
    if (oldestKey !== undefined) {
      thumbnailCache.delete(oldestKey)
    }
  }
  thumbnailCache.set(cacheKey, dataUrl)
}

/** 清空影片縮圖記憶體快取（主要供測試或登出清理使用）。 */
export function clearVideoThumbnailCache(): void {
  thumbnailCache.clear()
}

function acquireSlot(signal?: AbortSignal): Promise<boolean> {
  if (signal?.aborted) return Promise.resolve(false)
  if (activeCaptureCount < MAX_CONCURRENT_CAPTURES) {
    activeCaptureCount += 1
    return Promise.resolve(true)
  }
  return new Promise<boolean>((resolve) => {
    const grant = () => {
      signal?.removeEventListener('abort', onAbort)
      if (signal?.aborted) {
        resolve(false)
        releaseSlot()
        return
      }
      resolve(true)
    }
    const onAbort = () => {
      const idx = waitQueue.indexOf(grant)
      if (idx >= 0) waitQueue.splice(idx, 1)
      resolve(false)
    }
    signal?.addEventListener('abort', onAbort, { once: true })
    waitQueue.push(grant)
  })
}

function releaseSlot(): void {
  const next = waitQueue.shift()
  if (next) {
    next()
    return
  }
  activeCaptureCount = Math.max(0, activeCaptureCount - 1)
}

/**
 * 透過離屏 <video> 元素擷取單一影格並轉成 JPEG Data URL。
 * 支援並發限制、去重、逾時保護與元件卸載時自動中止。
 */
export function captureVideoThumbnail(
  videoUrl: string,
  cacheKey: string,
  signal?: AbortSignal,
): Promise<string> {
  if (!videoUrl || typeof document === 'undefined') {
    return Promise.resolve('')
  }
  const cached = getCachedVideoThumbnail(cacheKey)
  if (cached) {
    return Promise.resolve(cached)
  }
  const existing = pendingCaptures.get(cacheKey)
  if (existing) {
    return existing
  }

  const task = (async () => {
    const granted = await acquireSlot(signal)
    if (!granted) return ''
    try {
      const dataUrl = await extractFrameFromVideo(videoUrl, signal)
      if (dataUrl) {
        setCachedVideoThumbnail(cacheKey, dataUrl)
      }
      return dataUrl
    } finally {
      releaseSlot()
    }
  })()

  pendingCaptures.set(cacheKey, task)
  void task.finally(() => {
    if (pendingCaptures.get(cacheKey) === task) {
      pendingCaptures.delete(cacheKey)
    }
  })
  return task
}

function extractFrameFromVideo(videoUrl: string, signal?: AbortSignal): Promise<string> {
  return new Promise<string>((resolve) => {
    if (signal?.aborted) {
      resolve('')
      return
    }

    const video = document.createElement('video')
    video.muted = true
    video.playsInline = true
    video.preload = 'metadata'
    // 設定 anonymous 以搭配 Node 的 CORS 標頭，避免跨網域節點造成 Canvas 被污染無法輸出
    video.crossOrigin = 'anonymous'

    let settled = false
    let waitingForSeek = false
    const finish = (result: string) => {
      if (settled) return
      settled = true
      window.clearTimeout(timerId)
      signal?.removeEventListener('abort', onAbort)
      video.removeEventListener('loadedmetadata', onLoadedMetadata)
      video.removeEventListener('loadeddata', onLoadedData)
      video.removeEventListener('seeked', onSeeked)
      video.removeEventListener('error', onError)
      // 立即清空來源並呼叫 load() 釋放瀏覽器網路串流與解碼緩衝
      video.pause()
      video.removeAttribute('src')
      video.load()
      resolve(result)
    }

    const drawFrame = () => {
      const { width, height } = computeScaledSize(video.videoWidth, video.videoHeight)
      if (width <= 0 || height <= 0) {
        finish('')
        return
      }
      try {
        const canvas = document.createElement('canvas')
        canvas.width = width
        canvas.height = height
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          finish('')
          return
        }
        ctx.drawImage(video, 0, 0, width, height)
        finish(canvas.toDataURL('image/jpeg', THUMBNAIL_JPEG_QUALITY))
      } catch {
        // 跨網域權限不足或繪製異常時靜默降級回圖示
        finish('')
      }
    }

    const onLoadedMetadata = () => {
      const targetTime = computeSeekTime(video.duration)
      if (targetTime > 0) {
        try {
          waitingForSeek = true
          video.currentTime = targetTime
          return
        } catch {
          waitingForSeek = false
          // 若瀏覽器尚未允許 seek，改等 loadeddata 取首幀
        }
      }
      if (video.readyState >= HTMLMediaElement.HAVE_CURRENT_DATA) {
        drawFrame()
      }
    }

    const onLoadedData = () => {
      // 若已要求跳轉至指定秒數，避免被第 0 秒的 loadeddata 搶先截圖
      if (waitingForSeek) return
      drawFrame()
    }

    const onSeeked = () => {
      drawFrame()
    }

    const onError = () => finish('')
    const onAbort = () => finish('')

    const timerId = window.setTimeout(() => finish(''), CAPTURE_TIMEOUT_MS)
    signal?.addEventListener('abort', onAbort, { once: true })
    video.addEventListener('loadedmetadata', onLoadedMetadata, { once: true })
    video.addEventListener('loadeddata', onLoadedData, { once: true })
    video.addEventListener('seeked', onSeeked, { once: true })
    video.addEventListener('error', onError, { once: true })

    video.src = videoUrl
  })
}
