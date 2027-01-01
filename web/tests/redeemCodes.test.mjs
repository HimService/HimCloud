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
const tempOut = path.join(__dirname, '.redeemCodes.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/redeemCodes.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  normalizeRedeemCodeInput,
  validateCreateRedeemCode,
  getRedeemCodeStatus,
  getRedeemRecordStatus,
  formatRemainingDuration,
  formatRedeemCodeBenefit,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

test('normalizeRedeemCodeInput 應去除空白並統一轉大寫', () => {
  assert.equal(normalizeRedeemCodeInput('  rdm-ab12  '), 'RDM-AB12')
  assert.equal(normalizeRedeemCodeInput(''), '')
})

test('validateCreateRedeemCode 應正確驗證空間加成與方案升級參數', () => {
  // 合法的空間加成（留空自動產生代碼）
  assert.equal(
    validateCreateRedeemCode({
      code: '',
      kind: 'quota_bonus_gb',
      bonus_gb: 50,
      plan_id: '',
      max_uses: 10,
      expires_in_days: 30,
      benefit_days: 7,
      note: '活動加贈',
    }),
    null,
  )

  // 合法的方案升級（自訂代碼、不限次數、永久有效）
  assert.equal(
    validateCreateRedeemCode({
      code: 'vip2027',
      kind: 'plan_upgrade',
      bonus_gb: 0,
      plan_id: 'plan-pro',
      max_uses: 0,
      expires_in_days: 0,
      benefit_days: 0,
      note: '',
    }),
    null,
  )

  // 自訂代碼過短
  assert.ok(
    validateCreateRedeemCode({
      code: 'abc',
      kind: 'quota_bonus_gb',
      bonus_gb: 10,
      plan_id: '',
      max_uses: 1,
      expires_in_days: 7,
      benefit_days: 0,
      note: '',
    }),
  )

  // 空間加成 <= 0
  assert.ok(
    validateCreateRedeemCode({
      code: '',
      kind: 'quota_bonus_gb',
      bonus_gb: 0,
      plan_id: '',
      max_uses: 1,
      expires_in_days: 7,
      benefit_days: 0,
      note: '',
    }),
  )

  // 方案升級未選方案
  assert.ok(
    validateCreateRedeemCode({
      code: '',
      kind: 'plan_upgrade',
      bonus_gb: 0,
      plan_id: '   ',
      max_uses: 1,
      expires_in_days: 7,
      benefit_days: 0,
      note: '',
    }),
  )

  // 負數次數、負數領取天數與負數權益天數
  assert.ok(
    validateCreateRedeemCode({
      code: '',
      kind: 'quota_bonus_gb',
      bonus_gb: 10,
      plan_id: '',
      max_uses: -1,
      expires_in_days: 7,
      benefit_days: 0,
      note: '',
    }),
  )
  assert.ok(
    validateCreateRedeemCode({
      code: '',
      kind: 'quota_bonus_gb',
      bonus_gb: 10,
      plan_id: '',
      max_uses: 1,
      expires_in_days: -5,
      benefit_days: 0,
      note: '',
    }),
  )
  assert.ok(
    validateCreateRedeemCode({
      code: '',
      kind: 'quota_bonus_gb',
      bonus_gb: 10,
      plan_id: '',
      max_uses: 1,
      expires_in_days: 7,
      benefit_days: -3,
      note: '',
    }),
  )
})

test('getRedeemCodeStatus 應依撤銷、過期與次數上限正確推斷狀態', () => {
  const now = new Date('2027-01-02T00:00:00Z')

  assert.deepEqual(
    getRedeemCodeStatus({ revoked: true, max_uses: 10, used_count: 0 }, now),
    { status: 'revoked', label: '已撤銷' },
  )

  assert.deepEqual(
    getRedeemCodeStatus(
      { revoked: false, expires_at: '2027-01-01T23:59:59Z', max_uses: 10, used_count: 0 },
      now,
    ),
    { status: 'expired', label: '已過期' },
  )

  assert.deepEqual(
    getRedeemCodeStatus({ revoked: false, max_uses: 5, used_count: 5 }, now),
    { status: 'exhausted', label: '已用完' },
  )

  assert.deepEqual(
    getRedeemCodeStatus(
      { revoked: false, expires_at: '2027-02-01T00:00:00Z', max_uses: 0, used_count: 999 },
      now,
    ),
    { status: 'active', label: '有效' },
  )
})

test('formatRedeemCodeBenefit 應正確格式化空間加成與方案升級文字', () => {
  assert.equal(
    formatRedeemCodeBenefit({ kind: 'quota_bonus_gb', bonus_gb: 100 }),
    '空間加成 +100 GB',
  )
  assert.equal(
    formatRedeemCodeBenefit(
      { kind: 'plan_upgrade', bonus_gb: 0, plan_id: 'plan-pro' },
      { 'plan-pro': '專業版 (500 GB)' },
    ),
    '方案升級：專業版 (500 GB)',
  )
})

test('getRedeemRecordStatus 與 formatRemainingDuration 應正確分辨永久、限時與到期收回狀態', () => {
  const now = new Date('2027-01-02T00:00:00Z')
  assert.deepEqual(getRedeemRecordStatus({}, now), { status: 'permanent', label: '永久生效' })
  assert.deepEqual(
    getRedeemRecordStatus({ benefit_expires_at: '2027-01-10T03:00:00Z' }, now),
    { status: 'active_temp', label: '限時生效中' },
  )
  assert.deepEqual(
    getRedeemRecordStatus({ benefit_expires_at: '2027-01-01T00:00:00Z' }, now),
    { status: 'reverted', label: '已到期收回' },
  )
  assert.equal(formatRemainingDuration(undefined, now), '永久有效')
  assert.equal(formatRemainingDuration('2027-01-04T05:00:00Z', now), '剩餘 2 天 5 小時')
  assert.equal(formatRemainingDuration('2027-01-01T00:00:00Z', now), '已到期')
})
