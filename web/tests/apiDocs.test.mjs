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
const tempOut = path.join(__dirname, '.apiDocs.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/data/apiDocs.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  DEFAULT_ORIGIN_PLACEHOLDER,
  DEFAULT_DRIVE_ID_PLACEHOLDER,
  DEFAULT_API_KEY_PLACEHOLDER,
  DEFAULT_USERNAME_PLACEHOLDER,
  API_DOC_SECTIONS,
  protectionEndpoints,
  API_ERROR_CODES,
  API_FAQ_ITEMS,
  normalizeDocsContext,
  buildQuickStartSnippets,
  buildRestFileEndpoints,
  buildRestTransferEndpoints,
  buildWebDAVSnippets,
  buildS3Snippets,
  buildSyncCliSnippets,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('normalizeDocsContext 應去除尾端斜線並在缺值時回退至預設佔位符', () => {
  const empty = normalizeDocsContext({})
  assert.equal(empty.origin, DEFAULT_ORIGIN_PLACEHOLDER)
  assert.equal(empty.driveId, DEFAULT_DRIVE_ID_PLACEHOLDER)
  assert.equal(empty.apiKey, DEFAULT_API_KEY_PLACEHOLDER)
  assert.equal(empty.username, DEFAULT_USERNAME_PLACEHOLDER)

  const custom = normalizeDocsContext({
    origin: '  https://drive.example.com///  ',
    driveId: ' drv-123 ',
    apiKey: ' mc_secret_key ',
    username: ' alice ',
  })
  assert.equal(custom.origin, 'https://drive.example.com')
  assert.equal(custom.driveId, 'drv-123')
  assert.equal(custom.apiKey, 'mc_secret_key')
  assert.equal(custom.username, 'alice')
})

test('程式碼範例產生器應正確套用伺服器位址、硬碟 ID 與 API Key', () => {
  const ctx = {
    origin: 'https://cloud.demo.tw/',
    driveId: 'drv-999',
    apiKey: 'mc_test_abc123',
    username: 'tester',
  }

  const quick = buildQuickStartSnippets(ctx)
  assert.ok(quick.length >= 4)
  for (const tab of quick) {
    assert.match(tab.code, /https:\/\/cloud\.demo\.tw\/api\/v1\/me/)
    assert.match(tab.code, /Bearer mc_test_abc123/)
  }

  const webdav = buildWebDAVSnippets(ctx)
  assert.ok(webdav.every((t) => t.code.includes('https://cloud.demo.tw/webdav/drv-999/')))
  assert.ok(webdav.some((t) => t.code.includes('tester:mc_test_abc123')))

  const s3 = buildS3Snippets(ctx)
  assert.ok(s3.every((t) => t.code.includes('https://cloud.demo.tw/s3/drv-999/')))
  assert.ok(s3.every((t) => t.code.includes('mc_test_abc123')))

  const sync = buildSyncCliSnippets(ctx)
  assert.ok(sync.every((t) => t.code.includes('https://cloud.demo.tw')))
  assert.ok(sync.every((t) => t.code.includes('drv-999')))
  assert.ok(sync.every((t) => t.code.includes('mc_test_abc123')))
})

test('REST 端點、章節目錄、錯誤碼與 FAQ 資料結構應完整無缺漏', () => {
  const fileEps = buildRestFileEndpoints({})
  const transferEps = buildRestTransferEndpoints({})

  assert.ok(API_DOC_SECTIONS.length >= 7)
  assert.ok(fileEps.length >= 5)
  assert.ok(transferEps.length >= 3)
  assert.ok(API_ERROR_CODES.some((e) => e.status === 401))
  assert.ok(API_ERROR_CODES.some((e) => e.status === 507))
  assert.ok(API_FAQ_ITEMS.length >= 4)

  for (const ep of [...fileEps, ...transferEps]) {
    assert.ok(ep.id && ep.method && ep.path && ep.title)
    assert.ok(Array.isArray(ep.snippets) && ep.snippets.length > 0)
  }
})

test('備援與歷史版本文件只使用工作階段，管理員九種動作都提供獨立 JSON 範例', () => {
  assert.ok(API_DOC_SECTIONS.some(s => s.id === 'protection'))
  assert.equal(protectionEndpoints.length, 4)
  for (const ep of protectionEndpoints) {
    assert.match(ep.authNote, /X-CSRF-Token/)
    assert.ok(ep.snippets.every(s => !s.code.includes('Bearer')))
  }
  const admin = protectionEndpoints.find(ep => ep.id === 'protection-action')
  assert.deepEqual(admin.snippets.map(t => JSON.parse(t.code).Action).sort(),
    ['bind','drill','files','history','remove','restore','sync','update','verify'])
  const restore = protectionEndpoints.find(ep => ep.id === 'my-restore')
  assert.deepEqual(Object.keys(JSON.parse(restore.snippets[0].code)).sort(), ['File','Snapshot'])
})
