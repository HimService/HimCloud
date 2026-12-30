import { MOBILE_CONFIG } from '@/config/constants'
import { nativeTransfer } from '@/platform/nativeTransfer'
import { computeBlobSha256, sha256Hex } from '@/utils/format'
import { ApiError, type FetchLike, type MyCloudApiClient } from './apiClient'

export interface ChunkUploadTransportParams {
  url: string
  token: string
  chunkSha256: string
  chunkBuffer: ArrayBuffer
  signal?: AbortSignal
}

export type ChunkUploaderFn = (params: ChunkUploadTransportParams) => Promise<{ status: number; body: string }>

export interface UploadOptions {
  driveId: string
  parentId?: string
  file: Blob
  fileName: string
  mimeType?: string
  chunkSizeBytes?: number
  conflictAction?: 'keep_both' | 'overwrite' | 'skip'
  signal?: AbortSignal
  fetchFn?: FetchLike
  chunkUploader?: ChunkUploaderFn
  onStageChange?: (stage: 'hashing' | 'uploading' | 'verifying') => void
  onProgress?: (uploadedBytes: number, totalBytes: number) => void
}

export interface UploadResult {
  fileId: string
  sha256: string
  instantHit: boolean
}

interface CreateUploadResponse {
  instant?: boolean
  file?: { id: string }
  upload?: {
    id: string
    chunk_size: number
    total_chunks: number
  }
  node_base_url?: string
  upload_token?: string
}

/**
 * MyCloud 行動端分片上傳服務（v2.0）：
 * 1. 先計算整檔 SHA-256 觸發同節點秒傳去重
 * 2. 原生 Android 環境自動透過 NativeTransferPlugin 以精確 byte[] 寫入，避免 CapacitorHttp 破壞 ArrayBuffer
 * 3. Web / PWA 環境透過標準 fetch 寫入並附加 X-Chunk-SHA256
 * 4. 上傳超過 3.5 分鐘自動續簽短效 Upload Token
 * 5. 完成後支援直接回傳與 202 Accepted 背景校驗輪詢
 */
