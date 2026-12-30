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
const tempOut = path.join(__dirname, '.videoThumbnail.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/videoThumbnail.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  isImageThumbFile,
  isVideoFile,
  computeSeekTime,
  computeScaledSize,
  captureVideoThumbnail,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('isVideoFile 與 isImageThumbFile 應正確辨識影片與圖片檔案', () => {
  assert.equal(isVideoFile('Clipto AI Video.mp4', 'video/mp4'), true)
  assert.equal(isVideoFile('clip.MOV', 'application/octet-stream'), true)
  assert.equal(isVideoFile('demo.webm', ''), true)
  assert.equal(isVideoFile('stream', 'video/mp4'), true)
  assert.equal(isVideoFile('photo.jpg', 'image/jpeg'), false)

  assert.equal(isImageThumbFile('photo.jpg', 'image/jpeg'), true)
  assert.equal(isImageThumbFile('banner.PNG', ''), true)
  assert.equal(isImageThumbFile('Clipto AI Video.mp4', 'video/mp4'), false)
})

test('computeSeekTime 應避開片頭並安全處理短片與異常片長', () => {
  assert.equal(computeSeekTime(0), 0)
  assert.equal(computeSeekTime(-5), 0)
  assert.equal(computeSeekTime(Number.NaN), 0)
  assert.equal(computeSeekTime(Number.POSITIVE_INFINITY), 0)
  assert.equal(computeSeekTime(0.25), 0)
  assert.equal(computeSeekTime(2), 0.2)
  assert.equal(computeSeekTime(60), 1)
})

test('computeScaledSize 應等比例縮放且不放大過小影片', () => {
  assert.deepEqual(computeScaledSize(1920, 1080, 360), { width: 360, height: 203 })
  assert.deepEqual(computeScaledSize(320, 240, 360), { width: 320, height: 240 })
  assert.deepEqual(computeScaledSize(0, 1080, 360), { width: 0, height: 0 })
})

test('captureVideoThumbnail 在非瀏覽器環境應安全回傳空字串', async () => {
  const result = await captureVideoThumbnail('http://localhost/video.mp4', 'id-1:100')
  assert.equal(result, '')
})
