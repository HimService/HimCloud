import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { unlinkSync } from 'node:fs'
import { createRequire } from 'node:module'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const require = createRequire(import.meta.url)

// 透過 Vite 隨附的 esbuild 即時編譯 confirm.ts，讓 Node 原生測試器直接驗證真實原始碼
const esbuild = require(path.join(webRoot, 'node_modules/esbuild'))
const tempOut = path.join(__dirname, '.confirm.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/stores/confirm.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  external: ['vue', 'pinia'],
  outfile: tempOut,
})

const { createPinia, setActivePinia } = await import(pathToFileURL(path.join(webRoot, 'node_modules/pinia/dist/pinia.mjs')).href)
const { normalizeConfirmOptions, useConfirmStore } = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('normalizeConfirmOptions 應正確補齊預設風險文案與關鍵字防呆行為', () => {
  const dangerReq = normalizeConfirmOptions({
    title: '刪除檔案',
    message: '確定刪除？',
  })
  assert.equal(dangerReq.severity, 'danger')
  assert.equal(dangerReq.confirmText, '確認刪除')
  assert.equal(dangerReq.cancelText, '取消')
  assert.equal(dangerReq.closeOnBackdrop, true)

  const strictReq = normalizeConfirmOptions({
    title: '回復原廠設定',
    message: '清除所有資料',
    requireText: 'RESET',
  })
  assert.equal(strictReq.requireText, 'RESET')
  assert.equal(strictReq.requireTextLabel, '請輸入「RESET」以確認執行')
  // 有關鍵字要求時，預設禁止點擊背景遮罩誤關閉
  assert.equal(strictReq.closeOnBackdrop, false)
})

test('useConfirmStore 確認與取消應回傳對應布林值並正確切換 isOpen', async () => {
  setActivePinia(createPinia())
  const store = useConfirmStore()

  assert.equal(store.isOpen, false)

  const acceptPromise = store.confirm({ title: '刪除', message: '確定嗎？' })
  assert.equal(store.isOpen, true)
  assert.equal(store.current?.title, '刪除')

  store.resolveCurrent(true)
  assert.equal(await acceptPromise, true)
  assert.equal(store.isOpen, false)

  const rejectPromise = store.confirm({ title: '移除', message: '確定移除？' })
  assert.equal(store.isOpen, true)
  store.resolveCurrent(false)
  assert.equal(await rejectPromise, false)
  assert.equal(store.isOpen, false)
})

test('useConfirmStore 應以佇列依序處理並發確認請求', async () => {
  setActivePinia(createPinia())
  const store = useConfirmStore()

  const first = store.confirm({ title: '第一筆刪除', message: '檔案 A' })
  const second = store.confirm({ title: '第二筆刪除', message: '檔案 B' })

  assert.equal(store.current?.title, '第一筆刪除')
  store.resolveCurrent(true)
  assert.equal(await first, true)

  // 第一筆結束後應自動推進第二筆
  assert.equal(store.isOpen, true)
  assert.equal(store.current?.title, '第二筆刪除')
  store.resolveCurrent(false)
  assert.equal(await second, false)
  assert.equal(store.isOpen, false)
})

test('useConfirmStore.cancelAll 應取消所有進行中與排隊中的請求', async () => {
  setActivePinia(createPinia())
  const store = useConfirmStore()

  const first = store.confirm({ title: '待確認 1', message: '訊息 1' })
  const second = store.confirm({ title: '待確認 2', message: '訊息 2' })

  store.cancelAll()
  assert.equal(store.isOpen, false)
  assert.equal(store.current, null)
  assert.deepEqual(await Promise.all([first, second]), [false, false])
})
