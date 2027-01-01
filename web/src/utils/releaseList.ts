export interface InstalledReleaseItem {
  tag_name: string
  installed_at: string
  is_current: boolean
  is_previous: boolean
  binary_path: string
  size_bytes?: number
}

/** 每頁預設顯示的本機已安裝版本數量，避免版本過多導致頁面無限拉長變形 */
export const INSTALLED_RELEASES_PAGE_SIZE = 5

/** 超過此門檻時自動顯示搜尋篩選列，方便快速定位版本 */
export const INSTALLED_RELEASES_SEARCH_THRESHOLD = 5

/** 一鍵清理舊版本時預設保留的最近版本數量（額外永遠保護使用中與上一版） */
export const DEFAULT_PRUNE_KEEP_COUNT = 5

export interface PaginatedResult<T> {
  items: T[]
  page: number
  pageSize: number
  totalItems: number
  totalPages: number
  startIndex: number
  endIndex: number
}

/**
 * 排序本機已安裝版本：
 * 1. 「使用中」置頂
 * 2. 「上一版」次之
 * 3. 其餘依安裝時間新到舊排序（時間相同時依標籤名稱字典序穩定排序）
 */
export function sortInstalledReleases<T extends InstalledReleaseItem>(items: readonly T[]): T[] {
  return [...items].sort((a, b) => {
    if (a.is_current !== b.is_current) return a.is_current ? -1 : 1
    if (a.is_previous !== b.is_previous) return a.is_previous ? -1 : 1
    const timeA = Date.parse(a.installed_at || '') || 0
    const timeB = Date.parse(b.installed_at || '') || 0
    if (timeA !== timeB) return timeB - timeA
    return a.tag_name.localeCompare(b.tag_name)
  })
}

/**
 * 依關鍵字（不區分大小寫）過濾本機已安裝版本標籤。
 */
export function filterInstalledReleases<T extends Pick<InstalledReleaseItem, 'tag_name'>>(
  items: readonly T[],
  query: string,
): T[] {
  const normalized = query.trim().toLowerCase()
  if (!normalized) return [...items]
  return items.filter((item) => item.tag_name.toLowerCase().includes(normalized))
}

/**
 * 將陣列進行安全分頁裁切，並自動修正超出範圍的頁碼（例如刪除最後一頁唯一項目後）。
 */
export function paginateItems<T>(
  items: readonly T[],
  requestedPage: number,
  pageSize: number = INSTALLED_RELEASES_PAGE_SIZE,
): PaginatedResult<T> {
  const safePageSize = Math.max(1, Math.floor(pageSize) || INSTALLED_RELEASES_PAGE_SIZE)
  const totalItems = items.length
  const totalPages = Math.max(1, Math.ceil(totalItems / safePageSize))
  const page = Math.min(Math.max(1, Math.floor(requestedPage) || 1), totalPages)

  if (totalItems === 0) {
    return {
      items: [],
      page: 1,
      pageSize: safePageSize,
      totalItems: 0,
      totalPages: 1,
      startIndex: 0,
      endIndex: 0,
    }
  }

  const offset = (page - 1) * safePageSize
  const sliced = items.slice(offset, offset + safePageSize)
  return {
    items: sliced,
    page,
    pageSize: safePageSize,
    totalItems,
    totalPages,
    startIndex: offset + 1,
    endIndex: offset + sliced.length,
  }
}

/**
 * 計算執行一鍵清理時會被刪除的舊版本數量。
 * 規則與後端 PruneInstalledReleases 保持一致：依安裝時間新到舊保留前 keepCount 筆，且永遠保護目前與上一版。
 */
export function countPrunableReleases(
  items: readonly InstalledReleaseItem[],
  keepCount: number = DEFAULT_PRUNE_KEEP_COUNT,
): number {
  const safeKeep = Math.max(1, Math.floor(keepCount) || DEFAULT_PRUNE_KEEP_COUNT)
  const byTimeDesc = [...items].sort((a, b) => {
    const timeA = Date.parse(a.installed_at || '') || 0
    const timeB = Date.parse(b.installed_at || '') || 0
    return timeB - timeA
  })

  let prunable = 0
  for (let idx = 0; idx < byTimeDesc.length; idx += 1) {
    const item = byTimeDesc[idx]
    if (item.is_current || item.is_previous || idx < safeKeep) {
      continue
    }
    prunable += 1
  }
  return prunable
}
