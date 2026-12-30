import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import type { FileItem, PreviewPayload } from '@/domain/models'
import { useSessionStore } from './sessionStore'

export interface BreadcrumbItem {
  id: string
  name: string
}

export type BrowserMode = 'drive' | 'recent' | 'starred' | 'trash' | 'search'
export type SortField = 'name' | 'updated_at' | 'size_bytes'
export type ViewLayout = 'list' | 'grid'

export const useDriveStore = defineStore('drive', () => {
  const session = useSessionStore()

  const mode = ref<BrowserMode>('drive')
  const currentDriveId = ref('')
  const breadcrumbs = ref<BreadcrumbItem[]>([])
  const files = ref<FileItem[]>([])
  const searchQuery = ref('')
  const sortField = ref<SortField>('name')
  const sortAsc = ref(true)
  const viewLayout = ref<ViewLayout>('list')
  const loading = ref(false)
  const error = ref('')
  const activePreview = ref<PreviewPayload | null>(null)
  const previewLoading = ref(false)

  const currentParentId = computed(() => {
    if (breadcrumbs.value.length === 0) return ''
    return breadcrumbs.value[breadcrumbs.value.length - 1].id
  })

  const sortedFiles = computed(() =>
    [...files.value].sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1
      let cmp = 0
      if (sortField.value === 'size_bytes') {
        cmp = (a.size_bytes || 0) - (b.size_bytes || 0)
      } else if (sortField.value === 'updated_at') {
        cmp = new Date(a.updated_at).getTime() - new Date(b.updated_at).getTime()
      } else {
        cmp = a.name.localeCompare(b.name, 'zh-Hant')
      }
      return sortAsc.value ? cmp : -cmp
    }),
  )

  function setSort(field: SortField) {
    if (sortField.value === field) {
      sortAsc.value = !sortAsc.value
    } else {
      sortField.value = field
      sortAsc.value = field === 'name'
    }
  }

  function toggleViewLayout() {
    viewLayout.value = viewLayout.value === 'list' ? 'grid' : 'list'
  }

  async function openDrive(driveId: string): Promise<void> {
    mode.value = 'drive'
    currentDriveId.value = driveId
    breadcrumbs.value = []
    await reloadCurrent()
  }

  async function openFolder(folder: FileItem): Promise<void> {
    if (!folder.is_dir) return
    mode.value = 'drive'
    if (folder.drive_id && folder.drive_id !== currentDriveId.value) {
      currentDriveId.value = folder.drive_id
    }
    breadcrumbs.value.push({ id: folder.id, name: folder.name })
    await reloadCurrent()
  }

  async function goUpFolder(): Promise<boolean> {
    if (mode.value === 'drive' && breadcrumbs.value.length > 0) {
      breadcrumbs.value.pop()
      await reloadCurrent()
      return true
    }
    return false
  }

  async function jumpToBreadcrumb(index: number): Promise<void> {
    mode.value = 'drive'
    if (index < 0) {
      breadcrumbs.value = []
    } else {
      breadcrumbs.value = breadcrumbs.value.slice(0, index + 1)
    }
    await reloadCurrent()
  }

  async function openSpecial(kind: 'recent' | 'starred' | 'trash'): Promise<void> {
    mode.value = kind
    breadcrumbs.value = []
    await reloadCurrent()
  }

  async function runSearch(query: string): Promise<void> {
    searchQuery.value = query
    if (!query.trim()) {
      if (currentDriveId.value) {
        mode.value = 'drive'
        await reloadCurrent()
      }
      return
    }
    mode.value = 'search'
    await reloadCurrent()
  }

  async function reloadCurrent(): Promise<void> {
    if (!session.isAuthenticated) return
    loading.value = true
    error.value = ''
    try {
      const client = session.getClient()
      if (mode.value === 'drive') {
        const targetDriveId = currentDriveId.value || session.drives[0]?.id || ''
        if (!targetDriveId) {
          files.value = []
          return
        }
        currentDriveId.value = targetDriveId
        files.value = await client.listFiles(targetDriveId, currentParentId.value)
      } else if (mode.value === 'search') {
        files.value = await client.searchFiles(searchQuery.value)
      } else {
        files.value = await client.listSpecialFiles(mode.value)
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : '載入檔案列表失敗'
    } finally {
      loading.value = false
    }
  }

  async function createFolder(name: string): Promise<void> {
    if (!currentDriveId.value) throw new Error('請先選擇硬碟')
    const client = session.getClient()
    await client.createFolder(currentDriveId.value, currentParentId.value, name)
    await reloadCurrent()
  }

  async function createTextFile(name: string, content = ''): Promise<FileItem> {
    if (!currentDriveId.value) throw new Error('請先選擇硬碟')
    const client = session.getClient()
    const created = await client.createTextFile(currentDriveId.value, currentParentId.value, name, content)
    await reloadCurrent()
    return created
  }

  async function copyItem(item: FileItem): Promise<void> {
    const client = session.getClient()
    await client.copyFile(item.id)
    await reloadCurrent()
  }

  async function renameItem(item: FileItem, newName: string): Promise<void> {
    const client = session.getClient()
    await client.updateFile(item.id, { name: newName.trim() })
    await reloadCurrent()
  }

  async function toggleStar(item: FileItem): Promise<void> {
    const client = session.getClient()
    await client.updateFile(item.id, { is_starred: !item.is_starred })
    await reloadCurrent()
  }

  async function deleteItem(item: FileItem, permanent = false): Promise<void> {
    const client = session.getClient()
    await client.deleteFile(item.id, permanent)
    await reloadCurrent()
  }

  async function batchTrashItems(fileIds: string[]): Promise<void> {
    if (fileIds.length === 0) return
    const client = session.getClient()
    await client.batchTrash(fileIds)
    await reloadCurrent()
  }

  async function getArchiveDownloadUrl(fileIds: string[], archiveName?: string): Promise<string> {
    const client = session.getClient()
    return client.createArchiveDownloadTicket(fileIds, archiveName)
  }

  async function restoreItem(item: FileItem): Promise<void> {
    const client = session.getClient()
    await client.restoreFile(item.id)
    await reloadCurrent()
  }

  async function openPreview(item: FileItem): Promise<void> {
    previewLoading.value = true
    error.value = ''
    try {
      const client = session.getClient()
      activePreview.value = await client.getFilePreview(item)
    } catch (err) {
      error.value = err instanceof Error ? err.message : '無法開啟檔案預覽'
    } finally {
      previewLoading.value = false
    }
  }

  async function savePreviewText(content: string): Promise<void> {
    if (!activePreview.value) return
    const client = session.getClient()
    const updated = await client.saveTextContent(activePreview.value.file.id, content)
    activePreview.value = {
      ...activePreview.value,
      file: updated,
      text: content,
    }
    await reloadCurrent()
  }

  function closePreview() {
    activePreview.value = null
  }

  async function shareItem(
    item: FileItem,
    options?: { password?: string; expiresInHours?: number; maxDownloads?: number },
  ): Promise<{ shareUrl: string; mode: 'native' | 'clipboard' }> {
    const client = session.getClient()
    const { shareUrl } = await client.createShare(item.id, options)
    const modeUsed = await session.bridge.share.shareLink(item.name, shareUrl, `分享 MyCloud 檔案：${item.name}`)
    return { shareUrl, mode: modeUsed }
  }

  async function getDownloadUrl(item: FileItem): Promise<string> {
    const client = session.getClient()
    const { url } = await client.createDownloadTicket(item.id, 'download')
    return url
  }

  function reset() {
    mode.value = 'drive'
    currentDriveId.value = ''
    breadcrumbs.value = []
    files.value = []
    searchQuery.value = ''
    loading.value = false
    error.value = ''
    activePreview.value = null
    previewLoading.value = false
  }

  return {
    reset,
    mode,
    currentDriveId,
    currentParentId,
    breadcrumbs,
    files,
    sortedFiles,
    searchQuery,
    sortField,
    sortAsc,
    viewLayout,
    loading,
    error,
    activePreview,
    previewLoading,
    setSort,
    toggleViewLayout,
    openDrive,
    openFolder,
    goUpFolder,
    jumpToBreadcrumb,
    openSpecial,
    runSearch,
    reloadCurrent,
    createFolder,
    createTextFile,
    copyItem,
    renameItem,
    toggleStar,
    deleteItem,
    batchTrashItems,
    getArchiveDownloadUrl,
    restoreItem,
    openPreview,
    savePreviewText,
    closePreview,
    shareItem,
    getDownloadUrl,
  }
})
