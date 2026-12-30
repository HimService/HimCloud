<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import {
  Archive,
  ArrowUpDown,
  Camera,
  CheckSquare,
  ChevronRight,
  Copy,
  Download,
  File as FileIcon,
  FilePlus2,
  Folder,
  FolderPlus,
  History,
  LayoutGrid,
  List,
  MoreVertical,
  Pencil,
  RotateCcw,
  Search,
  Share2,
  Square,
  Star,
  Tag,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import type { FileItem, FileVersion } from '@/domain/models'
import { backNavigation } from '@/platform/backNavigation'
import { nativeTransfer } from '@/platform/nativeTransfer'
import { useDialogStore } from '@/stores/dialogStore'
import { useDriveStore, type SortField } from '@/stores/driveStore'
import { useSessionStore } from '@/stores/sessionStore'
import { useTransferStore } from '@/stores/transferStore'
import { formatBytes, formatDateTime } from '@/utils/format'

const session = useSessionStore()
const driveStore = useDriveStore()
const transferStore = useTransferStore()
const dialog = useDialogStore()

const searchInput = ref(driveStore.searchQuery)
const selectedItem = ref<FileItem | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)
const cameraInputRef = ref<HTMLInputElement | null>(null)
const toastMessage = ref('')

// 多選批次模式
const selectMode = ref(false)
const selectedIds = ref<string[]>([])

// 進階分享 Modal
const shareModalItem = ref<FileItem | null>(null)
const sharePassword = ref('')
const shareExpireHours = ref(0)
const shareMaxDownloads = ref(0)
const shareBusy = ref(false)

// 標籤管理 Modal
const tagModalItem = ref<FileItem | null>(null)
const itemTags = ref<string[]>([])
const newTagInput = ref('')

// 歷史版本 Modal
const versionModalItem = ref<FileItem | null>(null)
const itemVersions = ref<FileVersion[]>([])
const versionLoading = ref(false)

let unregisterBack: (() => void) | null = null

const modeTitle = computed(() => {
  if (driveStore.mode === 'recent') return '最近使用'
  if (driveStore.mode === 'starred') return '已加星號'
  if (driveStore.mode === 'trash') return '垃圾桶'
  if (driveStore.mode === 'search') return `搜尋：${driveStore.searchQuery}`
  const found = session.drives.find((d) => d.id === driveStore.currentDriveId)
  return found?.name || '我的檔案'
})

function showToast(msg: string) {
  toastMessage.value = msg
  setTimeout(() => {
    if (toastMessage.value === msg) toastMessage.value = ''
  }, 2800)
}

function toggleSelectId(id: string) {
  if (selectedIds.value.includes(id)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== id)
  } else {
    selectedIds.value = [...selectedIds.value, id]
  }
}

function exitSelectMode() {
  selectMode.value = false
  selectedIds.value = []
}

async function handleItemClick(item: FileItem) {
  if (selectMode.value) {
    toggleSelectId(item.id)
    return
  }
  if (item.is_dir) {
    await driveStore.openFolder(item)
  } else {
    await driveStore.openPreview(item)
  }
}

async function handleSearch() {
  await driveStore.runSearch(searchInput.value)
}

function cycleSort() {
  const order: SortField[] = ['name', 'updated_at', 'size_bytes']
  const next = order[(order.indexOf(driveStore.sortField) + 1) % order.length]
  driveStore.setSort(next)
  const labels: Record<SortField, string> = {
    name: '依名稱排序',
    updated_at: '依修改時間排序',
    size_bytes: '依檔案大小排序',
  }
  showToast(labels[next])
}

async function handleCreateFolder() {
  const name = await dialog.prompt({
    title: '新增資料夾',
    placeholder: '請輸入資料夾名稱',
    confirmText: '建立',
  })
  if (!name?.trim()) return
  try {
    await driveStore.createFolder(name)
    showToast('已建立資料夾')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '建立失敗')
  }
}

async function handleCreateTextFile() {
  const name = await dialog.prompt({
    title: '建立純文字／筆記檔',
    message: '建立後將自動開啟線上編輯器',
    placeholder: '例如 note.md',
    defaultValue: 'note.md',
    confirmText: '建立並編輯',
  })
  if (!name?.trim()) return
  try {
    const created = await driveStore.createTextFile(name, '')
    showToast('已建立純文字檔')
    await driveStore.openPreview(created)
  } catch (err) {
    showToast(err instanceof Error ? err.message : '建立文字檔失敗')
  }
}

