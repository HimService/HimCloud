// 資料夾上傳前處理與受控併發工具模組
// 將資料夾結構建立與同名衝突檢查改為分層併發，並提供即時進度回報，避免正式環境高延遲下介面長時間無反應

export const DEFAULT_FOLDER_CONCURRENCY = 6
export const DEFAULT_CONFLICT_CHECK_CONCURRENCY = 6

export interface EnsureFolderHierarchyOptions {
  rootParentId: string
  relativePaths: string[]
  createFolder: (parentId: string, name: string) => Promise<string>
  concurrency?: number
  onProgress?: (createdFolders: number, totalFolders: number) => void
  onTopLevelReady?: () => void
}

/**
 * 萃取相對路徑的父層目錄（正規化斜線並去除頭尾多餘斜線）。
 * 若為根目錄檔案則回傳空字串。
 */
export function extractParentDir(relativePath: string): string {
  const normalized = relativePath.replace(/\\/g, '/').replace(/^\/+|\/+$/g, '')
  const lastSlash = normalized.lastIndexOf('/')
  return lastSlash >= 0 ? normalized.slice(0, lastSlash) : ''
}

/**
 * 從檔案相對路徑清單中去重所有需要建立的目錄，並依層級深度（depth 1, 2, ...）分組。
 * 同層級的兄弟資料夾彼此無依賴關係，可安全並行建立以大幅縮短高延遲環境的等待時間。
 */
export function collectUniqueFolderLevels(relativePaths: string[]): string[][] {
  const levelSets = new Map<number, Set<string>>()
  let maxDepth = 0

  for (const relPath of relativePaths) {
    const dirPart = extractParentDir(relPath)
    if (!dirPart) continue
    const segments = dirPart.split('/').filter(Boolean)
    let accumulated = ''
    for (let i = 0; i < segments.length; i++) {
      accumulated = accumulated ? `${accumulated}/${segments[i]}` : segments[i]
      const depth = i + 1
      if (depth > maxDepth) maxDepth = depth
      let set = levelSets.get(depth)
      if (!set) {
        set = new Set<string>()
        levelSets.set(depth, set)
      }
      set.add(accumulated)
    }
  }

  const levels: string[][] = []
  for (let depth = 1; depth <= maxDepth; depth++) {
    const entries = levelSets.get(depth)
    if (entries && entries.size > 0) {
      levels.push(Array.from(entries).sort())
    }
  }
  return levels
}

/**
 * 以受控併發度執行非同步工作清單；任一任務失敗時停止派發後續新任務並拋出首個錯誤。
 */
export async function runWithConcurrency<T>(
  items: T[],
  concurrency: number,
  worker: (item: T, index: number) => Promise<void>,
): Promise<void> {
  if (items.length === 0) return
  const workerCount = Math.max(1, Math.min(concurrency, items.length))
  let nextIndex = 0
  let firstError: unknown = null

  const runWorker = async () => {
    while (firstError === null) {
      const current = nextIndex++
      if (current >= items.length) return
      try {
        await worker(items[current], current)
      } catch (err) {
        if (firstError === null) {
          firstError = err
        }
        return
      }
    }
  }

  await Promise.all(Array.from({ length: workerCount }, () => runWorker()))
  if (firstError !== null) {
    throw firstError
  }
}

/**
 * 依層級併發建立遠端資料夾結構，並回傳「相對目錄路徑 -> 遠端資料夾 ID」對照表。
 * 第一層目錄建立完畢後即觸發 onTopLevelReady，讓清單可非同步刷新而不阻塞檔案排隊。
 */
export async function ensureFolderHierarchy(
  options: EnsureFolderHierarchyOptions,
): Promise<Map<string, string>> {
  const folderCache = new Map<string, string>()
  folderCache.set('', options.rootParentId)

  const levels = collectUniqueFolderLevels(options.relativePaths)
  const totalFolders = levels.reduce((sum, level) => sum + level.length, 0)
  const concurrency = options.concurrency ?? DEFAULT_FOLDER_CONCURRENCY
  let createdFolders = 0

  options.onProgress?.(0, totalFolders)

  for (let levelIdx = 0; levelIdx < levels.length; levelIdx++) {
    const levelPaths = levels[levelIdx]
    await runWithConcurrency(levelPaths, concurrency, async (fullPath) => {
      const lastSlash = fullPath.lastIndexOf('/')
      const parentPath = lastSlash >= 0 ? fullPath.slice(0, lastSlash) : ''
      const folderName = lastSlash >= 0 ? fullPath.slice(lastSlash + 1) : fullPath
      const parentId = folderCache.get(parentPath)
      if (parentId === undefined) {
        throw new Error(`找不到父層資料夾 ID：${parentPath}`)
      }
      const createdId = await options.createFolder(parentId, folderName)
      folderCache.set(fullPath, createdId)
      createdFolders += 1
      options.onProgress?.(createdFolders, totalFolders)
    })

    if (levelIdx === 0) {
      options.onTopLevelReady?.()
    }
  }

  return folderCache
}
