// 使用 IndexedDB 持久化未完成的分片上傳工作，確保重整或關閉瀏覽器後重選原檔即可無縫續傳。

const DB_NAME = 'mycloud_transfers'
const STORE_NAME = 'sessions'

export interface PersistedUpload {
  fingerprint: string
  owner?: string
  driveId?: string
  parentId?: string
  originalName?: string
  fileName?: string
  size?: number
  modified?: number
  conflictAction?: 'replace' | 'keep_both'
  confirmedBytes?: number
  uploadId: string
  nodeBaseUrl: string
  chunkSize: number
  totalChunks: number
  updatedAt: number
}

let connection: Promise<IDBDatabase> | undefined
function openDB(): Promise<IDBDatabase> {
  return connection ??= new Promise<IDBDatabase>((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1)
    req.onupgradeneeded = () => {
      if (!req.result.objectStoreNames.contains(STORE_NAME)) {
        req.result.createObjectStore(STORE_NAME, { keyPath: 'fingerprint' })
      }
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => { connection = undefined; reject(req.error) }
  })
}

export function makeFileFingerprint(driveId: string, parentId: string, file: File): string {
  return `${driveId}:${parentId}:${file.name}:${file.size}:${file.lastModified}`
}

export async function savePersistedUpload(entry: PersistedUpload): Promise<void> {
  try {
    const db = await openDB()
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).put(entry)
      tx.oncomplete = () => resolve()
      tx.onerror = () => reject(tx.error)
    })
  } catch {
    // 忽略無痕模式或禁用 IndexedDB 環境
  }
}

export async function listPersistedUploads(): Promise<PersistedUpload[]> {
  try {
    const db = await openDB()
    return await new Promise<PersistedUpload[]>((resolve, reject) => {
      const req = db.transaction(STORE_NAME).objectStore(STORE_NAME).getAll()
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => reject(req.error)
    })
  } catch {
    return []
  }
}

export async function removePersistedUpload(fingerprint: string): Promise<void> {
  try {
    const db = await openDB()
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE_NAME, 'readwrite')
      tx.objectStore(STORE_NAME).delete(fingerprint)
      tx.oncomplete = () => resolve()
      tx.onerror = () => reject(tx.error)
    })
  } catch {
    // 忽略
  }
}
