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
const tempOut = path.join(__dirname, '.quotaUnits.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/quotaUnits.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  BYTES_PER_MB,
  BYTES_PER_GB,
  BYTES_PER_TB,
  MAX_QUOTA_BYTES,
  splitBytesToQuota,
  combineQuotaToBytes,
  normalizeQuotaBreakdown,
  needsNormalization,
  validateQuotaBytes,
  formatQuotaDetail,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('splitBytesToQuota 正確拆解 TB / GB / MB 複合容量', () => {
  const bytes = 2 * BYTES_PER_TB + 150 * BYTES_PER_GB + 512 * BYTES_PER_MB
  assert.deepEqual(splitBytesToQuota(bytes), { tb: 2, gb: 150, mb: 512 })
})

test('splitBytesToQuota 處理 0、負數與小於 1 MB 的邊界值', () => {
  assert.deepEqual(splitBytesToQuota(0), { tb: 0, gb: 0, mb: 0 })
  assert.deepEqual(splitBytesToQuota(-1024), { tb: 0, gb: 0, mb: 0 })
  assert.deepEqual(splitBytesToQuota(Number.NaN), { tb: 0, gb: 0, mb: 0 })
  // 非零極小值保底 1 MB
  assert.deepEqual(splitBytesToQuota(512), { tb: 0, gb: 0, mb: 1 })
})

test('combineQuotaToBytes 正確累加並過濾非法數值', () => {
  assert.equal(
    combineQuotaToBytes({ tb: 1, gb: 2, mb: 512 }),
    1 * BYTES_PER_TB + 2 * BYTES_PER_GB + 512 * BYTES_PER_MB,
  )
  // 負數與 NaN 視為 0
  assert.equal(
    combineQuotaToBytes({ tb: -3, gb: Number.NaN, mb: 256 }),
    256 * BYTES_PER_MB,
  )
  // 超過 1024 MB 仍正確換算總 bytes
  assert.equal(
    combineQuotaToBytes({ tb: 0, gb: 0, mb: 1536 }),
    1 * BYTES_PER_GB + 512 * BYTES_PER_MB,
  )
})

test('normalizeQuotaBreakdown 與 needsNormalization 正確處理進位', () => {
  assert.equal(needsNormalization({ tb: 0, gb: 100, mb: 512 }), false)
  assert.equal(needsNormalization({ tb: 0, gb: 0, mb: 1536 }), true)
  assert.equal(needsNormalization({ tb: 0, gb: 2048, mb: 0 }), true)

  assert.deepEqual(normalizeQuotaBreakdown({ tb: 0, gb: 0, mb: 1536 }), {
    tb: 0,
    gb: 1,
    mb: 512,
  })
  assert.deepEqual(normalizeQuotaBreakdown({ tb: 1, gb: 1025, mb: 2048 }), {
    tb: 2,
    gb: 3,
    mb: 0,
  })
})

test('validateQuotaBytes 驗證下限、上限與低於已使用空間警示', () => {
  assert.equal(validateQuotaBytes(0).valid, false)
  assert.equal(validateQuotaBytes(BYTES_PER_MB - 1).valid, false)
  assert.equal(validateQuotaBytes(MAX_QUOTA_BYTES + BYTES_PER_MB).valid, false)

  const ok = validateQuotaBytes(100 * BYTES_PER_GB, { usedBytes: 10 * BYTES_PER_GB })
  assert.equal(ok.valid, true)
  assert.equal(ok.warning, undefined)

  const warn = validateQuotaBytes(5 * BYTES_PER_GB, { usedBytes: 10 * BYTES_PER_GB })
  assert.equal(warn.valid, true)
  assert.ok(warn.warning && warn.warning.length > 0)
})

test('formatQuotaDetail 輸出正確繁體中文明細格式', () => {
  assert.equal(formatQuotaDetail({ tb: 0, gb: 0, mb: 0 }), '0 MB')
  assert.equal(formatQuotaDetail({ tb: 0, gb: 100, mb: 0 }), '100 GB')
  assert.equal(formatQuotaDetail({ tb: 1, gb: 256, mb: 512 }), '1 TB 256 GB 512 MB')
  assert.equal(formatQuotaDetail({ tb: 0, gb: 0, mb: 1536 }), '1 GB 512 MB')
})
