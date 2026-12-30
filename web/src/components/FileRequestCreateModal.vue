<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-[90] bg-slate-950/60 backdrop-blur-[1px] flex items-center justify-center p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="create-request-modal-title"
      @click.self="handleClose"
    >
      <div class="w-full max-w-xl rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-2xl overflow-hidden flex flex-col max-h-[88vh]">
        <!-- 標題列 -->
        <div class="px-6 py-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-3">
          <div>
            <h3 id="create-request-modal-title" class="text-base font-bold text-slate-900 dark:text-slate-100">
              建立檔案收集連結
            </h3>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              外部人士透過此連結僅可上傳檔案至您指定的位置，無法瀏覽既有檔案
            </p>
          </div>
          <button
            type="button"
            :disabled="submitting"
            class="text-xs px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 shrink-0"
            @click="handleClose"
          >
            關閉
          </button>
        </div>

        <form class="p-6 space-y-4 overflow-y-auto flex-1" @submit.prevent="handleSubmit">
          <!-- 1. 選擇目標硬碟 -->
          <div class="space-y-1.5">
            <label class="block text-xs font-semibold text-slate-700 dark:text-slate-200">
              1. 選擇目標硬碟
            </label>
            <select
              v-model="selectedDriveId"
              required
              class="w-full px-3 py-2 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:outline-none focus:ring-2 focus:ring-blue-500"
            >
              <option v-for="d in drives" :key="d.id" :value="d.id">{{ d.name }}</option>
            </select>
          </div>

          <!-- 2. 瀏覽並選擇收檔資料夾 -->
          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <label class="block text-xs font-semibold text-slate-700 dark:text-slate-200">
                2. 選擇收檔資料夾
                <span v-if="!loadingFolders && folders.length > 0" class="font-normal text-slate-400 ml-1">
                  （共 {{ folders.length }} 個）
                </span>
              </label>
              <div class="flex items-center gap-1.5">
                <button
                  v-if="folders.length > 1"
                  type="button"
                  class="inline-flex items-center gap-1 text-xs px-2 py-1 rounded-lg border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
                  :title="effectiveLayout === 'grid' ? '切換為單欄清單' : '切換為多欄網格'"
                  @click="toggleLayout"
                >
                  <List v-if="effectiveLayout === 'grid'" class="w-3.5 h-3.5" />
                  <LayoutGrid v-else class="w-3.5 h-3.5" />
                  <span class="hidden sm:inline">{{ effectiveLayout === 'grid' ? '清單' : '網格' }}</span>
                </button>
                <button
                  type="button"
                  :disabled="!selectedDriveId || creatingFolder || loadingFolders"
                  class="inline-flex items-center gap-1 text-xs px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
                  @click="toggleNewFolderInput"
                >
                  <FolderPlus class="w-3.5 h-3.5" />
                  {{ showNewFolderBox ? '取消新增' : '在此新建資料夾' }}
                </button>
              </div>
            </div>

            <!-- 麵包屑導覽（深層目錄時單行橫向捲動並自動對齊最右側，避免撐爆高度） -->
            <div
              ref="breadcrumbScrollRef"
              class="flex items-center gap-1 px-3 py-2 rounded-xl bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700 text-xs overflow-x-auto whitespace-nowrap"
            >
              <button
                type="button"
                class="font-medium hover:text-blue-600 transition-colors shrink-0"
                :class="breadcrumbs.length === 0 ? 'text-blue-600 dark:text-blue-400' : 'text-slate-600 dark:text-slate-300'"
                @click="jumpToBreadcrumb(-1)"
              >
                {{ currentDriveName }}（根目錄）
              </button>
              <template v-for="(crumb, idx) in breadcrumbs" :key="crumb.id">
                <ChevronRight class="w-3.5 h-3.5 text-slate-400 shrink-0" />
                <button
                  type="button"
                  class="font-medium hover:text-blue-600 transition-colors truncate max-w-[160px] shrink-0"
                  :title="crumb.name"
                  :class="idx === breadcrumbs.length - 1 ? 'text-blue-600 dark:text-blue-400' : 'text-slate-600 dark:text-slate-300'"
                  @click="jumpToBreadcrumb(idx)"
                >
                  {{ crumb.name }}
                </button>
              </template>
            </div>

            <!-- 資料夾較多時自動顯示快速篩選列 -->
            <div v-if="folders.length > AUTO_GRID_THRESHOLD" class="relative">
              <Search class="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                v-model="folderFilter"
                type="text"
                placeholder="快速篩選目前目錄下的資料夾..."
                class="w-full pl-8 pr-16 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
              <button
                v-if="folderFilter"
                type="button"
                class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[11px] text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                @click="folderFilter = ''"
              >
                清除
              </button>
            </div>

            <!-- 快速在目前目錄新建資料夾 -->
            <div v-if="showNewFolderBox" class="flex items-center gap-2">
              <input
                v-model="newFolderName"
                type="text"
                placeholder="輸入新資料夾名稱（例如：2026 作業收集）"
                class="flex-1 px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:outline-none focus:ring-2 focus:ring-blue-500"
                @keydown.enter.prevent="createSubFolder"
              />
              <button
                type="button"
                :disabled="creatingFolder || !newFolderName.trim()"
                class="px-3 py-1.5 text-xs rounded-lg bg-slate-800 hover:bg-slate-700 dark:bg-slate-700 dark:hover:bg-slate-600 disabled:opacity-50 text-white font-medium shrink-0"
                @click="createSubFolder"
              >
                {{ creatingFolder ? '建立中...' : '建立並進入' }}
              </button>
            </div>

            <!-- 子資料夾清單（資料夾過多時自動切換雙欄緊湊網格並擴展可視高度） -->
            <div
              class="rounded-xl border border-slate-200 dark:border-slate-700 overflow-y-auto"
              :class="effectiveLayout === 'grid' ? 'max-h-64 p-2' : 'max-h-56 divide-y divide-slate-100 dark:divide-slate-800'"
            >
              <div v-if="loadingFolders" class="p-4 text-xs text-slate-400 text-center">
                正在讀取資料夾清單...
              </div>
              <div v-else-if="folders.length === 0" class="p-4 text-xs text-slate-400 text-center">
                此目錄下沒有子資料夾，將直接收集檔案至此位置
              </div>
              <div v-else-if="filteredFolders.length === 0" class="p-4 text-xs text-slate-400 text-center">
                找不到名稱包含「{{ folderFilter }}」的資料夾
              </div>
              <div
                v-else-if="effectiveLayout === 'grid'"
                class="grid grid-cols-1 sm:grid-cols-2 gap-1.5"
              >
                <button
                  v-for="folder in filteredFolders"
                  :key="folder.id"
                  type="button"
                  :title="folder.name"
                  class="px-3 py-2 rounded-lg border border-slate-200/80 dark:border-slate-800 flex items-center justify-between gap-2 text-left text-xs hover:border-blue-400 hover:bg-blue-50/50 dark:hover:bg-blue-950/30 transition-colors"
                  @click="enterFolder(folder)"
                >
                  <span class="flex items-center gap-2 min-w-0">
                    <Folder class="w-4 h-4 text-amber-500 shrink-0" />
                    <span class="truncate font-medium text-slate-800 dark:text-slate-100">{{ folder.name }}</span>
                  </span>
                  <ChevronRight class="w-3.5 h-3.5 text-slate-400 shrink-0" />
                </button>
              </div>
              <template v-else>
                <button
                  v-for="folder in filteredFolders"
                  :key="folder.id"
                  type="button"
                  :title="folder.name"
                  class="w-full px-3.5 py-2.5 flex items-center justify-between gap-2 text-left text-sm hover:bg-slate-50 dark:hover:bg-slate-800/60 transition-colors"
                  @click="enterFolder(folder)"
                >
                  <span class="flex items-center gap-2.5 min-w-0">
                    <Folder class="w-4 h-4 text-amber-500 shrink-0" />
                    <span class="truncate text-slate-800 dark:text-slate-100">{{ folder.name }}</span>
                  </span>
                  <ChevronRight class="w-4 h-4 text-slate-400 shrink-0" />
                </button>
              </template>
            </div>

            <div class="text-xs text-slate-500 dark:text-slate-400">
              目前選定的收檔位置：
              <span class="font-semibold text-blue-600 dark:text-blue-400">{{ targetPathDisplay }}</span>
            </div>
          </div>

          <!-- 3. 密碼保護（選填） -->
          <div class="space-y-1.5">
            <label class="block text-xs font-semibold text-slate-700 dark:text-slate-200">
              3. 收集連結密碼（選填，留空免密碼；若設定至少 4 個字元）
            </label>
            <div class="relative">
              <input
                v-model="password"
                :type="showPassword ? 'text' : 'password'"
                autocomplete="off"
                placeholder="留空為免密碼，或輸入至少 4 碼"
                class="w-full px-3.5 py-2 pr-10 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
              <button
                type="button"
                class="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
                :aria-label="showPassword ? '隱藏密碼' : '顯示密碼'"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" class="w-4 h-4" />
                <Eye v-else class="w-4 h-4" />
              </button>
            </div>
          </div>

          <p v-if="errorMsg" role="alert" class="text-xs text-rose-600 dark:text-rose-400 font-medium">
            {{ errorMsg }}
          </p>

          <div class="flex justify-end gap-2 pt-2 border-t border-slate-100 dark:border-slate-800">
            <button
              type="button"
              :disabled="submitting"
              class="px-4 py-2 text-xs font-medium rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
              @click="handleClose"
            >
              取消
            </button>
            <button
              type="submit"
              :disabled="submitting || !selectedDriveId"
              class="px-4 py-2 text-xs font-medium rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white shadow-sm"
            >
              {{ submitting ? '建立中...' : '建立收集連結' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { ChevronRight, Eye, EyeOff, Folder, FolderPlus, LayoutGrid, List, Search } from 'lucide-vue-next'
import { apiRequest, type Drive } from '@/api/client'

// 當資料夾數量超過此門檻時，自動切換為雙欄緊湊網格並顯示快速篩選列
const AUTO_GRID_THRESHOLD = 6

interface FolderEntry {
  id: string
  name: string
  is_dir: boolean
}

const props = defineProps<{
  open: boolean
  drives: Drive[]
  initialDriveId?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'created', payload: { shareUrl: string; targetLabel: string }): void
}>()

const selectedDriveId = ref('')
const breadcrumbs = ref<{ id: string; name: string }[]>([])
const breadcrumbScrollRef = ref<HTMLElement | null>(null)
const folders = ref<FolderEntry[]>([])
const folderFilter = ref('')
const layoutOverride = ref<'auto' | 'list' | 'grid'>('auto')
const loadingFolders = ref(false)
const showNewFolderBox = ref(false)
const newFolderName = ref('')
const creatingFolder = ref(false)
const password = ref('')
const showPassword = ref(false)
const submitting = ref(false)
const errorMsg = ref('')

const currentParentId = computed(() =>
  breadcrumbs.value.length > 0 ? breadcrumbs.value[breadcrumbs.value.length - 1].id : '',
)

const currentDriveName = computed(
  () => props.drives.find((d) => d.id === selectedDriveId.value)?.name || '個人硬碟',
)

const targetPathDisplay = computed(() => {
  if (breadcrumbs.value.length === 0) {
    return `${currentDriveName.value} / 根目錄`
  }
  return `${currentDriveName.value} / ${breadcrumbs.value.map((b) => b.name).join(' / ')}`
})

const effectiveLayout = computed<'list' | 'grid'>(() => {
  if (layoutOverride.value !== 'auto') return layoutOverride.value
  return folders.value.length > AUTO_GRID_THRESHOLD ? 'grid' : 'list'
})

const filteredFolders = computed(() => {
  const q = folderFilter.value.trim().toLowerCase()
  if (!q) return folders.value
  return folders.value.filter((item) => item.name.toLowerCase().includes(q))
})

function toggleLayout() {
  layoutOverride.value = effectiveLayout.value === 'grid' ? 'list' : 'grid'
}

function scrollBreadcrumbToEnd() {
  void nextTick(() => {
    const el = breadcrumbScrollRef.value
    if (el) {
      el.scrollLeft = el.scrollWidth
    }
  })
}

async function loadFolders() {
  if (!selectedDriveId.value) {
    folders.value = []
    return
  }
  loadingFolders.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ files: FolderEntry[] }>(
      `/api/v1/drives/${selectedDriveId.value}/files?parent_id=${encodeURIComponent(currentParentId.value)}`,
    )
    folders.value = (res.files || [])
      .filter((item) => item.is_dir)
      .sort((a, b) => a.name.localeCompare(b.name, 'zh-TW'))
  } catch (err) {
    folders.value = []
    errorMsg.value = err instanceof Error ? err.message : '無法讀取資料夾清單'
  } finally {
    loadingFolders.value = false
  }
}