async function handleFilesPicked(event: Event) {
  const input = event.target as HTMLInputElement
  const picked = Array.from(input.files ?? [])
  input.value = ''
  if (picked.length === 0) return
  const targetDriveId = driveStore.currentDriveId || session.drives[0]?.id
  if (!targetDriveId) {
    showToast('請先選擇目標硬碟')
    return
  }
  showToast(`開始上傳 ${picked.length} 個檔案...`)
  await transferStore.enqueueFiles(targetDriveId, driveStore.currentParentId, picked, () =>
    driveStore.reloadCurrent(),
  )
  const recentTasks = transferStore.tasks.slice(0, picked.length)
  const failed = recentTasks.find((t) => t.status === 'error')
  if (failed) {
    showToast(`上傳失敗：${failed.errorMessage || failed.fileName}`)
  } else {
    showToast(`已完成 ${picked.length} 個檔案上傳`)
  }
}

async function handleBatchTrash() {
  if (selectedIds.value.length === 0) return
  const ok = await dialog.confirm({
    title: '批次移至垃圾桶',
    message: `確定要將選取的 ${selectedIds.value.length} 個項目移至垃圾桶嗎？`,
    confirmText: '移至垃圾桶',
    danger: true,
  })
  if (!ok) return
  try {
    await driveStore.batchTrashItems(selectedIds.value)
    exitSelectMode()
    showToast('已批次移至垃圾桶')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '批次刪除失敗')
  }
}

async function handleBatchArchiveDownload() {
  if (selectedIds.value.length === 0) return
  try {
    const url = await driveStore.getArchiveDownloadUrl(selectedIds.value, 'mycloud-selected.zip')
    const mode = await nativeTransfer.downloadFile(url, 'mycloud-selected.zip', 'application/zip')
    exitSelectMode()
    showToast(mode === 'native' ? '已加入系統 ZIP 打包下載' : '已開始下載壓縮檔')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '打包下載失敗')
  }
}

async function handleRename(item: FileItem) {
  selectedItem.value = null
  const next = await dialog.prompt({
    title: '重新命名',
    placeholder: '輸入新名稱',
    defaultValue: item.name,
    confirmText: '儲存',
  })
  if (!next?.trim() || next.trim() === item.name) return
  await driveStore.renameItem(item, next)
  showToast('已更新名稱')
}

async function handleCopy(item: FileItem) {
  selectedItem.value = null
  try {
    await driveStore.copyItem(item)
    showToast('已複製檔案')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '複製失敗')
  }
}

async function handleToggleStar(item: FileItem) {
  selectedItem.value = null
  await driveStore.toggleStar(item)
  showToast(item.is_starred ? '已取消星號' : '已加入星號')
}

function openShareModal(item: FileItem) {
  selectedItem.value = null
  shareModalItem.value = item
  sharePassword.value = ''
  shareExpireHours.value = 0
  shareMaxDownloads.value = 0
}

async function submitShareModal() {
  if (!shareModalItem.value) return
  shareBusy.value = true
  try {
    const res = await driveStore.shareItem(shareModalItem.value, {
      password: sharePassword.value.trim(),
      expiresInHours: Number(shareExpireHours.value) || 0,
      maxDownloads: Number(shareMaxDownloads.value) || 0,
    })
    shareModalItem.value = null
    showToast(res.mode === 'clipboard' ? '分享連結已複製' : '已開啟系統分享面板')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '建立分享失敗')
  } finally {
    shareBusy.value = false
  }
}

async function openTagModal(item: FileItem) {
  selectedItem.value = null
  tagModalItem.value = item
  newTagInput.value = ''
  itemTags.value = []
  try {
    itemTags.value = await session.getClient().listFileTags(item.id)
  } catch {
    itemTags.value = []
  }
}