export async function uploadFileChunked(
  client: MyCloudApiClient,
  options: UploadOptions,
): Promise<UploadResult> {
  const fetchFn: FetchLike = options.fetchFn ?? ((input, init) => fetch(input, init))
  const totalBytes = options.file.size
  const chunkSize = options.chunkSizeBytes || MOBILE_CONFIG.DEFAULT_CHUNK_SIZE_BYTES
  const conflictAction = options.conflictAction ?? 'keep_both'

  checkAborted(options.signal)
  options.onStageChange?.('hashing')
  const fileHash = await computeBlobSha256(options.file)
  checkAborted(options.signal)

  const createResp = await client.requestJson<CreateUploadResponse>('POST', '/api/v1/uploads', {
    drive_id: options.driveId,
    parent_id: options.parentId ?? '',
    file_name: options.fileName,
    mime_type: options.mimeType || options.file.type || 'application/octet-stream',
    total_bytes: totalBytes,
    chunk_size: chunkSize,
    conflict_action: conflictAction,
    sha256: fileHash,
  })

  if (createResp.instant && createResp.file?.id) {
    options.onProgress?.(totalBytes, totalBytes)
    return {
      fileId: createResp.file.id,
      sha256: fileHash,
      instantHit: true,
    }
  }

  const uploadMeta = createResp.upload
  if (!uploadMeta?.id || !createResp.upload_token) {
    throw new ApiError(500, '伺服器未回傳有效的分片上傳工作階段')
  }

  const nodeBase = client.resolveUrl(createResp.node_base_url ?? '/node/api/v1').replace(/\/+$/, '')
  const effChunkSize = uploadMeta.chunk_size > 0 ? uploadMeta.chunk_size : chunkSize
  const totalChunks = totalBytes === 0 ? 1 : Math.max(uploadMeta.total_chunks || Math.ceil(totalBytes / effChunkSize), 1)

  const sendChunk: ChunkUploaderFn =
    options.chunkUploader ??
    (nativeTransfer.isAvailable()
      ? async ({ url, token, chunkSha256, chunkBuffer }) =>
          nativeTransfer.uploadChunk(url, token, chunkSha256, chunkBuffer)
      : async ({ url, token, chunkSha256, chunkBuffer, signal }) => {
          const res = await fetchFn(url, {
            method: 'PUT',
            headers: {
              Authorization: `Bearer ${token}`,
              'Content-Type': 'application/octet-stream',
              'X-Chunk-SHA256': chunkSha256,
            },
            body: chunkBuffer,
            signal,
          })
          return { status: res.status, body: await res.text() }
        })

  let token = createResp.upload_token
  let tokenIssuedAt = Date.now()
  let uploadedBytes = 0

  options.onStageChange?.('uploading')

  for (let idx = 0; idx < totalChunks; idx++) {
    checkAborted(options.signal)

    if (Date.now() - tokenIssuedAt > MOBILE_CONFIG.UPLOAD_TOKEN_REFRESH_MS) {
      const refreshed = await client.requestJson<{ upload_token?: string }>(
        'POST',
        `/api/v1/uploads/${encodeURIComponent(uploadMeta.id)}/refresh-token`,
        {},
      )
      if (refreshed.upload_token) {
        token = refreshed.upload_token
        tokenIssuedAt = Date.now()
      }
    }

    const start = idx * effChunkSize
    const end = Math.min(start + effChunkSize, totalBytes)
    const slice = options.file.slice(start, end)
    const chunkBuf = await slice.arrayBuffer()
    const chunkHash = await sha256Hex(chunkBuf)

    const chunkUrl = `${nodeBase}/uploads/${encodeURIComponent(uploadMeta.id)}/chunks/${idx}`
    const chunkResp = await sendChunk({
      url: chunkUrl,
      token,
      chunkSha256: chunkHash,
      chunkBuffer: chunkBuf,
      signal: options.signal,
    })

    if (chunkResp.status < 200 || chunkResp.status >= 300) {
      throw new ApiError(
        chunkResp.status,
        extractJsonError(chunkResp.body) || `分片 #${idx + 1} 上傳失敗（HTTP ${chunkResp.status}）`,
      )
    }

    uploadedBytes += chunkBuf.byteLength
    options.onProgress?.(uploadedBytes, totalBytes)
  }

  checkAborted(options.signal)
  options.onStageChange?.('verifying')

  const completeUrl = `${nodeBase}/uploads/${encodeURIComponent(uploadMeta.id)}/complete`
  const completeRes = await fetchFn(completeUrl, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
    },
    body: JSON.stringify({ expected_sha256: fileHash }),
    signal: options.signal,
  })

  const completeText = await completeRes.text()
  if (!completeRes.ok) {
    throw new ApiError(
      completeRes.status,
      extractJsonError(completeText) || `分片合併與完整性驗證失敗（HTTP ${completeRes.status}）`,
    )
  }

  let completeBody: { status?: string; file_id?: string; file?: { id?: string } } = {}
  if (completeText) {
    try {
      completeBody = JSON.parse(completeText) as typeof completeBody
    } catch {
      completeBody = {}
    }
  }

  if (completeBody.file?.id || completeBody.file_id) {
    return {
      fileId: completeBody.file?.id ?? completeBody.file_id ?? '',
      sha256: fileHash,
      instantHit: false,
    }
  }

  const finalFileId = await pollUploadCompletion(client, uploadMeta.id, options.signal)
  return {
    fileId: finalFileId,
    sha256: fileHash,
    instantHit: false,
  }
}

async function pollUploadCompletion(
  client: MyCloudApiClient,
  uploadId: string,
  signal?: AbortSignal,
): Promise<string> {
  for (let attempt = 0; attempt < MOBILE_CONFIG.UPLOAD_POLL_MAX_ATTEMPTS; attempt++) {
    checkAborted(signal)
    const statusResp = await client.requestJson<{
      upload?: { status?: string; file_id?: string; error_message?: string }
    }>('GET', `/api/v1/uploads/${encodeURIComponent(uploadId)}`)

    const status = statusResp.upload?.status
    if (status === 'completed') {
      return statusResp.upload?.file_id ?? ''
    }
    if (status === 'failed' || status === 'canceled' || status === 'cancelled' || status === 'expired') {
      throw new ApiError(500, statusResp.upload?.error_message || `上傳任務狀態異常：${status}`)
    }
    await delay(MOBILE_CONFIG.UPLOAD_POLL_INTERVAL_MS, signal)
  }
  throw new ApiError(504, '等待伺服器背景校驗逾時，請稍後於檔案列表確認')
}

function extractJsonError(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''
  try {
    const parsed = JSON.parse(trimmed) as { error?: string; message?: string }
    return parsed.error || parsed.message || trimmed
  } catch {
    return trimmed
  }
}

function checkAborted(signal?: AbortSignal): void {
  if (signal?.aborted) {
    throw new DOMException('使用者已取消上傳', 'AbortError')
  }
}

function delay(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(resolve, ms)
    signal?.addEventListener(
      'abort',
      () => {
        clearTimeout(timer)
        reject(new DOMException('使用者已取消上傳', 'AbortError'))
      },
      { once: true },
    )
  })
}
