import { describe, expect, it } from 'vitest'
import type { StorageAdapter } from '@/platform/interfaces'
import { MyCloudApiClient } from '@/services/apiClient'
import { canRunPhotoBackup, PhotoBackupService } from '@/services/photoBackupService'
import { computeBlobSha256 } from '@/utils/format'

class MemoryStorage implements StorageAdapter {
  private readonly map = new Map<string, string>()
  async get(key: string): Promise<string | null> {
    return this.map.get(key) ?? null
  }
  async set(key: string, value: string): Promise<void> {
    this.map.set(key, value)
  }
  async remove(key: string): Promise<void> {
    this.map.delete(key)
  }
}

describe('PhotoBackupService 相簿去重備份服務', () => {
  it('應正確套用離線與僅限 Wi-Fi 備份規則', () => {
    expect(canRunPhotoBackup({ connected: false, connectionType: 'none' }, true).allowed).toBe(false)
    expect(canRunPhotoBackup({ connected: true, connectionType: 'cellular' }, true).allowed).toBe(false)
    expect(canRunPhotoBackup({ connected: true, connectionType: 'cellular' }, false).allowed).toBe(true)
    expect(canRunPhotoBackup({ connected: true, connectionType: 'wifi' }, true).allowed).toBe(true)
  })

  it('應自動建立備份資料夾並依指紋與 SHA-256 跳過重複媒體', async () => {
    const storage = new MemoryStorage()
    const svc = new PhotoBackupService(storage)

    let createdFolderCount = 0
    const mockFetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url.includes('/drives/drv-1/files') && (init?.method ?? 'GET') === 'GET') {
        return new Response(JSON.stringify({ files: [] }), { status: 200 })
      }
      if (url.endsWith('/api/v1/folders') && init?.method === 'POST') {
        createdFolderCount++
        return new Response(
          JSON.stringify({
            file: {
              id: 'folder-backup-1',
              drive_id: 'drv-1',
              parent_id: '',
              name: 'MobileBackup',
              is_dir: true,
              mime_type: '',
              size_bytes: 0,
              version_count: 0,
              is_starred: false,
              is_trashed: false,
              updated_at: new Date().toISOString(),
            },
          }),
          { status: 201 },
        )
      }
      return new Response('not found', { status: 404 })
    }

    const client = new MyCloudApiClient({
      baseUrl: 'https://cloud.example.com',
      apiKey: 'mc_test',
      fetchFn: mockFetch,
    })

    const photoA = new File(['same-photo-bytes'], 'IMG_001.jpg', {
      type: 'image/jpeg',
      lastModified: 1700000000000,
    })
    // 檔名不同但內容完全相同，應由 SHA-256 去重攔截
    const photoDuplicateContent = new File(['same-photo-bytes'], 'IMG_001_copy.jpg', {
      type: 'image/jpeg',
      lastModified: 1700000005000,
    })

    let uploadedCalls = 0
    const summary = await svc.backupFiles({
      client,
      driveId: 'drv-1',
      folderName: 'MobileBackup',
      files: [photoA, photoDuplicateContent],
      network: { connected: true, connectionType: 'wifi' },
      wifiOnly: true,
      uploader: async (_c, file) => {
        uploadedCalls++
        return {
          fileId: `remote-${file.name}`,
          sha256: await computeBlobSha256(file),
          instantHit: false,
        }
      },
    })

    expect(createdFolderCount).toBe(1)
    expect(uploadedCalls).toBe(1)
    expect(summary.totalSelected).toBe(2)
    expect(summary.uploadedCount).toBe(1)
    expect(summary.skippedDuplicateCount).toBe(1)
    expect(summary.failedCount).toBe(0)
  })
})
