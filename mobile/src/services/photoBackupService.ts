import { MOBILE_CONFIG } from '@/config/constants'
import type { BackupLedgerEntry, NetworkSnapshot } from '@/domain/models'
import type { StorageAdapter } from '@/platform/interfaces'
import { computeBlobSha256 } from '@/utils/format'
import type { MyCloudApiClient } from './apiClient'
import { uploadFileChunked, type UploadResult } from './uploadService'

export interface PhotoBackupCandidate {
  file: File
  fingerprint: string
}

export interface PhotoBackupSummary {
  totalSelected: number
  uploadedCount: number
  instantHitCount: number
  skippedDuplicateCount: number
  failedCount: number
  errors: Array<{ fileName: string; message: string }>
}

/**
 * 產生相片本機快速指紋（檔名 + 大小 + 最後修改時間），用於快速跳過已備份檔案。
 */
export function buildPhotoFingerprint(file: Pick<File, 'name' | 'size' | 'lastModified'>): string {
  return `${file.name}::${file.size}::${file.lastModified}`
}

/**
 * 檢查目前網路狀態是否允許執行相簿備份。
 */
export function canRunPhotoBackup(network: NetworkSnapshot, wifiOnly: boolean): { allowed: boolean; reason?: string } {
  if (!network.connected || network.connectionType === 'none') {
    return { allowed: false, reason: '目前處於離線狀態，無法進行相簿備份' }
  }
  if (wifiOnly && network.connectionType === 'cellular') {
    return { allowed: false, reason: '已啟用「僅限 Wi-Fi 備份」，目前為行動網路，已暫停上傳' }
  }
  return { allowed: true }
}

/**
 * 手機相簿去重備份服務：
 * - 透過本機備份帳本（指紋 + SHA-256）避免重複上傳相同相片
 * - 自動在指定硬碟建立或重用相簿備份資料夾（預設 MobileBackup）
 */
export class PhotoBackupService {
  private readonly storage: StorageAdapter

  constructor(storage: StorageAdapter) {
    this.storage = storage
  }

  async loadLedger(): Promise<BackupLedgerEntry[]> {
    const raw = await this.storage.get(MOBILE_CONFIG.STORAGE_KEYS.BACKUP_LEDGER)
    if (!raw) return []
    try {
      const parsed = JSON.parse(raw)
      return Array.isArray(parsed) ? (parsed as BackupLedgerEntry[]) : []
    } catch {
      return []
    }
  }

  async saveLedger(entries: BackupLedgerEntry[]): Promise<void> {
    await this.storage.set(MOBILE_CONFIG.STORAGE_KEYS.BACKUP_LEDGER, JSON.stringify(entries))
  }

  async clearLedger(): Promise<void> {
    await this.storage.remove(MOBILE_CONFIG.STORAGE_KEYS.BACKUP_LEDGER)
  }

  /**
   * 確保目標硬碟根目錄存在指定的相簿備份資料夾並回傳資料夾 ID。
   */
  async ensureBackupFolder(client: MyCloudApiClient, driveId: string, folderName: string): Promise<string> {
    const safeName = folderName.trim() || 'MobileBackup'
    const rootItems = await client.listFiles(driveId, '')
    const existing = rootItems.find((item) => item.is_dir && item.name === safeName && !item.is_trashed)
    if (existing) {
      return existing.id
    }
    const created = await client.createFolder(driveId, '', safeName)
    return created.id
  }

  /**
   * 執行批次相簿去重備份。
   */
  async backupFiles(params: {
    client: MyCloudApiClient
    driveId: string
    folderName: string
    files: File[]
    network: NetworkSnapshot
    wifiOnly: boolean
    chunkSizeBytes?: number
    signal?: AbortSignal
    onItemProgress?: (index: number, total: number, fileName: string, status: string) => void
    uploader?: (client: MyCloudApiClient, file: File, parentId: string) => Promise<UploadResult>
  }): Promise<PhotoBackupSummary> {
    const guard = canRunPhotoBackup(params.network, params.wifiOnly)
    if (!guard.allowed) {
      throw new Error(guard.reason)
    }

    const ledger = await this.loadLedger()
    const knownFingerprints = new Set(
      ledger.filter((e) => e.driveId === params.driveId).map((e) => e.fingerprint),
    )
    const knownHashes = new Set(
      ledger.filter((e) => e.driveId === params.driveId).map((e) => e.sha256),
    )

    const summary: PhotoBackupSummary = {
      totalSelected: params.files.length,
      uploadedCount: 0,
      instantHitCount: 0,
      skippedDuplicateCount: 0,
      failedCount: 0,
      errors: [],
    }

    if (params.files.length === 0) {
      return summary
    }

    const targetFolderId = await this.ensureBackupFolder(params.client, params.driveId, params.folderName)

    for (let i = 0; i < params.files.length; i++) {
      if (params.signal?.aborted) break
      const file = params.files[i]
      const fingerprint = buildPhotoFingerprint(file)

      if (knownFingerprints.has(fingerprint)) {
        summary.skippedDuplicateCount++
        params.onItemProgress?.(i + 1, params.files.length, file.name, 'skipped')
        continue
      }

      try {
        const sha256 = await computeBlobSha256(file)
        if (knownHashes.has(sha256)) {
          summary.skippedDuplicateCount++
          knownFingerprints.add(fingerprint)
          ledger.push({
            fingerprint,
            sha256,
            fileName: file.name,
            sizeBytes: file.size,
            driveId: params.driveId,
            remoteFileId: '',
            backedUpAt: new Date().toISOString(),
          })
          params.onItemProgress?.(i + 1, params.files.length, file.name, 'skipped')
          continue
        }

        params.onItemProgress?.(i + 1, params.files.length, file.name, 'uploading')
        const result = params.uploader
          ? await params.uploader(params.client, file, targetFolderId)
          : await uploadFileChunked(params.client, {
              driveId: params.driveId,
              parentId: targetFolderId,
              file,
              fileName: file.name,
              mimeType: file.type,
              chunkSizeBytes: params.chunkSizeBytes,
              conflictAction: 'keep_both',
              signal: params.signal,
            })

        summary.uploadedCount++
        if (result.instantHit) {
          summary.instantHitCount++
        }
        knownFingerprints.add(fingerprint)
        knownHashes.add(result.sha256)
        ledger.push({
          fingerprint,
          sha256: result.sha256,
          fileName: file.name,
          sizeBytes: file.size,
          driveId: params.driveId,
          remoteFileId: result.fileId,
          backedUpAt: new Date().toISOString(),
        })
        await this.saveLedger(ledger)
        params.onItemProgress?.(i + 1, params.files.length, file.name, 'done')
      } catch (err) {
        summary.failedCount++
        summary.errors.push({
          fileName: file.name,
          message: err instanceof Error ? err.message : '未知上傳錯誤',
        })
        params.onItemProgress?.(i + 1, params.files.length, file.name, 'error')
      }
    }

    await this.saveLedger(ledger)
    return summary
  }
}