async function handleAddTag() {
  if (!tagModalItem.value || !newTagInput.value.trim()) return
  try {
    await session.getClient().addFileTag(tagModalItem.value.id, newTagInput.value)
    itemTags.value = await session.getClient().listFileTags(tagModalItem.value.id)
    newTagInput.value = ''
  } catch (err) {
    showToast(err instanceof Error ? err.message : '新增標籤失敗')
  }
}

async function handleRemoveTag(tag: string) {
  if (!tagModalItem.value) return
  try {
    await session.getClient().removeFileTag(tagModalItem.value.id, tag)
    itemTags.value = itemTags.value.filter((t) => t !== tag)
  } catch (err) {
    showToast(err instanceof Error ? err.message : '移除標籤失敗')
  }
}

async function openVersionModal(item: FileItem) {
  selectedItem.value = null
  versionModalItem.value = item
  itemVersions.value = []
  versionLoading.value = true
  try {
    itemVersions.value = await session.getClient().listFileVersions(item.id)
  } catch (err) {
    showToast(err instanceof Error ? err.message : '讀取歷史版本失敗')
  } finally {
    versionLoading.value = false
  }
}

async function handleRestoreVersion(ver: FileVersion) {
  if (!versionModalItem.value) return
  const ok = await dialog.confirm({
    title: '還原歷史版本',
    message: `確定要將「${versionModalItem.value.name}」還原至版本 v${ver.version_number} 嗎？`,
    confirmText: '確認還原',
  })
  if (!ok) return
  try {
    await session.getClient().restoreFileVersion(versionModalItem.value.id, ver.id)
    versionModalItem.value = null
    await driveStore.reloadCurrent()
    showToast(`已還原至版本 v${ver.version_number}`)
  } catch (err) {
    showToast(err instanceof Error ? err.message : '還原版本失敗')
  }
}

async function handleDownload(item: FileItem) {
  selectedItem.value = null
  try {
    const url = await driveStore.getDownloadUrl(item)
    const mode = await nativeTransfer.downloadFile(url, item.name, item.mime_type)
    showToast(mode === 'native' ? '已加入系統下載（請查看通知列）' : '已開始下載檔案')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '下載失敗')
  }
}

async function handleDelete(item: FileItem, permanent = false) {
  selectedItem.value = null
  const ok = await dialog.confirm({
    title: permanent ? '永久刪除' : '移至垃圾桶',
    message: permanent
      ? `確定要永久刪除「${item.name}」嗎？此操作無法復原。`
      : `確定要將「${item.name}」移至垃圾桶嗎？`,
    confirmText: permanent ? '永久刪除' : '移至垃圾桶',
    danger: true,
  })
  if (!ok) return
  await driveStore.deleteItem(item, permanent)
  showToast(permanent ? '已永久刪除' : '已移至垃圾桶')
}

async function handleRestore(item: FileItem) {
  selectedItem.value = null
  await driveStore.restoreItem(item)
  showToast('已還原檔案')
}

onMounted(async () => {
  // 註冊頁面級返回鍵攔截：關閉 Modal -> 退出多選 -> 返回上層資料夾
  unregisterBack = backNavigation.register(async () => {
    if (shareModalItem.value) {
      shareModalItem.value = null
      return true
    }
    if (tagModalItem.value) {
      tagModalItem.value = null
      return true
    }
    if (versionModalItem.value) {
      versionModalItem.value = null
      return true
    }
    if (selectedItem.value) {
      selectedItem.value = null
      return true
    }
    if (selectMode.value) {
      exitSelectMode()
      return true
    }
    if (await driveStore.goUpFolder()) {
      return true
    }
    return false
  })

  if (!driveStore.currentDriveId && session.drives.length > 0 && driveStore.mode === 'drive') {
    await driveStore.openDrive(session.drives[0].id)
  } else if (driveStore.files.length === 0) {
    await driveStore.reloadCurrent()
  }
})

