/**
 * Cloudflare 免費隧道友善之瀏覽器端自動 HTTP Range 分段續傳下載引擎。
 * - 預設以 8 MiB 分段拉取，避開 CF 免費方案 100 MiB / 100 秒限制。
 * - 遭遇網路中斷、5xx（含 CF 520/522/524）自動指數退避重試。
 * - 遭遇 401/403（短效 Signed URL 過期）自動呼叫 refreshTicket 續簽後從原斷點續傳。
 * - 優先使用 File System Access API（showSaveFilePicker）直接寫入磁碟（零整檔記憶體佔用），
 *   不支援時於安全門檻內以 Blob 組合下載。
 */

export const DEFAULT_RANGE_SEGMENT_BYTES = 8 * 1024 * 1024 // 8 MiB
export const MAX_BLOB_FALLBACK_BYTES = 256 * 1024 * 1024 // 256 MiB
export const DEFAULT_MAX_RETRIES_PER_SEGMENT = 5
export const DEFAULT_BASE_RETRY_DELAY_MS = 1000
export const DEFAULT_MAX_RETRY_DELAY_MS = 12000

export interface ResumableDownloadTicket {
  url: string
  totalBytes?: number
}

export interface ResumableDownloadProgress {
  downloadedBytes: number
  totalBytes: number
  percent: number
  retries: number
  ticketRenewals: number
}

export interface ResumableDownloadOptions {
  fileName: string
  initialTicket: ResumableDownloadTicket
  refreshTicket: () => Promise<ResumableDownloadTicket>
  segmentSize?: number
  maxRetries?: number
  baseRetryDelayMs?: number
  maxRetryDelayMs?: number
  signal?: AbortSignal
  onProgress?: (progress: ResumableDownloadProgress) => void
  fetchImpl?: typeof fetch
  sleepImpl?: (ms: number, signal?: AbortSignal) => Promise<void>
  /** 若外部已先取得 FileSystemWritableFileStream，可直接注入以零記憶體寫入磁碟。 */
  writableStream?: {
    write: (data: Uint8Array) => Promise<void>
    close: () => Promise<void>
    abort?: () => Promise<void>
  }
}

export interface ResumableDownloadResult {
  totalBytes: number
  retries: number
  ticketRenewals: number
  blob?: Blob
}

export function isRetryableHttpStatus(status: number): boolean {
  return (
    status === 408 ||
    status === 429 ||
    status === 500 ||
    status === 502 ||
    status === 503 ||
    status === 504 ||
    (status >= 520 && status <= 526)
  )
}

export function parseContentRange(header: string | null): { start: number; end: number; total: number } | null {
  if (!header) return null
  const match = /^bytes\s+(\d+)-(\d+)\/(\d+|\*)$/i.exec(header.trim())
  if (!match) return null
  const start = Number(match[1])
  const end = Number(match[2])
  const total = match[3] === '*' ? -1 : Number(match[3])
  if (!Number.isFinite(start) || !Number.isFinite(end) || start > end) return null
  return { start, end, total }
}

function defaultSleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('下載已取消', 'AbortError'))
      return
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    const onAbort = () => {
      clearTimeout(timer)
      reject(new DOMException('下載已取消', 'AbortError'))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

function computeBackoff(baseMs: number, maxMs: number, attempt: number): number {
  if (attempt <= 1) return baseMs
  return Math.min(maxMs, baseMs * Math.pow(2, attempt - 1))
}

/**
 * 嘗試在支援的桌面瀏覽器開啟原生另存新檔選擇器，讓大檔直接串流落盤而不吃瀏覽器記憶體。
 */
export async function tryOpenDiskWritableStream(fileName: string): Promise<{
  write: (data: Uint8Array) => Promise<void>
  close: () => Promise<void>
  abort: () => Promise<void>
} | null> {
  const picker = (window as unknown as {
    showSaveFilePicker?: (opts: { suggestedName: string }) => Promise<{
      createWritable: () => Promise<{
        write: (data: Uint8Array) => Promise<void>
        close: () => Promise<void>
        abort: () => Promise<void>
      }>
    }>
  }).showSaveFilePicker
  if (typeof picker !== 'function') {
    return null
  }
  const handle = await picker({ suggestedName: fileName })
  return handle.createWritable()
}

export async function downloadWithRangeResume(
  options: ResumableDownloadOptions,
): Promise<ResumableDownloadResult> {
  const fetchFn = options.fetchImpl ?? fetch
  const sleepFn = options.sleepImpl ?? defaultSleep
  const segmentSize = Math.max(256 * 1024, options.segmentSize ?? DEFAULT_RANGE_SEGMENT_BYTES)
  const maxRetries = Math.max(1, options.maxRetries ?? DEFAULT_MAX_RETRIES_PER_SEGMENT)
  const baseDelay = options.baseRetryDelayMs ?? DEFAULT_BASE_RETRY_DELAY_MS
  const maxDelay = options.maxRetryDelayMs ?? DEFAULT_MAX_RETRY_DELAY_MS

  let ticket = options.initialTicket
  let totalBytes = ticket.totalBytes && ticket.totalBytes > 0 ? ticket.totalBytes : -1
  let offset = 0
  let totalRetries = 0
  let ticketRenewals = 0
  let consecutiveErrors = 0

  const chunks: Uint8Array[] = []
  const writer = options.writableStream

  const emitProgress = () => {
    const pct = totalBytes > 0 ? Math.min(99, Math.floor((offset / totalBytes) * 100)) : 0
    options.onProgress?.({
      downloadedBytes: offset,
      totalBytes: totalBytes > 0 ? totalBytes : offset,
      percent: pct,
      retries: totalRetries,
      ticketRenewals,
    })
  }

  try {
    while (totalBytes < 0 || offset < totalBytes) {
      if (options.signal?.aborted) {
        throw new DOMException('下載已取消', 'AbortError')
      }

      const end = totalBytes > 0 ? Math.min(totalBytes - 1, offset + segmentSize - 1) : offset + segmentSize - 1

      let resp: Response
      try {
        resp = await fetchFn(ticket.url, {
          method: 'GET',
          headers: { Range: `bytes=${offset}-${end}` },
          signal: options.signal,
        })
      } catch (err) {
        if (options.signal?.aborted || (err instanceof DOMException && err.name === 'AbortError')) {
          throw err
        }
        consecutiveErrors++
        totalRetries++
        emitProgress()
        if (consecutiveErrors > maxRetries) {
          throw new Error(`分段下載網路連續中斷（已重試 ${maxRetries} 次）`)
        }
        if (consecutiveErrors >= 2) {
          ticket = await options.refreshTicket()
          ticketRenewals++
        }
        await sleepFn(computeBackoff(baseDelay, maxDelay, consecutiveErrors), options.signal)
        continue
      }

      if (resp.status === 401 || resp.status === 403) {
        consecutiveErrors++
        totalRetries++
        emitProgress()
        if (consecutiveErrors > maxRetries) {
          throw new Error(`下載憑證續簽後仍遭拒絕 (HTTP ${resp.status})`)
        }
        ticket = await options.refreshTicket()
        ticketRenewals++
        await sleepFn(computeBackoff(baseDelay, maxDelay, consecutiveErrors), options.signal)
        continue
      }

      if (isRetryableHttpStatus(resp.status)) {
        consecutiveErrors++
        totalRetries++
        emitProgress()
        if (consecutiveErrors > maxRetries) {
          throw new Error(`下載分段連續收到伺服器暫時性錯誤 (HTTP ${resp.status})`)
        }
        await sleepFn(computeBackoff(baseDelay, maxDelay, consecutiveErrors), options.signal)
        continue
      }

      if (resp.status !== 206 && resp.status !== 200) {
        throw new Error(`下載失敗 (HTTP ${resp.status})`)
      }

      const isFullFallback = resp.status === 200
      if (resp.status === 206) {
        const cr = parseContentRange(resp.headers.get('Content-Range'))
        if (cr) {
          if (cr.start !== offset) {
            throw new Error(`伺服器回傳的 Range 起點 (${cr.start}) 與預期 (${offset}) 不符`)
          }
          if (cr.total > 0) {
            totalBytes = cr.total
          }
        }
      } else {
        const cl = Number(resp.headers.get('Content-Length') || '0')
        if (cl > 0) totalBytes = cl
      }

      // 讀取分段內容（若串流中途遭 Cloudflare 切斷，自動保留已收到的資料並從斷點續傳）
      let segmentReceived = 0
      try {
        if (resp.body && typeof resp.body.getReader === 'function') {
          const reader = resp.body.getReader()
          while (true) {
            const { done, value } = await reader.read()
            if (done) break
            if (value && value.byteLength > 0) {
              if (writer) {
                await writer.write(value)
              } else {
                chunks.push(value)
              }
              offset += value.byteLength
              segmentReceived += value.byteLength
              emitProgress()
            }
          }
        } else {
          const buf = new Uint8Array(await resp.arrayBuffer())
          if (buf.byteLength > 0) {
            if (writer) {
              await writer.write(buf)
            } else {
              chunks.push(buf)
            }
            offset += buf.byteLength
            segmentReceived += buf.byteLength
            emitProgress()
          }
        }
      } catch (streamErr) {
        if (options.signal?.aborted || (streamErr instanceof DOMException && streamErr.name === 'AbortError')) {
          throw streamErr
        }
        consecutiveErrors = segmentReceived > 0 ? 1 : consecutiveErrors + 1
        totalRetries++
        emitProgress()
        if (consecutiveErrors > maxRetries) {
          throw new Error(`下載串流中途斷線且重試超過上限`)
        }
        await sleepFn(computeBackoff(baseDelay, maxDelay, consecutiveErrors), options.signal)
        continue
      }

      consecutiveErrors = 0
      if (isFullFallback || segmentReceived === 0) {
        if (totalBytes < 0) totalBytes = offset
        break
      }
      if (totalBytes < 0 && segmentReceived < segmentSize) {
        totalBytes = offset
        break
      }
    }

    if (writer) {
      await writer.close()
    }

    const finalBytes = totalBytes > 0 ? totalBytes : offset
    options.onProgress?.({
      downloadedBytes: finalBytes,
      totalBytes: finalBytes,
      percent: 100,
      retries: totalRetries,
      ticketRenewals,
    })

    const blob = writer ? undefined : new Blob(chunks as BlobPart[])
    return {
      totalBytes: finalBytes,
      retries: totalRetries,
      ticketRenewals,
      blob,
    }
  } catch (err) {
    if (writer?.abort) {
      await writer.abort().catch(() => undefined)
    }
    throw err
  }
}
