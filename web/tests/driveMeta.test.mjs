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
const tempOut = path.join(__dirname, '.driveMeta.compiled.mjs')

await esbuild.build({
  entryPoints: [path.join(webRoot, 'src/utils/driveMeta.ts')],
  bundle: true,
  format: 'esm',
  platform: 'neutral',
  outfile: tempOut,
})

const {
  isOwnDrive,
  getDriveAccessRole,
  canWriteDrive,
  canManageDrive,
  driveRoleLabel,
  driveOwnerDisplay,
  driveUsagePercent,
  groupDrivesByCategory,
} = await import(pathToFileURL(tempOut).href)

test.after(() => {
  try {
    unlinkSync(tempOut)
  } catch {
    // 忽略清除暫存檔錯誤
  }
})

const makeDrive = (overrides = {}) => ({
  id: 'drv-1',
  owner_user_id: 'user-a',
  owner_username: 'alice',
  node_id: 'node-1',
  node_name: 'local-node',
  name: '我的硬碟',
  is_shared: false,
  access_role: 'owner',
  member_count: 0,
  quota_bytes: 1000,
  used_bytes: 250,
  reserved_bytes: 50,
  trash_bytes: 0,
  version_bytes: 0,
  created_at: '2026-01-01T00:00:00Z',
  ...overrides,
})

test('isOwnDrive 與 getDriveAccessRole 應準確區分個人與共用硬碟角色', () => {
  const own = makeDrive({ id: 'd1', owner_user_id: 'u1', access_role: 'owner' })
  const sharedViewer = makeDrive({ id: 'd2', owner_user_id: 'u2', owner_username: 'bob', access_role: 'viewer' })
  const sharedEditor = makeDrive({ id: 'd3', owner_user_id: 'u2', owner_username: 'bob', access_role: 'editor' })

  assert.equal(isOwnDrive(own, 'u1'), true)
  assert.equal(isOwnDrive(sharedViewer, 'u1'), false)
  assert.equal(getDriveAccessRole(own, 'u1'), 'owner')
  assert.equal(getDriveAccessRole(sharedViewer, 'u1'), 'viewer')
  assert.equal(getDriveAccessRole(sharedEditor, 'u1'), 'editor')
})

test('canWriteDrive 與 canManageDrive 應嚴格遵守 viewer / editor / admin / owner 權限', () => {
  const viewerDrive = makeDrive({ owner_user_id: 'u2', access_role: 'viewer' })
  const editorDrive = makeDrive({ owner_user_id: 'u2', access_role: 'editor' })
  const adminDrive = makeDrive({ owner_user_id: 'u2', access_role: 'admin' })
  const ownDrive = makeDrive({ owner_user_id: 'u1', access_role: 'owner' })

  assert.equal(canWriteDrive(viewerDrive, 'u1', false), false)
  assert.equal(canWriteDrive(editorDrive, 'u1', false), true)
  assert.equal(canWriteDrive(adminDrive, 'u1', false), true)
  assert.equal(canWriteDrive(ownDrive, 'u1', false), true)
  assert.equal(canWriteDrive(viewerDrive, 'u1', true), true)

  assert.equal(canManageDrive(viewerDrive, 'u1', false), false)
  assert.equal(canManageDrive(editorDrive, 'u1', false), false)
  assert.equal(canManageDrive(adminDrive, 'u1', false), false)
  assert.equal(canManageDrive(ownDrive, 'u1', false), true)
  assert.equal(canManageDrive(viewerDrive, 'u1', true), true)
})

test('driveRoleLabel、driveOwnerDisplay 與 driveUsagePercent 應輸出正確格式與邊界值', () => {
  assert.equal(driveRoleLabel('owner'), '擁有者')
  assert.equal(driveRoleLabel('admin'), '共同管理')
  assert.equal(driveRoleLabel('editor'), '可編輯')
  assert.equal(driveRoleLabel('viewer'), '唯讀檢視')
  assert.equal(driveOwnerDisplay(makeDrive({ owner_username: 'alice' })), '@alice')
  assert.equal(driveOwnerDisplay(makeDrive({ owner_username: '' })), '其他使用者')
  assert.equal(driveUsagePercent(makeDrive({ quota_bytes: 1000, used_bytes: 250, reserved_bytes: 50 })), 30)
  assert.equal(driveUsagePercent(makeDrive({ quota_bytes: 0, used_bytes: 100 })), 0)
  assert.equal(driveUsagePercent(makeDrive({ quota_bytes: 100, used_bytes: 500 })), 100)
})

test('groupDrivesByCategory 應正確分類、去重並支援擁有者與名稱關鍵字過濾', () => {
  const own1 = makeDrive({ id: 'd-own', owner_user_id: 'u1', owner_username: 'me', name: '個人相簿' })
  const dupOwnInShared = makeDrive({ id: 'd-own', owner_user_id: 'u1', owner_username: 'me', name: '個人相簿', access_role: 'editor' })
  const shared1 = makeDrive({ id: 'd-sh1', owner_user_id: 'u2', owner_username: 'alice', name: '我的硬碟', access_role: 'editor' })
  const shared2 = makeDrive({ id: 'd-sh2', owner_user_id: 'u3', owner_username: 'bob', name: '公司素材', node_name: 'tokyo-node', access_role: 'viewer' })

  const all = groupDrivesByCategory([own1], [dupOwnInShared, shared1, shared2], 'u1', '')
  assert.equal(all.owned.length, 1)
  assert.equal(all.shared.length, 2)

  // 依擁有者篩選
  const byOwner = groupDrivesByCategory([own1], [shared1, shared2], 'u1', 'alice')
  assert.equal(byOwner.owned.length, 0)
  assert.equal(byOwner.shared.length, 1)
  assert.equal(byOwner.shared[0].id, 'd-sh1')

  // 依節點篩選
  const byNode = groupDrivesByCategory([own1], [shared1, shared2], 'u1', 'tokyo')
  assert.equal(byNode.owned.length, 0)
  assert.equal(byNode.shared.length, 1)
  assert.equal(byNode.shared[0].id, 'd-sh2')
})
