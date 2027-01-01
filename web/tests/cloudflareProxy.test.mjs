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
const tempOut = path.join(__dirname, '.cloudflareProxy.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/cloudflareProxy.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  findInvalidProxyEntries,
  isValidIPv4,
  isValidIPv6,
  isValidProxyEntry,
  mergeTrustedProxyEntry,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清理暫存檔錯誤
  }
})

test('isValidIPv4 與 isValidIPv6 基本驗證', () => {
  assert.equal(isValidIPv4('192.168.0.61'), true)
  assert.equal(isValidIPv4('127.0.0.1'), true)
  assert.equal(isValidIPv4('256.0.0.1'), false)
  assert.equal(isValidIPv4('192.168.0'), false)

  assert.equal(isValidIPv6('::1'), true)
  assert.equal(isValidIPv6('2400:cb00::1'), true)
  assert.equal(isValidIPv6('2001:db8:85a3::8a2e:370:7334'), true)
  assert.equal(isValidIPv6(':::1'), false)
  assert.equal(isValidIPv6('not-ipv6'), false)
})

test('isValidProxyEntry 支援 IP / CIDR 並攔截常見錯誤格式', () => {
  assert.equal(isValidProxyEntry('192.168.0.61'), true)
  assert.equal(isValidProxyEntry('192.168.0.61/32'), true)
  assert.equal(isValidProxyEntry('172.17.0.0/16'), true)
  assert.equal(isValidProxyEntry('::1/128'), true)
  assert.equal(isValidProxyEntry('2400:cb00::/32'), true)

  // 常見誤填：用斜線把兩個 IP 串在一起
  assert.equal(isValidProxyEntry('127.0.0.1/::1'), false)
  assert.equal(isValidProxyEntry('192.168.0.61/33'), false)
  assert.equal(isValidProxyEntry('::1/129'), false)
  assert.equal(isValidProxyEntry('http://192.168.0.61:8080'), false)
})

test('findInvalidProxyEntries 與 mergeTrustedProxyEntry 一鍵修復行為', () => {
  const invalid = findInvalidProxyEntries(['127.0.0.1/::1', '172.17.0.0/16', 'bad-ip'])
  assert.deepEqual(invalid, ['127.0.0.1/::1', 'bad-ip'])

  const merged = mergeTrustedProxyEntry(['127.0.0.1/::1', '172.17.0.0/16'], '192.168.0.61/32')
  assert.deepEqual(merged.nextEntries, ['172.17.0.0/16', '192.168.0.61/32'])
  assert.deepEqual(merged.removedInvalid, ['127.0.0.1/::1'])

  // 重複加入應去重
  const deduped = mergeTrustedProxyEntry(merged.nextEntries, '192.168.0.61/32')
  assert.deepEqual(deduped.nextEntries, ['172.17.0.0/16', '192.168.0.61/32'])
})
