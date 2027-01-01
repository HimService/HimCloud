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
const tempOut = path.join(__dirname, '.adminFeatures.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/adminFeatures.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  ADMIN_FEATURE_DEFINITIONS,
  createDefaultFeatureSettings,
  normalizeFeatureSettings,
  mergeFeatureSlice,
  hasFeatureSliceChanges,
  parseDelimitedList,
  formatDelimitedList,
  getAdminFeatureDefinition,
  isValidAdminFeatureKey,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('功能註冊表應完整且互斥地覆蓋 FeatureSettings 的所有頂層設定區塊', () => {
  const defaultKeys = Object.keys(createDefaultFeatureSettings()).sort()
  const coveredKeys = []
  const seenFeatureKeys = new Set()

  for (const def of ADMIN_FEATURE_DEFINITIONS) {
    assert.equal(seenFeatureKeys.has(def.key), false, `重複的功能路由鍵值：${def.key}`)
    seenFeatureKeys.add(def.key)
    assert.equal(isValidAdminFeatureKey(def.key), true)
    assert.equal(getAdminFeatureDefinition(def.key)?.key, def.key)
    coveredKeys.push(...def.sectionKeys)
  }

  assert.equal(isValidAdminFeatureKey('unknown-feature'), false)
  assert.equal(getAdminFeatureDefinition('unknown-feature'), undefined)
  assert.deepEqual([...coveredKeys].sort(), defaultKeys)
})

test('mergeFeatureSlice 應只合併指定區塊，保留伺服器其他區塊的最新變更', () => {
  const serverLatest = createDefaultFeatureSettings()
  serverLatest.registration.enabled = true
  serverLatest.registration.default_plan_id = 'plan-pro'
  serverLatest.smtp.host = 'old.smtp.local'
  serverLatest.smtp.port = 25

  const localDraft = createDefaultFeatureSettings()
  localDraft.registration.enabled = false
  localDraft.smtp.enabled = true
  localDraft.smtp.host = 'smtp.gmail.com'
  localDraft.smtp.port = 587

  const merged = mergeFeatureSlice(serverLatest, localDraft, ['smtp'])

  // 當前頁面的 smtp 區塊應採用本地草稿
  assert.equal(merged.smtp.enabled, true)
  assert.equal(merged.smtp.host, 'smtp.gmail.com')
  assert.equal(merged.smtp.port, 587)

  // 非當前頁面的 registration 區塊應維持伺服器最新值
  assert.equal(merged.registration.enabled, true)
  assert.equal(merged.registration.default_plan_id, 'plan-pro')
})

test('hasFeatureSliceChanges 應僅針對指定區塊偵測未儲存變更', () => {
  const saved = createDefaultFeatureSettings()
  const draft = createDefaultFeatureSettings()

  assert.equal(hasFeatureSliceChanges(saved, draft, ['smtp']), false)

  // 修改非目標區塊不應觸發 smtp 頁面的 dirty 狀態
  draft.metrics.enabled = true
  assert.equal(hasFeatureSliceChanges(saved, draft, ['smtp']), false)

  // 修改目標區塊才應回傳 true
  draft.smtp.host = 'mail.example.com'
  assert.equal(hasFeatureSliceChanges(saved, draft, ['smtp']), true)
})

test('各功能模組 summarize 應正確反映 enabled / partial / disabled 狀態與摘要資訊', () => {
  const settings = normalizeFeatureSettings({
    registration: { enabled: true, require_invite: false, allowed_email_domains: ['a.com', 'b.com'] },
    security: {
      instant_upload_enabled: true,
      password_reset_enabled: false,
      webdav_enabled: false,
      s3_enabled: false,
      s3_sigv4_enabled: false,
    },
    metrics: { enabled: false },
  })

  const regSummary = getAdminFeatureDefinition('registration').summarize(settings)
  assert.equal(regSummary.status, 'enabled')
  assert.equal(regSummary.statusLabel, '已開放')
  assert.ok(regSummary.highlights.some((h) => h.includes('2 個網域')))

  const secSummary = getAdminFeatureDefinition('security').summarize(settings)
  assert.equal(secSummary.status, 'partial')
  assert.equal(secSummary.statusLabel, '部分啟用 (1/5)')

  const metricsSummary = getAdminFeatureDefinition('metrics').summarize(settings)
  assert.equal(metricsSummary.status, 'disabled')
  assert.equal(metricsSummary.statusLabel, '未啟用')
})

test('parseDelimitedList 與 formatDelimitedList 應正確處理逗號、空白與空值', () => {
  assert.deepEqual(parseDelimitedList(' a.com, b.com  c.com ,, '), ['a.com', 'b.com', 'c.com'])
  assert.deepEqual(parseDelimitedList('   '), [])
  assert.equal(formatDelimitedList(['a.com', 'b.com']), 'a.com, b.com')
  assert.equal(formatDelimitedList(undefined), '')
})
