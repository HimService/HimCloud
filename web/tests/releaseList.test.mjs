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
const tempOut = path.join(__dirname, '.releaseList.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/releaseList.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  INSTALLED_RELEASES_PAGE_SIZE,
  sortInstalledReleases,
  filterInstalledReleases,
  paginateItems,
  countPrunableReleases,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

function makeRelease(tag, minutesAgo, { isCurrent = false, isPrevious = false } = {}) {
  const ts = new Date(Date.UTC(2027, 0, 2, 1, 50 - minutesAgo, 0)).toISOString()
  return {
    tag_name: tag,
    installed_at: ts,
    is_current: isCurrent,
    is_previous: isPrevious,
    binary_path: `/updates/releases/${tag}/mycloud`,
    size_bytes: 1024 * 1024,
  }
}

test('sortInstalledReleases 應將使用中與上一版置頂，其餘依時間新到舊排序', () => {
  const items = [
    makeRelease('main-old', 40),
    makeRelease('main-prev', 30, { isPrevious: true }),
    makeRelease('main-mid', 10),
    makeRelease('main-curr', 20, { isCurrent: true }),
  ]
  const sorted = sortInstalledReleases(items)
  assert.deepEqual(
    sorted.map((r) => r.tag_name),
    ['main-curr', 'main-prev', 'main-mid', 'main-old'],
  )
})

test('filterInstalledReleases 應支援不分大小寫的關鍵字搜尋', () => {
  const items = [
    makeRelease('main-d4c6b5d', 1),
    makeRelease('main-fc733aa', 2),
    makeRelease('v2.1.0', 3),
  ]
  assert.equal(filterInstalledReleases(items, '').length, 3)
  assert.deepEqual(
    filterInstalledReleases(items, 'FC733').map((r) => r.tag_name),
    ['main-fc733aa'],
  )
  assert.deepEqual(filterInstalledReleases(items, 'not-exist'), [])
})

test('paginateItems 應正確分頁並在清單縮減時自動修正頁碼', () => {
  const items = Array.from({ length: 12 }, (_, i) => makeRelease(`main-${i + 1}`, i))
  const page1 = paginateItems(items, 1, INSTALLED_RELEASES_PAGE_SIZE)
  assert.equal(page1.totalPages, 3)
  assert.equal(page1.items.length, 5)
  assert.equal(page1.startIndex, 1)
  assert.equal(page1.endIndex, 5)

  // 請求超過最大頁數（例如刪除最後一頁後）應自動夾回最後一頁
  const clamped = paginateItems(items, 99, INSTALLED_RELEASES_PAGE_SIZE)
  assert.equal(clamped.page, 3)
  assert.equal(clamped.items.length, 2)
  assert.equal(clamped.startIndex, 11)
  assert.equal(clamped.endIndex, 12)

  // 空清單邊界條件
  const empty = paginateItems([], 2, 5)
  assert.equal(empty.page, 1)
  assert.equal(empty.totalPages, 1)
  assert.equal(empty.startIndex, 0)
  assert.equal(empty.endIndex, 0)
})

test('countPrunableReleases 應永遠保護使用中、上一版與最新 keepCount 筆', () => {
  const items = [
    makeRelease('main-1', 1, { isCurrent: true }),
    makeRelease('main-2', 2),
    makeRelease('main-3', 3),
    makeRelease('main-4', 4),
    makeRelease('main-5', 5),
    makeRelease('main-6', 6),
    makeRelease('main-7', 7, { isPrevious: true }),
    makeRelease('main-8', 8),
  ]
  // 最新 5 筆為 main-1..5，另外 main-7 為上一版受保護 -> 可清理為 main-6 與 main-8（共 2 筆）
  assert.equal(countPrunableReleases(items, 5), 2)
})
