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
const tempOut = path.join(__dirname, '.scrollSpy.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/composables/useScrollSpy.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  external: ['vue'],
  outfile: tempOut,
})

const { resolveActiveSectionId } = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('resolveActiveSectionId 應依章節距離視窗頂部的位置回傳正確的閱讀章節', () => {
  const sections = [
    { id: 'quickstart', top: -420 },
    { id: 'rest-files', top: -100 },
    { id: 'rest-transfer', top: 80 },
    { id: 'webdav', top: 640 },
  ]

  assert.equal(resolveActiveSectionId(sections, 120, false), 'rest-transfer')
})

test('resolveActiveSectionId 在未捲動或捲動至最底部時應正確處理邊界狀態', () => {
  const sections = [
    { id: 'quickstart', top: 260 },
    { id: 'rest-files', top: 720 },
    { id: 'errors-faq', top: 1400 },
  ]

  assert.equal(resolveActiveSectionId(sections, 120, false), 'quickstart')
  assert.equal(resolveActiveSectionId(sections, 120, true), 'errors-faq')
  assert.equal(resolveActiveSectionId([], 120, false), '')
})
