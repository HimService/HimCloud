import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { unlinkSync } from 'node:fs'
import { createRequire } from 'node:module'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const require = createRequire(import.meta.url)

const esbuild = require(path.join(webRoot, 'node_modules/esbuild'))
const tempOut = path.join(__dirname, '.resumableDownload.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/resumableDownload.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  downloadWithRangeResume,
  isRetryableHttpStatus,
  parseContentRange,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('parseContentRange 應正確解析標準與未知總長度之 Content-Range', () => {
  assert.deepEqual(parseContentRange('bytes 0-1023/4096'), { start: 0, end: 1023, total: 4096 })
  assert.deepEqual(parseContentRange('bytes 100-199/*'), { start: 100, end: 199, total: -1 })
  assert.equal(parseContentRange('invalid'), null)
})

test('isRetryableHttpStatus 應辨識 Cloudflare 520/524 等暫時性錯誤碼', () => {
  assert.equal(isRetryableHttpStatus(524), true)
  assert.equal(isRetryableHttpStatus(520), true)
  assert.equal(isRetryableHttpStatus(502), true)
  assert.equal(isRetryableHttpStatus(404), false)
})

test('downloadWithRangeResume 應於 Cloudflare 524 與 401 票券過期時自動續簽並完成分段續傳', async () => {
  const payload = new Uint8Array(600 * 1024)
  for (let i = 0; i < payload.length; i++) {
    payload[i] = i % 251
  }

  let calls = 0
  let ticketVer = 1

  const mockFetch = async (input, init) => {
    calls++
    const url = String(input)
    if (calls === 2) {
      return new Response('CF Timeout', { status: 524 })
    }
    if (calls === 3 && url.includes('tok=1')) {
      return new Response('Expired', { status: 401 })
    }
    const range = init?.headers?.Range || ''
    const match = /bytes=(\d+)-(\d+)/.exec(range)
    const start = match ? Number(match[1]) : 0
    const end = Math.min(payload.length - 1, match ? Number(match[2]) : payload.length - 1)
    const slice = payload.slice(start, end + 1)
    return new Response(slice, {
      status: 206,
      headers: {
        'Content-Range': `bytes ${start}-${end}/${payload.length}`,
        'Content-Length': String(slice.byteLength),
      },
    })
  }

  const result = await downloadWithRangeResume({
    fileName: 'sample.bin',
    initialTicket: { url: 'https://node.example.com/file?tok=1', totalBytes: payload.length },
    refreshTicket: async () => {
      ticketVer++
      return { url: `https://node.example.com/file?tok=${ticketVer}`, totalBytes: payload.length }
    },
    segmentSize: 256 * 1024,
    fetchImpl: mockFetch,
    sleepImpl: async () => undefined,
  })

  assert.equal(result.totalBytes, payload.length)
  assert.equal(result.ticketRenewals, 1)
  assert.equal(result.retries, 2)
  assert.ok(result.blob)
  const downloaded = new Uint8Array(await result.blob.arrayBuffer())
  assert.equal(downloaded.length, payload.length)
  assert.equal(downloaded[0], payload[0])
  assert.equal(downloaded[payload.length - 1], payload[payload.length - 1])
})
