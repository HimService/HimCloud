import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { unlinkSync } from 'node:fs'
import { createRequire } from 'node:module'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const webRoot = path.resolve(__dirname, '..')
const require = createRequire(import.meta.url)

// 透過 Vite 隨附的 esbuild 即時編譯 factoryReset.ts，讓 Node 原生測試器直接驗證真實原始碼
const esbuild = require(path.join(webRoot, 'node_modules/esbuild'))
const tempOut = path.join(__dirname, '.factoryReset.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/factoryReset.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  FACTORY_RESET_CONFIRM_WORD,
  normalizeTotpCode,
  validateFactoryResetForm,
  buildFactoryResetPayload,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('validateFactoryResetForm 應要求精確大寫 RESET 與非空管理員密碼', () => {
  assert.equal(FACTORY_RESET_CONFIRM_WORD, 'RESET')

  // 小寫 reset 應不通過
  const lower = validateFactoryResetForm({
    confirmText: 'reset',
    password: 'admin-password',
    totpEnabled: false,
    totpCode: '',
  })
  assert.equal(lower.valid, false)

  // 未填密碼應不通過
  const noPassword = validateFactoryResetForm({
    confirmText: 'RESET',
    password: '   ',
    totpEnabled: false,
    totpCode: '',
  })
  assert.equal(noPassword.valid, false)

  // 正確填寫且未啟用 2FA 應通過
  const ok = validateFactoryResetForm({
    confirmText: ' RESET ',
    password: 'my-secret-password',
    totpEnabled: false,
    totpCode: '',
  })
  assert.equal(ok.valid, true)
  assert.equal(ok.reason, '')
})

test('validateFactoryResetForm 在啟用 2FA 時應強制驗證 6 位數驗證碼', () => {
  const missingCode = validateFactoryResetForm({
    confirmText: 'RESET',
    password: 'my-secret-password',
    totpEnabled: true,
    totpCode: '',
  })
  assert.equal(missingCode.valid, false)

  const invalidCode = validateFactoryResetForm({
    confirmText: 'RESET',
    password: 'my-secret-password',
    totpEnabled: true,
    totpCode: '12345a',
  })
  assert.equal(invalidCode.valid, false)

  // 允許含空白或連字號的 6 位數格式（例如從驗證器複製 123 456 或 123-456）
  const formattedCode = validateFactoryResetForm({
    confirmText: 'RESET',
    password: 'my-secret-password',
    totpEnabled: true,
    totpCode: '123-456',
  })
  assert.equal(formattedCode.valid, true)
})

test('buildFactoryResetPayload 應正確組裝後端 API 所需欄位', () => {
  const withoutTotp = buildFactoryResetPayload({
    confirmText: ' RESET ',
    password: 'secret',
    totpEnabled: false,
    totpCode: '',
  })
  assert.deepEqual(withoutTotp, {
    confirm: 'RESET',
    password: 'secret',
  })

  assert.equal(normalizeTotpCode(' 123 456 '), '123456')

  const withTotp = buildFactoryResetPayload({
    confirmText: 'RESET',
    password: 'secret',
    totpEnabled: true,
    totpCode: '123 456',
  })
  assert.deepEqual(withTotp, {
    confirm: 'RESET',
    password: 'secret',
    totp_code: '123456',
  })
})
