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
const tempE2eeOut = path.join(__dirname, '.e2ee.compiled.mjs')
const tempClipboardOut = path.join(__dirname, '.clipboard.compiled.mjs')

await Promise.all([
  esbuild.build({
    entryPoints: [path.join(webRoot, 'src/utils/e2ee.ts')],
    bundle: true,
    format: 'esm',
    platform: 'neutral',
    outfile: tempE2eeOut,
  }),
  esbuild.build({
    entryPoints: [path.join(webRoot, 'src/utils/clipboard.ts')],
    bundle: true,
    format: 'esm',
    platform: 'neutral',
    outfile: tempClipboardOut,
  }),
])

const {
  MAX_E2EE_FILE_BYTES,
  isE2EEFileName,
  stripE2EEExtension,
  encryptFileForUpload,
  decryptBuffer,
} = await import(pathToFileURL(tempE2eeOut).href)

const { copyToClipboard } = await import(pathToFileURL(tempClipboardOut).href)

test.after(() => {
  for (const f of [tempE2eeOut, tempClipboardOut]) {
    try {
      unlinkSync(f)
    } catch {
      // 忽略清除暫存檔錯誤
    }
  }
})

test('isE2EEFileName 與 stripE2EEExtension 應正確識別與還原 .mce 檔名', () => {
  assert.equal(isE2EEFileName('secret.pdf.mce'), true)
  assert.equal(isE2EEFileName('ARCHIVE.ZIP.MCE'), true)
  assert.equal(isE2EEFileName('normal.txt'), false)
  assert.equal(stripE2EEExtension('secret.pdf.mce'), 'secret.pdf')
  assert.equal(stripE2EEExtension('REPORT.DOCX.MCE'), 'REPORT.DOCX')
  assert.equal(stripE2EEExtension('.mce'), '.mce.decrypted')
})

test('encryptFileForUpload 與 decryptBuffer 應完成加密解密閉環並拒絕錯誤密碼與超大檔', async () => {
  const plainText = 'MyCloud 端對端加密測試內容 2026'
  const rawFile = new File([plainText], 'notes.txt', { type: 'text/plain' })

  const encryptedFile = await encryptFileForUpload(rawFile, 'StrongPass!123')
  assert.equal(encryptedFile.name, 'notes.txt.mce')

  const encryptedBuf = await encryptedFile.arrayBuffer()
  const decryptedBuf = await decryptBuffer(encryptedBuf, 'StrongPass!123')
  assert.equal(new TextDecoder().decode(decryptedBuf), plainText)

  await assert.rejects(() => decryptBuffer(encryptedBuf, 'WrongPass!'))

  // 模擬超過 256 MiB 上限的檔案應立即被拒絕，避免 OOM
  const fakeHugeFile = { size: MAX_E2EE_FILE_BYTES + 1, name: 'huge.bin' }
  await assert.rejects(
    () => encryptFileForUpload(fakeHugeFile, 'StrongPass!123'),
    /256 MiB/,
  )
})

test('copyToClipboard 在空字串或非瀏覽器環境應安全回傳 false 而非假報成功', async () => {
  assert.equal(await copyToClipboard(''), false)
  assert.equal(await copyToClipboard('mc_test_key'), false)
})
