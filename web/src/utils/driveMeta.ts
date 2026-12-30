// 集中處理硬碟歸屬分類、權限判斷與視覺徽章文案，避免各元件重複實作或散落魔法字串。

import type { Drive, DriveAccessRole } from '@/api/client'

export const MAX_DRIVE_NAME_LENGTH = 64

export interface DriveCategoryGroups {
  owned: Drive[]
  shared: Drive[]
}

/**
 * 判斷指定硬碟是否由當前登入使用者擁有。
 */
export function isOwnDrive(drive: Drive | null | undefined, currentUserId?: string): boolean {
  if (!drive) return false
  if (currentUserId && drive.owner_user_id === currentUserId) return true
  return drive.access_role === 'owner'
}

/**
 * 取得當前使用者於該硬碟的有效角色。
 */
export function getDriveAccessRole(drive: Drive | null | undefined, currentUserId?: string): DriveAccessRole {
  if (!drive) return 'viewer'
  if (isOwnDrive(drive, currentUserId)) return 'owner'
  const role = (drive.access_role || 'viewer').toLowerCase()
  if (role === 'admin' || role === 'editor' || role === 'viewer' || role === 'owner') {
    return role
  }
  return 'viewer'
}

/**
 * 判斷當前使用者是否可在此硬碟進行寫入操作（上傳、建立資料夾、更名檔案、刪除）。
 */
export function canWriteDrive(
  drive: Drive | null | undefined,
  currentUserId?: string,
  isSystemAdmin = false,
): boolean {
  if (!drive) return false
  if (isSystemAdmin || isOwnDrive(drive, currentUserId)) return true
  const role = getDriveAccessRole(drive, currentUserId)
  return role === 'admin' || role === 'editor'
}

/**
 * 判斷當前使用者是否可管理該硬碟設定（重新命名硬碟、新增或移除共用成員）。
 * 對應後端權限：僅硬碟擁有者或系統管理員具備此權限。
 */
export function canManageDrive(
  drive: Drive | null | undefined,
  currentUserId?: string,
  isSystemAdmin = false,
): boolean {
  if (!drive) return false
  return isSystemAdmin || isOwnDrive(drive, currentUserId)
}

/**
 * 取得角色的繁體中文顯示標籤。
 */
export function driveRoleLabel(role: DriveAccessRole | string | undefined): string {
  switch ((role || '').toLowerCase()) {
    case 'owner':
      return '擁有者'
    case 'admin':
      return '共同管理'
    case 'editor':
      return '可編輯'
    case 'viewer':
    default:
      return '唯讀檢視'
  }
}

/**
 * 取得角色徽章的 Tailwind 樣式類別。
 */
export function driveRoleBadgeClass(role: DriveAccessRole | string | undefined): string {
  switch ((role || '').toLowerCase()) {
    case 'owner':
      return 'bg-blue-50 text-blue-700 border-blue-200 dark:bg-blue-950/60 dark:text-blue-300 dark:border-blue-800'
    case 'admin':
      return 'bg-purple-50 text-purple-700 border-purple-200 dark:bg-purple-950/60 dark:text-purple-300 dark:border-purple-800'
    case 'editor':
      return 'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800'
    case 'viewer':
    default:
      return 'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800'
  }
}

/**
 * 計算硬碟已使用容量百分比（含垃圾桶與版本佔用，上限 100）。
 */
export function driveUsagePercent(drive: Drive): number {
  if (!drive.quota_bytes || drive.quota_bytes <= 0) return 0
  const totalOccupied = Math.max(0, drive.used_bytes + (drive.reserved_bytes || 0))
  return Math.min(100, Math.round((totalOccupied / drive.quota_bytes) * 100))
}

/**
 * 取得共用硬碟的擁有者來源文字（例如「@alice」），若無名稱則安全回退。
 */
export function driveOwnerDisplay(drive: Drive): string {
  const name = drive.owner_username?.trim()
  return name ? `@${name}` : '其他使用者'
}

/**
 * 依「我的硬碟」與「與我共用」進行分類整理、去重，並支援依硬碟名稱／擁有者／節點關鍵字過濾。
 */
export function groupDrivesByCategory(
  ownDrives: Drive[],
  sharedDrives: Drive[],
  currentUserId?: string,
  keyword = '',
): DriveCategoryGroups {
  const q = keyword.trim().toLowerCase()
  const matches = (d: Drive): boolean => {
    if (!q) return true
    const haystack = [d.name, d.node_name || 'local', d.owner_username || '', driveRoleLabel(d.access_role)]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  }

  const seenOwned = new Set<string>()
  const owned: Drive[] = []
  for (const d of ownDrives) {
    if (seenOwned.has(d.id)) continue
    seenOwned.add(d.id)
    if (matches(d)) owned.push(d)
  }

  const seenShared = new Set<string>()
  const shared: Drive[] = []
  for (const d of sharedDrives) {
    // 防止擁有者自己的硬碟因舊資料重複出現在共用分區
    if (seenOwned.has(d.id) || seenShared.has(d.id)) continue
    if (currentUserId && d.owner_user_id === currentUserId) continue
    seenShared.add(d.id)
    if (matches(d)) shared.push(d)
  }

  return { owned, shared }
}
