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
const tempOut = path.join(__dirname, '.updateReconnect.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/updateReconnect.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  HEALTH_CHECK_PATH,
  buildHealthCheckUrl,
  isHealthPayloadReady,
  formatReconnectStatusText,
  shouldShowUpdateProgressPanel,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('buildHealthCheckUrl 應指向後端 /health 並附加防快取時間戳', () => {
  assert.equal(HEALTH_CHECK_PATH, '/health')
  assert.equal(buildHealthCheckUrl(1700000000000), '/health?_t=1700000000000')
})

test('isHealthPayloadReady 應僅在 status 為 ok 時回傳 true', () => {
  assert.equal(isHealthPayloadReady({ status: 'ok', service: 'mycloud' }), true)
  assert.equal(isHealthPayloadReady({ status: 'starting' }), false)
  assert.equal(isHealthPayloadReady(null), false)
  assert.equal(isHealthPayloadReady('ok'), false)
})

test('formatReconnectStatusText 應依重連階段回傳明確提示文案', () => {
  assert.equal(formatReconnectStatusText('idle', 0, '下載完成'), '下載完成')
  assert.equal(
    formatReconnectStatusText('waiting', 0, '重啟中'),
    '服務正在重啟，等待自動重新連線...',
  )
  assert.equal(
    formatReconnectStatusText('waiting', 3, '重啟中'),
    '服務正在重啟，等待自動重新連線（第 3 次探測）...',
  )
  assert.ok(formatReconnectStatusText('reconnected', 2, '重啟中').includes('已重新連線'))
})

test('shouldShowUpdateProgressPanel 應於刷新頁面後隱藏舊 log，但在進行中或本次操作時顯示', () => {
  // 刷新頁面後處於 idle 且有殘留歷史 log：應隱藏
  assert.equal(
    shouldShowUpdateProgressPanel({
      state: 'idle',
      isBusy: false,
      reconnectPhase: 'idle',
      hasLocalAction: false,
      logsCount: 3,
    }),
    false,
  )

  // 刷新頁面後若仍處於下載/套用/重啟中：應持續顯示
  assert.equal(
    shouldShowUpdateProgressPanel({
      state: 'downloading',
      isBusy: true,
      reconnectPhase: 'idle',
      hasLocalAction: false,
      logsCount: 1,
    }),
    true,
  )
  assert.equal(
    shouldShowUpdateProgressPanel({
      state: 'restarting',
      isBusy: false,
      reconnectPhase: 'waiting',
      hasLocalAction: false,
      logsCount: 2,
    }),
    true,
  )

  // 本次頁面主動觸發檢查完成後：應顯示本次日誌
  assert.equal(
    shouldShowUpdateProgressPanel({
      state: 'idle',
      isBusy: false,
      reconnectPhase: 'idle',
      hasLocalAction: true,
      logsCount: 1,
    }),
    true,
  )
})
