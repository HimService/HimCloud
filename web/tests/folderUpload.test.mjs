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
const tempOut = path.join(__dirname, '.folderUpload.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/folderUpload.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  extractParentDir,
  collectUniqueFolderLevels,
  runWithConcurrency,
  ensureFolderHierarchy,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('extractParentDir 正確萃取父目錄並正規化斜線', () => {
  assert.equal(extractParentDir('root.txt'), '')
  assert.equal(extractParentDir('docs/readme.md'), 'docs')
  assert.equal(extractParentDir('/docs/sub/a.txt'), 'docs/sub')
  assert.equal(extractParentDir('win\\nested\\file.bin'), 'win/nested')
})

test('collectUniqueFolderLevels 依深度分組且去重', () => {
  const levels = collectUniqueFolderLevels([
    'proj/src/a.ts',
    'proj/src/b.ts',
    'proj/docs/guide/intro.md',
    'proj/README.md',
    'top.txt',
  ])

  assert.deepEqual(levels, [
    ['proj'],
    ['proj/docs', 'proj/src'],
    ['proj/docs/guide'],
  ])
})

test('runWithConcurrency 遵守最大併發上限並完成所有任務', async () => {
  let active = 0
  let maxActive = 0
  const visited = []

  await runWithConcurrency([1, 2, 3, 4, 5, 6, 7, 8], 3, async (item) => {
    active += 1
    if (active > maxActive) maxActive = active
    await new Promise((r) => setTimeout(r, 5))
    visited.push(item)
    active -= 1
  })

  assert.ok(maxActive <= 3, `最大併發不應超過 3，實際為 ${maxActive}`)
  assert.deepEqual(visited.sort((a, b) => a - b), [1, 2, 3, 4, 5, 6, 7, 8])
})

test('ensureFolderHierarchy 分層建立目錄、傳遞正確父 ID 並回報進度與頂層完成事件', async () => {
  const createdLog = []
  const progressLog = []
  let topLevelReadyCount = 0
  let seq = 0

  const map = await ensureFolderHierarchy({
    rootParentId: 'root-0',
    relativePaths: [
      'album/2026/a.jpg',
      'album/2026/b.jpg',
      'album/2025/c.jpg',
      'notes/todo.txt',
    ],
    concurrency: 2,
    createFolder: async (parentId, name) => {
      await new Promise((r) => setTimeout(r, 2))
      const id = `dir-${++seq}`
      createdLog.push({ parentId, name, id })
      return id
    },
    onProgress: (created, total) => {
      progressLog.push([created, total])
    },
    onTopLevelReady: () => {
      topLevelReadyCount += 1
    },
  })

  assert.equal(topLevelReadyCount, 1)
  assert.equal(map.get(''), 'root-0')
  assert.ok(map.get('album'))
  assert.ok(map.get('notes'))
  assert.ok(map.get('album/2025'))
  assert.ok(map.get('album/2026'))

  // 驗證子目錄的 parentId 確實指向其父層 ID
  const albumId = map.get('album')
  const child2026 = createdLog.find((c) => c.name === '2026')
  assert.equal(child2026?.parentId, albumId)

  // 驗證進度從 0/4 遞增至 4/4
  assert.deepEqual(progressLog[0], [0, 4])
  assert.deepEqual(progressLog[progressLog.length - 1], [4, 4])
})
