<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Folder,
  FileText,
  FileImage,
  FileVideo,
  FileArchive,
  File,
  Upload,
  FolderUp,
  FolderPlus,
  RefreshCw,
  Download,
  Eye,
  Star,
  Trash2,
  RotateCcw,
  Pencil,
  LayoutGrid,
  List,
  ChevronRight,
} from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI, formatBytes, type FileItem } from '../api/bridge'
import FilePreviewModal from '../components/FilePreviewModal.vue'

const store = useDesktopStore()
const viewMode = ref<'list' | 'grid'>('list')
const selectedFileId = ref('')
const contextMenu = ref<{ x: number; y: number; file: FileItem } | null>(null)
const previewFile = ref<FileItem | null>(null)

const previewableFiles = computed(() => store.files.filter((f) => !f.is_dir))
const previewIndex = computed(() =>
  previewFile.value ? previewableFiles.value.findIndex((f) => f.id === previewFile.value?.id) : -1,
)

function openPreview(item: FileItem) {
  if (item.is_dir) return
  previewFile.value = item
}

function previewStep(delta: number) {
  const nextIdx = previewIndex.value + delta
  if (nextIdx >= 0 && nextIdx < previewableFiles.value.length) {
    previewFile.value = previewableFiles.value[nextIdx]
    selectedFileId.value = previewFile.value.id
  }
}

function onSpaceKey(e: KeyboardEvent) {
  if (e.code !== 'Space') return
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return
  // 預覽開啟中時，空白鍵交由影片播放器等元件控制（使用 Esc 關閉預覽）
  if (previewFile.value) return
  const target = store.files.find((f) => f.id === selectedFileId.value && !f.is_dir)
  if (target) {
    e.preventDefault()
    openPreview(target)
  }
}

onMounted(() => window.addEventListener('keydown', onSpaceKey))
onUnmounted(() => window.removeEventListener('keydown', onSpaceKey))

const sectionTitle = computed(() => {
  switch (store.section) {
    case 'recent':
      return '最近使用'
    case 'starred':
      return '已加星號'
    case 'trash':
      return '垃圾桶'
    case 'search':
      return `搜尋結果：「${store.searchQuery}」`
    default:
      return store.activeDrive?.name || '我的雲端硬碟'
  }
})

function iconForFile(item: FileItem) {
  if (item.is_dir) return Folder
  const mime = (item.mime_type || '').toLowerCase()
  if (mime.startsWith('image/')) return FileImage
  if (mime.startsWith('video/')) return FileVideo
  if (mime.includes('zip') || mime.includes('tar') || mime.includes('rar')) return FileArchive
  if (mime.startsWith('text/') || mime.includes('json') || mime.includes('pdf')) return FileText
  return File
}

