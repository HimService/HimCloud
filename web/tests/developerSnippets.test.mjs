import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { unlinkSync } from 'node:fs'
import { createRequire } from 'node:module'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const require = createRequire(import.meta.url)

// 以 esbuild 即時編譯 TS 純函式模組，讓 Node 內建測試框架可直接驗證
const esbuild = require(path.join(webRoot, 'node_modules/esbuild'))
const tempOut = path.join(__dirname, '.developerSnippets.compiled.mjs')
await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/developerSnippets.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})
const mod = await import(pathToFileURL(tempOut).href)
const { buildDriveSnippets, buildFolderSnippets, buildFileSnippets, normalizeOrigin, API_KEY_ENV_PLACEHOLDER } = mod

test.after(() => {
  try { unlinkSync(tempOut) } catch { /* 暫存檔已不存在時忽略 */ }
})

const ORIGIN = 'https://cloud.example.com/'
const byKey = list => Object.fromEntries(list.map(s => [s.key, s.value]))

test('normalizeOrigin 去除結尾斜線與空白', () => {
  assert.equal(normalizeOrigin(' https://a.com/// '), 'https://a.com')
  assert.equal(normalizeOrigin(''), '')
})

test('buildDriveSnippets 產生硬碟 ID、WebDAV、S3 與 cURL', () => {
  const s = byKey(buildDriveSnippets(ORIGIN, { id: 'drv-1' }))
  assert.equal(s['drive-id'], 'drv-1')
  assert.equal(s['drive-webdav'], 'https://cloud.example.com/webdav/drv-1/')
  assert.equal(s['drive-s3'], 'https://cloud.example.com/s3/drv-1/')
  assert.equal(s['drive-api'], 'https://cloud.example.com/api/v1/drives/drv-1/files')
  assert.ok(s['drive-curl'].includes(`Bearer ${API_KEY_ENV_PLACEHOLDER}`))
})

test('buildDriveSnippets 邊界：空 ID / null 回傳空陣列，特殊字元會編碼', () => {
  assert.deepEqual(buildDriveSnippets(ORIGIN, { id: '' }), [])
  assert.deepEqual(buildDriveSnippets(ORIGIN, null), [])
  assert.ok(byKey(buildDriveSnippets(ORIGIN, { id: 'a b' }))['drive-webdav'].endsWith('/webdav/a%20b/'))
})

test('buildFolderSnippets 根目錄不輸出，子資料夾帶 parent_id', () => {
  assert.deepEqual(buildFolderSnippets(ORIGIN, 'drv-1', ''), [])
  const s = byKey(buildFolderSnippets(ORIGIN, 'drv-1', 'fld-9'))
  assert.equal(s['folder-id'], 'fld-9')
  assert.ok(s['folder-curl'].includes('/drives/drv-1/files?parent_id=fld-9'))
})

test('buildFileSnippets 檔案提供下載憑證 cURL，資料夾提供列出內容', () => {
  const file = byKey(buildFileSnippets(ORIGIN, { id: 'f1', drive_id: 'drv-1', parent_id: 'p1', is_dir: false, sha256: 'abc' }))
  assert.equal(file['file-id'], 'f1')
  assert.equal(file['file-drive-id'], 'drv-1')
  assert.equal(file['file-parent-id'], 'p1')
  assert.equal(file['file-sha256'], 'abc')
  assert.ok(file['file-curl'].includes('/api/v1/files/f1/download-ticket'))
  assert.ok(file['file-curl'].includes('"purpose":"download"'))

  const dir = buildFileSnippets(ORIGIN, { id: 'd1', drive_id: 'drv-1', parent_id: '', is_dir: true })
  assert.equal(dir[0].label, '資料夾 ID')
  assert.ok(!dir.some(x => x.key === 'file-parent-id'), '根目錄下的資料夾不應輸出空的父資料夾 ID')
  assert.ok(byKey(dir)['file-curl'].includes('parent_id=d1'))
  assert.deepEqual(buildFileSnippets(ORIGIN, null), [])
})

test('片段內容不得包含真實金鑰前綴', () => {
  const all = [
    ...buildDriveSnippets(ORIGIN, { id: 'x' }),
    ...buildFileSnippets(ORIGIN, { id: 'y', drive_id: 'x', is_dir: false }),
  ]
  for (const s of all) assert.ok(!/Bearer mc_/.test(s.value), s.key)
})
