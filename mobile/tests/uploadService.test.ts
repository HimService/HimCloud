import { describe, expect, it } from 'vitest'
import { arrayBufferToBase64 } from '@/platform/nativeTransfer'
import { MyCloudApiClient } from '@/services/apiClient'
import { uploadFileChunked } from '@/services/uploadService'

describe('MyCloudApiClient resolveUrl 與原生 Base64 工具', () => {
  it('當遠端伺服器回傳 localhost/127.0.0.1 時應自動改寫為實際連線主機', () => {
    const client = new MyCloudApiClient({ baseUrl: 'http://192.168.1.50:8080', apiKey: 'mc_test' })
    expect(client.resolveUrl('http://localhost:8080/node/api/v1/files/1/content?token=abc')).toBe(
      'http://192.168.1.50:8080/node/api/v1/files/1/content?token=abc',
    )
    expect(client.resolveUrl('/node/api/v1')).toBe('http://192.168.1.50:8080/node/api/v1')
  })

  it('arrayBufferToBase64 應無損編碼二進位分片', () => {
    const bytes = new TextEncoder().encode('MyCloud-v2-Binary!')
    expect(arrayBufferToBase64(bytes.buffer)).toBe(btoa('MyCloud-v2-Binary!'))
  })
})

describe('uploadFileChunked 分片上傳服務', () => {
  it('命中同節點 SHA-256 秒傳時應立即完成且不發送分片', async () => {
    const calls: string[] = []
    const mockFetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${String(input)}`)
      return new Response(
        JSON.stringify({
          instant: true,
          file: { id: 'file-instant-1' },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }

    const client = new MyCloudApiClient({
      baseUrl: 'https://cloud.example.com',
      apiKey: 'mc_test',
      fetchFn: mockFetch,
    })

    const blob = new Blob(['instant-payload'], { type: 'text/plain' })
    const result = await uploadFileChunked(client, {
      driveId: 'drv-1',
      file: blob,
      fileName: 'note.txt',
      fetchFn: mockFetch,
    })

    expect(result.instantHit).toBe(true)
    expect(result.fileId).toBe('file-instant-1')
    expect(calls).toHaveLength(1)
  })

  it('應正確切分多個分片、附加 X-Chunk-SHA256 並等待 202 非同步校驗完成', async () => {
    const chunkHeaders: string[] = []
    let pollCount = 0

    const mockFetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url.endsWith('/api/v1/uploads')) {
        return new Response(
          JSON.stringify({
            instant: false,
            upload: { id: 'up-1', chunk_size: 4, total_chunks: 3 },
            node_base_url: '/node/api/v1',
            upload_token: 'tok-123',
          }),
          { status: 201 },
        )
      }
      if (url.includes('/chunks/')) {
        const headers = init?.headers as Record<string, string>
        chunkHeaders.push(headers['X-Chunk-SHA256'] ?? '')
        return new Response(JSON.stringify({ ok: true }), { status: 200 })
      }
      if (url.endsWith('/complete')) {
        return new Response(JSON.stringify({ status: 'verifying' }), { status: 202 })
      }
      if (url.endsWith('/api/v1/uploads/up-1')) {
        pollCount++
        return new Response(
          JSON.stringify({
            upload: { status: 'completed', file_id: 'file-final-99' },
          }),
          { status: 200 },
        )
      }
      return new Response('not found', { status: 404 })
    }

    const client = new MyCloudApiClient({
      baseUrl: 'https://cloud.example.com',
      apiKey: 'mc_test',
      fetchFn: mockFetch,
    })

    const blob = new Blob(['abcdefghij'], { type: 'text/plain' }) // 10 bytes -> 3 chunks (4, 4, 2)
    const progressLog: number[] = []

    const result = await uploadFileChunked(client, {
      driveId: 'drv-1',
      file: blob,
      fileName: 'multi.txt',
      chunkSizeBytes: 4,
      fetchFn: mockFetch,
      onProgress: (done) => progressLog.push(done),
    })

    expect(result.instantHit).toBe(false)
    expect(result.fileId).toBe('file-final-99')
    expect(chunkHeaders).toHaveLength(3)
    expect(chunkHeaders.every((h) => h.length === 64)).toBe(true)
    expect(progressLog).toEqual([4, 8, 10])
    expect(pollCount).toBe(1)
  })
})