async function uploadFiles() {
  if (!store.selectedDriveId) return
  try {
    const paths = await desktopAPI.selectFiles('選擇要上傳至 MyCloud 的檔案')
    if (!paths || paths.length === 0) return
    const count = await desktopAPI.enqueueUploadFiles(store.selectedDriveId, store.currentParentId, paths)
    store.notify(`已將 ${count} 個檔案加入原生背景上傳佇列`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function uploadFolder() {
  if (!store.selectedDriveId) return
  try {
    const folder = await desktopAPI.selectFolder('選擇要上傳的本機資料夾')
    if (!folder) return
    const count = await desktopAPI.enqueueUploadFolder(store.selectedDriveId, store.currentParentId, folder)
    store.notify(`已建立遠端資料夾並加入 ${count} 個檔案至上傳佇列`, 'success')
    await store.loadCurrentFiles()
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function createFolder() {
  if (!store.selectedDriveId) return
  const name = window.prompt('請輸入新資料夾名稱：')
  if (!name?.trim()) return
  try {
    await desktopAPI.createFolder(store.selectedDriveId, store.currentParentId, name.trim())
    await store.loadCurrentFiles()
    store.notify(`已建立資料夾「${name.trim()}」`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function downloadItem(item: FileItem) {
  if (item.is_dir) return
  try {
    await desktopAPI.enqueueDownloadFile(item.drive_id, item.id, item.name, item.size_bytes)
    store.notify(`已加入背景下載佇列：${item.name}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function renameItem(item: FileItem) {
  const next = window.prompt('重新命名為：', item.name)
  if (!next?.trim() || next.trim() === item.name) return
  try {
    await desktopAPI.renameFile(item.id, next.trim())
    await store.loadCurrentFiles()
    store.notify('已重新命名', 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function toggleStar(item: FileItem) {
  try {
    await desktopAPI.toggleStar(item.id, !item.is_starred)
    await store.loadCurrentFiles()
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function deleteItem(item: FileItem, permanent: boolean) {
  const confirmText = permanent ? `確定要永久刪除「${item.name}」嗎？此操作無法復原。` : `確定要將「${item.name}」移至垃圾桶嗎？`
  if (!window.confirm(confirmText)) return
  try {
    await desktopAPI.deleteFile(item.id, permanent)
    await store.loadCurrentFiles()
    store.notify(permanent ? '已永久刪除' : '已移至垃圾桶', 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function restoreItem(item: FileItem) {
  try {
    await desktopAPI.restoreFile(item.id)
    await store.loadCurrentFiles()
    store.notify(`已還原「${item.name}」`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

function openContextMenu(e: MouseEvent, item: FileItem) {
  e.preventDefault()
  selectedFileId.value = item.id
  const menuW = 200
  const menuH = 260
  const x = Math.max(8, Math.min(e.clientX, window.innerWidth - menuW - 8))
  const y = Math.max(8, Math.min(e.clientY, window.innerHeight - menuH - 8))
  contextMenu.value = { x, y, file: item }
}

function closeContextMenu() {
  contextMenu.value = null
}

function onRowDoubleClick(item: FileItem) {
  if (item.is_dir) {
    store.enterFolder(item)
  } else {
    openPreview(item)
  }
}

function formatDate(iso: string): string {
  if (!iso) return ''
  return new Date(iso).toLocaleString('zh-TW', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}
</script>

<template>
  <div class="h-full flex flex-col" @click="closeContextMenu">
    <!-- 頂部工具列與麵包屑 -->
    <div class="px-5 py-3 border-b border-slate-200/80 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3 bg-white/70 dark:bg-slate-900/50">
      <div class="flex items-center gap-1.5 text-sm font-semibold min-w-0">
        <button
          @click="store.navigateBreadcrumb(-1)"
          class="hover:text-blue-600 dark:hover:text-blue-400 transition truncate"
        >
          {{ sectionTitle }}
        </button>
        <template v-if="store.section === 'drives'">
          <template v-for="(crumb, idx) in store.breadcrumbs" :key="crumb.id">
            <ChevronRight class="w-4 h-4 text-slate-400 shrink-0" />
            <button
              @click="store.navigateBreadcrumb(idx)"
              class="hover:text-blue-600 dark:hover:text-blue-400 transition truncate max-w-44"
            >
              {{ crumb.name }}
            </button>
          </template>
        </template>
      </div>

      <div class="flex items-center gap-2">
        <template v-if="store.section === 'drives'">
          <button
            @click="uploadFiles"
            class="px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium flex items-center gap-1.5 shadow-xs transition"
          >
            <Upload class="w-3.5 h-3.5" /> 上傳檔案
          </button>
          <button
            @click="uploadFolder"
            class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium flex items-center gap-1.5 transition"
          >
            <FolderUp class="w-3.5 h-3.5" /> 上傳資料夾
          </button>
          <button
            @click="createFolder"
            class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium flex items-center gap-1.5 transition"
          >
            <FolderPlus class="w-3.5 h-3.5" /> 新建資料夾
          </button>
        </template>

        <button
          @click="store.loadCurrentFiles()"
          class="p-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 transition"
          title="重新整理清單"
        >
          <RefreshCw :class="['w-3.5 h-3.5', store.filesLoading && 'animate-spin']" />
        </button>

        <div class="flex rounded-lg border border-slate-200 dark:border-slate-700 overflow-hidden">
          <button
            @click="viewMode = 'list'"
            :class="['p-1.5', viewMode === 'list' ? 'bg-slate-200 dark:bg-slate-700' : 'hover:bg-slate-100 dark:hover:bg-slate-800']"
            title="清單檢視"
          >
            <List class="w-3.5 h-3.5" />
          </button>
          <button
            @click="viewMode = 'grid'"
            :class="['p-1.5', viewMode === 'grid' ? 'bg-slate-200 dark:bg-slate-700' : 'hover:bg-slate-100 dark:hover:bg-slate-800']"
            title="格狀檢視"
          >
            <LayoutGrid class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
    </div>

    <!-- 錯誤提示 -->
    <div v-if="store.filesError" class="m-4 p-3 rounded-xl bg-red-50 dark:bg-red-950/50 border border-red-200 dark:border-red-900 text-xs text-red-700 dark:text-red-300">
      {{ store.filesError }}
    </div>

    <!-- 檔案清單內容區 -->
    <div class="flex-1 overflow-y-auto p-4">
      <div v-if="!store.filesLoading && store.files.length === 0" class="h-64 flex flex-col items-center justify-center text-slate-400">
        <Folder class="w-12 h-12 mb-3 opacity-40" />
        <div class="text-sm font-medium">此目錄目前沒有檔案</div>
        <div class="text-xs mt-1">點擊上方「上傳檔案」或「上傳資料夾」透過原生傳輸引擎上傳</div>
      </div>

      <!-- 清單模式 -->
      <table v-else-if="viewMode === 'list'" class="w-full text-left border-collapse">
        <thead>
          <tr class="text-[11px] font-semibold text-slate-400 border-b border-slate-200/80 dark:border-slate-800">
            <th class="py-2 px-3">名稱</th>
            <th class="py-2 px-3 w-28">大小</th>
            <th class="py-2 px-3 w-44">修改時間</th>
            <th class="py-2 px-3 w-36 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800/70 text-xs">
          <tr
            v-for="item in store.files"
            :key="item.id"
            @click="selectedFileId = item.id"
            @dblclick="onRowDoubleClick(item)"
            @contextmenu="openContextMenu($event, item)"
            :class="[
              'cursor-default transition group',
              selectedFileId === item.id
                ? 'bg-blue-50/90 dark:bg-blue-950/50'
                : 'hover:bg-slate-100/80 dark:hover:bg-slate-800/50',
            ]"
          >
            <td class="py-2.5 px-3">
              <div class="flex items-center gap-2.5 min-w-0">
                <component
                  :is="iconForFile(item)"
                  :class="['w-4 h-4 shrink-0', item.is_dir ? 'text-amber-500 fill-amber-500/20' : 'text-blue-500']"
                />
                <span class="font-medium truncate">{{ item.name }}</span>
                <Star v-if="item.is_starred" class="w-3 h-3 text-amber-400 fill-amber-400 shrink-0" />
              </div>
            </td>
            <td class="py-2.5 px-3 text-slate-500">{{ item.is_dir ? '—' : formatBytes(item.size_bytes) }}</td>
            <td class="py-2.5 px-3 text-slate-500">{{ formatDate(item.updated_at) }}</td>
            <td class="py-2.5 px-3 text-right">
              <div class="inline-flex items-center gap-1 opacity-75 group-hover:opacity-100">
                <button
                  v-if="!item.is_dir"
                  @click.stop="openPreview(item)"
                  class="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700"
                  title="快速預覽 (Space)"
                >
                  <Eye class="w-3.5 h-3.5" />
                </button>
                <button
                  v-if="!item.is_dir && store.section !== 'trash'"
                  @click.stop="downloadItem(item)"
                  class="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700"
                  title="下載至本機"
                >
                  <Download class="w-3.5 h-3.5" />
                </button>
                <button
                  v-if="store.section === 'trash'"
                  @click.stop="restoreItem(item)"
                  class="p-1.5 rounded hover:bg-emerald-100 dark:hover:bg-emerald-950 text-emerald-600"
                  title="還原檔案"
                >
                  <RotateCcw class="w-3.5 h-3.5" />
                </button>
                <button
                  v-else
                  @click.stop="toggleStar(item)"
                  class="p-1.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700"
                  title="切換星號"
                >
                  <Star :class="['w-3.5 h-3.5', item.is_starred && 'text-amber-400 fill-amber-400']" />
                </button>
                <button
                  @click.stop="deleteItem(item, store.section === 'trash')"
                  class="p-1.5 rounded hover:bg-red-100 dark:hover:bg-red-950 text-red-500"
                  :title="store.section === 'trash' ? '永久刪除' : '移至垃圾桶'"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>

      <!-- 格狀模式 -->
      <div v-else class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3">
        <div
          v-for="item in store.files"
          :key="item.id"
          @click="selectedFileId = item.id"
          @dblclick="onRowDoubleClick(item)"
          @contextmenu="openContextMenu($event, item)"
          :class="[
            'p-3.5 rounded-xl border transition cursor-default flex flex-col items-center text-center gap-2',
            selectedFileId === item.id
              ? 'border-blue-500 bg-blue-50/70 dark:bg-blue-950/40'
              : 'border-slate-200/80 dark:border-slate-800 bg-white dark:bg-slate-900 hover:border-blue-300',
          ]"
        >
          <component
            :is="iconForFile(item)"
            :class="['w-9 h-9', item.is_dir ? 'text-amber-500 fill-amber-500/20' : 'text-blue-500']"
          />
          <div class="text-xs font-medium truncate w-full" :title="item.name">{{ item.name }}</div>
          <div class="text-[10px] text-slate-400">{{ item.is_dir ? '資料夾' : formatBytes(item.size_bytes) }}</div>
        </div>
      </div>
    </div>

    <!-- 原生風格右鍵選單 -->
    <div
      v-if="contextMenu"
      :style="{ left: contextMenu.x + 'px', top: contextMenu.y + 'px' }"
      class="fixed z-50 w-44 rounded-xl bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 shadow-2xl py-1.5 text-xs"
      @click.stop
    >
      <button
        v-if="!contextMenu.file.is_dir"
        @click="openPreview(contextMenu.file); closeContextMenu()"
        class="w-full px-3 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-700 flex items-center gap-2"
      >
        <Eye class="w-3.5 h-3.5" /> 快速預覽 (Space)
      </button>
      <button
        v-if="!contextMenu.file.is_dir && store.section !== 'trash'"
        @click="downloadItem(contextMenu.file); closeContextMenu()"
        class="w-full px-3 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-700 flex items-center gap-2"
      >
        <Download class="w-3.5 h-3.5" /> 原生下載至本機
      </button>
      <button
        v-if="store.section !== 'trash'"
        @click="renameItem(contextMenu.file); closeContextMenu()"
        class="w-full px-3 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-700 flex items-center gap-2"
      >
        <Pencil class="w-3.5 h-3.5" /> 重新命名
      </button>
      <button
        v-if="store.section !== 'trash'"
        @click="toggleStar(contextMenu.file); closeContextMenu()"
        class="w-full px-3 py-2 text-left hover:bg-slate-100 dark:hover:bg-slate-700 flex items-center gap-2"
      >
        <Star class="w-3.5 h-3.5" /> {{ contextMenu.file.is_starred ? '取消星號' : '加入星號' }}
      </button>
      <button
        v-if="store.section === 'trash'"
        @click="restoreItem(contextMenu.file); closeContextMenu()"
        class="w-full px-3 py-2 text-left text-emerald-600 hover:bg-slate-100 dark:hover:bg-slate-700 flex items-center gap-2"
      >
        <RotateCcw class="w-3.5 h-3.5" /> 還原檔案
      </button>
      <div class="my-1 border-t border-slate-200 dark:border-slate-700" />
      <button
        @click="deleteItem(contextMenu.file, store.section === 'trash'); closeContextMenu()"
        class="w-full px-3 py-2 text-left text-red-600 hover:bg-red-50 dark:hover:bg-red-950/60 flex items-center gap-2"
      >
        <Trash2 class="w-3.5 h-3.5" /> {{ store.section === 'trash' ? '永久刪除' : '移至垃圾桶' }}
      </button>
    </div>

    <!-- 原生 Quick Look 檔案預覽視窗 -->
    <FilePreviewModal
      v-if="previewFile"
      :file="previewFile"
      :has-prev="previewIndex > 0"
      :has-next="previewIndex >= 0 && previewIndex < previewableFiles.length - 1"
      @close="previewFile = null"
      @prev="previewStep(-1)"
      @next="previewStep(1)"
      @saved="store.loadCurrentFiles()"
    />
  </div>
</template>