function enterFolder(folder: FolderEntry) {
  breadcrumbs.value.push({ id: folder.id, name: folder.name })
  folderFilter.value = ''
  showNewFolderBox.value = false
  newFolderName.value = ''
  scrollBreadcrumbToEnd()
  void loadFolders()
}

function jumpToBreadcrumb(idx: number) {
  if (idx < 0) {
    breadcrumbs.value = []
  } else {
    breadcrumbs.value = breadcrumbs.value.slice(0, idx + 1)
  }
  folderFilter.value = ''
  showNewFolderBox.value = false
  newFolderName.value = ''
  scrollBreadcrumbToEnd()
  void loadFolders()
}

function toggleNewFolderInput() {
  showNewFolderBox.value = !showNewFolderBox.value
  newFolderName.value = ''
}

async function createSubFolder() {
  const name = newFolderName.value.trim()
  if (!name || !selectedDriveId.value || creatingFolder.value) return
  creatingFolder.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ file: FolderEntry }>('/api/v1/folders', {
      method: 'POST',
      body: JSON.stringify({
        drive_id: selectedDriveId.value,
        parent_id: currentParentId.value,
        name,
      }),
    })
    showNewFolderBox.value = false
    newFolderName.value = ''
    if (res.file) {
      breadcrumbs.value.push({ id: res.file.id, name: res.file.name })
      scrollBreadcrumbToEnd()
    }
    folderFilter.value = ''
    await loadFolders()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立資料夾失敗'
  } finally {
    creatingFolder.value = false
  }
}