onUnmounted(() => {
  unregisterBack?.()
})
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-3">
    <!-- 頂部標題與工具列 -->
    <header class="flex items-center justify-between gap-2 pt-2">
      <h1 class="text-lg font-bold truncate">{{ modeTitle }}</h1>
      <div class="flex items-center gap-1.5">
        <button
          type="button"
          class="p-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 disabled:opacity-50"
          :disabled="driveStore.loading"
          aria-label="重新整理"
          @click="driveStore.reloadCurrent()"
        >
          <RotateCcw class="w-4 h-4" :class="driveStore.loading ? 'animate-spin' : ''" />
        </button>
        <button
          type="button"
          class="p-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800"
          aria-label="切換排序"
          @click="cycleSort"
        >
          <ArrowUpDown class="w-4 h-4" />
        </button>
        <button
          type="button"
          class="p-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800"
          aria-label="切換列表或網格"
          @click="driveStore.toggleViewLayout()"
        >
          <LayoutGrid v-if="driveStore.viewLayout === 'list'" class="w-4 h-4" />
          <List v-else class="w-4 h-4" />
        </button>
        <button
          type="button"
          class="p-2 rounded-xl border"
          :class="
            selectMode
              ? 'bg-blue-600 text-white border-blue-600'
              : 'bg-white dark:bg-slate-900 border-slate-200 dark:border-slate-800'
          "
          aria-label="多選模式"
          @click="selectMode ? exitSelectMode() : (selectMode = true)"
        >
          <CheckSquare class="w-4 h-4" />
        </button>
      </div>
    </header>

    <!-- 硬碟寫入操作列 -->
    <div v-if="driveStore.mode === 'drive' && !selectMode" class="flex items-center gap-2 overflow-x-auto pb-0.5">
      <button
        type="button"
        class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-blue-600 text-white text-xs font-semibold"
        @click="fileInputRef?.click()"
      >
        <Upload class="w-3.5 h-3.5" /> 上傳檔案
      </button>
      <button
        type="button"
        class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs font-medium"
        @click="cameraInputRef?.click()"
      >
        <Camera class="w-3.5 h-3.5" /> 拍照
      </button>
      <button
        type="button"
        class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs font-medium"
        @click="handleCreateFolder"
      >
        <FolderPlus class="w-3.5 h-3.5" /> 新資料夾
      </button>
      <button
        type="button"
        class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-xs font-medium"
        @click="handleCreateTextFile"
      >
        <FilePlus2 class="w-3.5 h-3.5" /> 新筆記
      </button>
    </div>

    <!-- 多選批次操作列 -->
    <div
      v-if="selectMode"
      class="flex items-center justify-between gap-2 rounded-2xl bg-blue-50 dark:bg-blue-950/40 border border-blue-200 dark:border-blue-800 px-3.5 py-2.5"
    >
      <span class="text-xs font-semibold text-blue-700 dark:text-blue-300">
        已選取 {{ selectedIds.length }} 項
      </span>
      <div class="flex items-center gap-2">
        <button
          type="button"
          :disabled="selectedIds.length === 0"
          class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-blue-600 text-white text-xs font-medium disabled:opacity-40"
          @click="handleBatchArchiveDownload"
        >
          <Archive class="w-3.5 h-3.5" /> 打包下載
        </button>
        <button
          type="button"
          :disabled="selectedIds.length === 0"
          class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-red-600 text-white text-xs font-medium disabled:opacity-40"
          @click="handleBatchTrash"
        >
          <Trash2 class="w-3.5 h-3.5" /> 刪除
        </button>
      </div>
    </div>

    <!-- 隱藏檔案與相機選擇器 -->
    <input ref="fileInputRef" type="file" multiple class="hidden" @change="handleFilesPicked" />
    <input
      ref="cameraInputRef"
      type="file"
      accept="image/*,video/*"
      capture="environment"
      class="hidden"
      @change="handleFilesPicked"
    />

    <!-- 搜尋列（支援 FTS 全文檢索） -->
    <form class="relative" @submit.prevent="handleSearch">
      <Search class="w-4 h-4 text-slate-400 absolute left-3.5 top-3" />
      <input
        v-model="searchInput"
        type="search"
        placeholder="搜尋檔案名稱或標籤（FTS）..."
        class="w-full pl-10 pr-4 py-2.5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-sm focus:outline-none focus:border-blue-500"
      />
    </form>

    <!-- 麵包屑導覽 -->
    <div v-if="driveStore.mode === 'drive' && driveStore.breadcrumbs.length > 0" class="flex items-center gap-1 overflow-x-auto text-xs text-slate-500">
      <button type="button" class="shrink-0 hover:text-blue-600" @click="driveStore.jumpToBreadcrumb(-1)">
        根目錄
      </button>
      <template v-for="(crumb, idx) in driveStore.breadcrumbs" :key="crumb.id">
        <ChevronRight class="w-3.5 h-3.5 shrink-0" />
        <button type="button" class="shrink-0 hover:text-blue-600" @click="driveStore.jumpToBreadcrumb(idx)">
          {{ crumb.name }}
        </button>
      </template>
    </div>

    <div
      v-if="toastMessage"
      class="rounded-xl bg-slate-900 dark:bg-blue-600 text-white text-xs px-3 py-2 text-center"
    >
      {{ toastMessage }}
    </div>

    <div v-if="driveStore.error" class="rounded-xl bg-red-50 dark:bg-red-950/40 text-red-600 dark:text-red-400 text-xs p-3">
      {{ driveStore.error }}
    </div>

    <!-- 檔案列表／網格 -->
    <div v-if="driveStore.loading" class="py-12 text-center text-xs text-slate-400">載入檔案列表中...</div>
    <div v-else-if="driveStore.sortedFiles.length === 0" class="py-12 text-center text-xs text-slate-400">
      此目錄目前沒有檔案
    </div>

    <!-- 網格視圖 -->
    <div v-else-if="driveStore.viewLayout === 'grid'" class="grid grid-cols-2 gap-2.5">
      <div
        v-for="item in driveStore.sortedFiles"
        :key="item.id"
        class="relative rounded-2xl bg-white dark:bg-slate-900 border p-3 flex flex-col gap-2"
        :class="
          selectedIds.includes(item.id)
            ? 'border-blue-500 bg-blue-50/40 dark:bg-blue-950/30'
            : 'border-slate-200/80 dark:border-slate-800'
        "
      >
        <button type="button" class="text-left space-y-2" @click="handleItemClick(item)">
          <div class="flex items-center justify-between">
            <div
              class="w-10 h-10 rounded-xl flex items-center justify-center"
              :class="
                item.is_dir
                  ? 'bg-amber-100 text-amber-600 dark:bg-amber-950/60 dark:text-amber-300'
                  : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
              "
            >
              <Folder v-if="item.is_dir" class="w-5 h-5" />
              <FileIcon v-else class="w-5 h-5" />
            </div>
            <CheckSquare v-if="selectMode && selectedIds.includes(item.id)" class="w-4 h-4 text-blue-600" />
            <Square v-else-if="selectMode" class="w-4 h-4 text-slate-400" />
          </div>
          <p class="text-xs font-semibold truncate">{{ item.name }}</p>
          <p class="text-[10px] text-slate-400">{{ item.is_dir ? '資料夾' : formatBytes(item.size_bytes) }}</p>
        </button>
        <button
          v-if="!selectMode"
          type="button"
          class="absolute top-2.5 right-2 p-1.5 rounded-lg text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
          aria-label="更多操作"
          @click="selectedItem = item"
        >
          <MoreVertical class="w-4 h-4" />
        </button>
      </div>
    </div>

    <!-- 列表視圖 -->
    <ul v-else class="space-y-2">
      <li
        v-for="item in driveStore.sortedFiles"
        :key="item.id"
        class="flex items-center gap-3 p-3 rounded-2xl bg-white dark:bg-slate-900 border"
        :class="
          selectedIds.includes(item.id)
            ? 'border-blue-500 bg-blue-50/40 dark:bg-blue-950/30'
            : 'border-slate-200/80 dark:border-slate-800'
        "
      >
        <button
          type="button"
          class="flex-1 min-w-0 flex items-center gap-3 text-left"
          @click="handleItemClick(item)"
        >
          <template v-if="selectMode">
            <CheckSquare v-if="selectedIds.includes(item.id)" class="w-5 h-5 text-blue-600 shrink-0" />
            <Square v-else class="w-5 h-5 text-slate-400 shrink-0" />
          </template>
          <div
            class="w-10 h-10 rounded-xl flex items-center justify-center shrink-0"
            :class="
              item.is_dir
                ? 'bg-amber-100 text-amber-600 dark:bg-amber-950/60 dark:text-amber-300'
                : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
            "
          >
            <Folder v-if="item.is_dir" class="w-5 h-5" />
            <FileIcon v-else class="w-5 h-5" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1.5">
              <p class="text-sm font-medium truncate">{{ item.name }}</p>
              <Star v-if="item.is_starred" class="w-3.5 h-3.5 text-amber-500 fill-amber-500 shrink-0" />
            </div>
            <p class="text-[11px] text-slate-400 mt-0.5">
              {{ item.is_dir ? '資料夾' : formatBytes(item.size_bytes) }} · {{ formatDateTime(item.updated_at) }}
            </p>
          </div>
        </button>

        <button
          v-if="!selectMode"
          type="button"
          class="p-2 rounded-xl text-slate-400 hover:bg-slate-100 dark:hover:bg-slate-800"
          aria-label="更多操作"
          @click="selectedItem = item"
        >
          <MoreVertical class="w-4 h-4" />
        </button>
      </li>
    </ul>

    <!-- 檔案操作 Bottom Sheet -->
    <div
      v-if="selectedItem"
      class="fixed inset-0 z-40 bg-black/50 flex items-end justify-center"
      @click.self="selectedItem = null"
    >
      <div class="w-full max-w-lg rounded-t-3xl bg-white dark:bg-slate-900 p-5 safe-bottom space-y-1 max-h-[82vh] overflow-y-auto">
        <p class="text-sm font-bold truncate pb-2 border-b border-slate-200 dark:border-slate-800">
          {{ selectedItem.name }}
        </p>

        <template v-if="selectedItem.is_trashed">
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-3 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="handleRestore(selectedItem)"
          >
            <RotateCcw class="w-4 h-4 text-emerald-500" /> 還原檔案
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-3 rounded-xl hover:bg-red-50 dark:hover:bg-red-950/40 text-sm text-red-600"
            @click="handleDelete(selectedItem, true)"
          >
            <Trash2 class="w-4 h-4" /> 永久刪除
          </button>
        </template>

        <template v-else>
          <button
            v-if="!selectedItem.is_dir"
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="handleDownload(selectedItem)"
          >
            <Download class="w-4 h-4 text-blue-500" /> 下載檔案
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="openShareModal(selectedItem)"
          >
            <Share2 class="w-4 h-4 text-indigo-500" /> 建立公開分享（可設密碼／期限）
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="openTagModal(selectedItem)"
          >
            <Tag class="w-4 h-4 text-emerald-500" /> 管理檔案標籤
          </button>
          <button
            v-if="!selectedItem.is_dir"
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="openVersionModal(selectedItem)"
          >
            <History class="w-4 h-4 text-violet-500" /> 歷史版本與還原
          </button>
          <button
            v-if="!selectedItem.is_dir"
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="handleCopy(selectedItem)"
          >
            <Copy class="w-4 h-4 text-cyan-500" /> 複製檔案副本
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="handleToggleStar(selectedItem)"
          >
            <Star class="w-4 h-4 text-amber-500" />
            {{ selectedItem.is_starred ? '取消星號' : '加入星號' }}
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-slate-100 dark:hover:bg-slate-800 text-sm"
            @click="handleRename(selectedItem)"
          >
            <Pencil class="w-4 h-4 text-slate-500" /> 重新命名
          </button>
          <button
            type="button"
            class="w-full flex items-center gap-3 px-3 py-2.5 rounded-xl hover:bg-red-50 dark:hover:bg-red-950/40 text-sm text-red-600"
            @click="handleDelete(selectedItem, false)"
          >
            <Trash2 class="w-4 h-4" /> 移至垃圾桶
          </button>
        </template>
      </div>
    </div>

    <!-- 進階分享設定 Modal -->
    <div
      v-if="shareModalItem"
      class="fixed inset-0 z-40 bg-black/50 flex items-end justify-center"
      @click.self="shareModalItem = null"
    >
      <form
        class="w-full max-w-lg rounded-t-3xl bg-white dark:bg-slate-900 p-5 safe-bottom space-y-3.5"
        @submit.prevent="submitShareModal"
      >
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-bold truncate">建立公開分享：{{ shareModalItem.name }}</h3>
          <button type="button" @click="shareModalItem = null"><X class="w-4 h-4 text-slate-400" /></button>
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">存取密碼（選填，留空代表公開免密碼）</label>
          <input
            v-model="sharePassword"
            type="text"
            placeholder="例如 2026"
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
          />
        </div>
        <div class="grid grid-cols-2 gap-3">
          <div>
            <label class="block text-xs text-slate-500 mb-1">有效期限（小時，0=永久）</label>
            <input
              v-model.number="shareExpireHours"
              type="number"
              min="0"
              class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
            />
          </div>
          <div>
            <label class="block text-xs text-slate-500 mb-1">下載次數上限（0=不限）</label>
            <input
              v-model.number="shareMaxDownloads"
              type="number"
              min="0"
              class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
            />
          </div>
        </div>
        <button
          type="submit"
          :disabled="shareBusy"
          class="w-full py-3 rounded-xl bg-blue-600 text-white text-sm font-semibold disabled:opacity-50"
        >
          {{ shareBusy ? '建立中...' : '建立並立即分享' }}
        </button>
      </form>
    </div>

    <!-- 檔案標籤管理 Modal -->
    <div
      v-if="tagModalItem"
      class="fixed inset-0 z-40 bg-black/50 flex items-end justify-center"
      @click.self="tagModalItem = null"
    >
      <div class="w-full max-w-lg rounded-t-3xl bg-white dark:bg-slate-900 p-5 safe-bottom space-y-3.5">
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-bold truncate">檔案標籤：{{ tagModalItem.name }}</h3>
          <button type="button" @click="tagModalItem = null"><X class="w-4 h-4 text-slate-400" /></button>
        </div>
        <div class="flex flex-wrap gap-2">
          <span
            v-for="tag in itemTags"
            :key="tag"
            class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-blue-100 dark:bg-blue-950 text-blue-700 dark:text-blue-300 text-xs font-medium"
          >
            #{{ tag }}
            <button type="button" @click="handleRemoveTag(tag)"><X class="w-3 h-3" /></button>
          </span>
          <span v-if="itemTags.length === 0" class="text-xs text-slate-400">尚未設定任何標籤</span>
        </div>
        <form class="flex gap-2" @submit.prevent="handleAddTag">
          <input
            v-model="newTagInput"
            type="text"
            placeholder="輸入新標籤（例如：重要、報帳）"
            class="flex-1 px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
          />
          <button type="submit" class="px-4 py-2 rounded-xl bg-blue-600 text-white text-xs font-semibold">
            新增
          </button>
        </form>
      </div>
    </div>

    <!-- 歷史版本 Modal -->
    <div
      v-if="versionModalItem"
      class="fixed inset-0 z-40 bg-black/50 flex items-end justify-center"
      @click.self="versionModalItem = null"
    >
      <div class="w-full max-w-lg rounded-t-3xl bg-white dark:bg-slate-900 p-5 safe-bottom space-y-3 max-h-[75vh] overflow-y-auto">
        <div class="flex items-center justify-between">
          <h3 class="text-sm font-bold truncate">歷史版本：{{ versionModalItem.name }}</h3>
          <button type="button" @click="versionModalItem = null"><X class="w-4 h-4 text-slate-400" /></button>
        </div>
        <div v-if="versionLoading" class="py-6 text-center text-xs text-slate-400">讀取歷史版本中...</div>
        <div v-else-if="itemVersions.length === 0" class="py-6 text-center text-xs text-slate-400">
          目前尚無舊版本紀錄
        </div>
        <ul v-else class="divide-y divide-slate-200 dark:divide-slate-800">
          <li v-for="ver in itemVersions" :key="ver.id" class="py-2.5 flex items-center justify-between gap-2">
            <div>
              <p class="text-xs font-semibold">版本 v{{ ver.version_number }}</p>
              <p class="text-[11px] text-slate-400">
                {{ formatBytes(ver.size_bytes) }} · {{ formatDateTime(ver.created_at) }}
              </p>
            </div>
            <button
              type="button"
              class="px-3 py-1.5 rounded-lg bg-blue-50 dark:bg-blue-950/60 text-blue-600 dark:text-blue-300 text-xs font-semibold"
              @click="handleRestoreVersion(ver)"
            >
              還原
            </button>
          </li>
        </ul>
      </div>
    </div>
  </div>
</template>
