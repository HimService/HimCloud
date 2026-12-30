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
const tempOut = path.join(__dirname, '.downloads.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/stores/downloads.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  external: ['vue', 'pinia'],
  alias: {
    '@': path.join(webRoot, 'src'),
  },
  outfile: tempOut,
})

const { createPinia, setActivePinia } = await import(
  pathToFileURL(path.join(webRoot, 'node_modules/pinia/dist/pinia.mjs')).href
)
const { computeArchivePercent, useDownloadStore } = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('computeArchivePercent 應正確計算位元組進度、空檔案項目進度與完成狀態', () => {
  assert.equal(
    computeArchivePercent({
      status: 'packing',
      total_entries: 10,
      processed_entries: 5,
      total_bytes: 1000,
      processed_bytes: 400,
    }),
    40,
  )

  // 未完成時上限鎖定 99%，避免尚未 close ZIP 前誤顯示 100%
  assert.equal(
    computeArchivePercent({
      status: 'packing',
      total_entries: 2,
      processed_entries: 2,
      total_bytes: 1000,
      processed_bytes: 1000,
    }),
    99,
  )

  assert.equal(
    computeArchivePercent({
      status: 'completed',
      total_entries: 2,
      processed_entries: 2,
      total_bytes: 1000,
      processed_bytes: 1000,
    }),
    100,
  )

  // 全為 0 位元組或空資料夾時，改以項目數推算進度
  assert.equal(
    computeArchivePercent({
      status: 'packing',
      total_entries: 4,
      processed_entries: 2,
      total_bytes: 0,
      processed_bytes: 0,
    }),
    50,
  )
})

test('useDownloadStore 應正確管理最小化、單筆移除與全部清除狀態', () => {
  setActivePinia(createPinia())
  const store = useDownloadStore()

  assert.equal(store.hasTasks, false)
  assert.equal(store.activeCount, 0)

  store.tasks.push({
    id: 't1',
    kind: 'archive',
    fileName: 'photos.zip',
    status: 'packing',
    totalEntries: 10,
    processedEntries: 3,
    totalBytes: 1024,
    processedBytes: 300,
    currentEntry: 'photos/001.jpg',
    percent: 29,
    downloadUrl: '/node/api/v1/archives/a1/download?token=x',
    statusUrl: '/node/api/v1/archives/a1/status?token=x',
    errorMessage: '',
    createdAt: Date.now(),
  })

  assert.equal(store.hasTasks, true)
  assert.equal(store.activeCount, 1)
  assert.match(store.headerSummary, /正在壓縮打包 1 個項目/)

  store.toggleMinimized()
  assert.equal(store.minimized, true)

  store.dismissTask('t1')
  assert.equal(store.hasTasks, false)
  assert.equal(store.activeCount, 0)
})