async function handleSubmit() {
  if (!selectedDriveId.value || submitting.value) return
  errorMsg.value = ''
  const pw = password.value.trim()
  if (pw.length > 0 && pw.length < 4) {
    errorMsg.value = '收集連結密碼至少需要 4 個字元（若不設密碼請留空）'
    return
  }
  submitting.value = true
  try {
    const res = await apiRequest<{ share_url: string }>('/api/v1/shares', {
      method: 'POST',
      body: JSON.stringify({
        share_type: 'request',
        drive_id: selectedDriveId.value,
        file_id: currentParentId.value,
        password: pw,
        allow_upload: true,
      }),
    })
    emit('created', {
      shareUrl: `${window.location.origin}${res.share_url}`,
      targetLabel: targetPathDisplay.value,
    })
    emit('close')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立檔案收集連結失敗'
  } finally {
    submitting.value = false
  }
}

function handleClose() {
  if (submitting.value) return
  emit('close')
}

function handleKeydown(e: KeyboardEvent) {
  if (props.open && e.key === 'Escape' && !submitting.value) {
    e.preventDefault()
    emit('close')
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) return
    errorMsg.value = ''
    password.value = ''
    showPassword.value = false
    showNewFolderBox.value = false
    newFolderName.value = ''
    folderFilter.value = ''
    layoutOverride.value = 'auto'
    breadcrumbs.value = []
    const defaultDrive =
      props.initialDriveId && props.drives.some((d) => d.id === props.initialDriveId)
        ? props.initialDriveId
        : props.drives[0]?.id || ''
    selectedDriveId.value = defaultDrive
    void loadFolders()
  },
)

watch(selectedDriveId, (next, prev) => {
  if (!props.open || !next || next === prev) return
  breadcrumbs.value = []
  folderFilter.value = ''
  showNewFolderBox.value = false
  newFolderName.value = ''
  void loadFolders()
})

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>
