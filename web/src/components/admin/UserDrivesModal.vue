<template>
  <div
    class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-3 sm:p-4"
    role="dialog"
    aria-modal="true"
    :aria-label="`節點與硬碟分配：${user.username}`"
    @click.self="emit('close')"
  >
    <!-- 三段式 Flex 容器：限制最大高度於視窗內，僅讓中間硬碟清單獨立捲動 -->
    <div
      class="bg-white dark:bg-slate-900 rounded-2xl max-w-2xl w-full max-h-[88vh] flex flex-col overflow-hidden shadow-2xl border border-slate-200/80 dark:border-slate-800"
    >
      <!-- 1. 固定頂部 Header -->
      <div class="shrink-0 px-5 sm:px-6 py-4 border-b border-slate-200 dark:border-slate-800 flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h3 class="font-bold text-lg truncate">節點與硬碟分配：{{ user.username }}</h3>
          <p class="text-xs text-slate-500 mt-0.5">
            可分發任意指定節點給此使用者，並獨立自定義每個硬碟的空間額度
          </p>
        </div>
        <button
          type="button"
          class="shrink-0 text-xs px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
          @click="emit('close')"
        >
          關閉
        </button>
      </div>

      <!-- 錯誤訊息提示列 -->
      <div
        v-if="errorMsg"
        class="shrink-0 mx-5 sm:mx-6 mt-3 px-3.5 py-2 rounded-lg bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs text-rose-600 dark:text-rose-300 flex items-center justify-between gap-2"
      >
        <span class="min-w-0 break-words">{{ errorMsg }}</span>
        <button type="button" class="shrink-0 underline" @click="errorMsg = ''">關閉</button>
      </div>

      <!-- 2. 中間區塊：已分配硬碟清單（獨立捲動區） -->
      <div class="flex-1 min-h-0 flex flex-col overflow-hidden">
        <!-- 列表標題與數量摘要 + 超過門檻時自動顯示搜尋與節點篩選 -->
        <div class="shrink-0 px-5 sm:px-6 pt-4 pb-2.5 space-y-2.5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="text-xs font-semibold text-slate-500 uppercase flex items-center gap-2">
              <span>已分配硬碟</span>
              <span class="px-2 py-0.5 rounded-full bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 normal-case font-medium">
                {{ filteredDrives.length === drives.length ? `${drives.length} 顆` : `${filteredDrives.length} / ${drives.length} 顆` }}
              </span>
            </div>
            <div v-if="drives.length > 0" class="text-xs text-slate-500">
              總計已用 {{ formatBytes(totalUsedBytes) }} / 總上限 {{ formatBytes(totalQuotaBytes) }}
            </div>
          </div>

          <!-- 當硬碟數量超過門檻時自動顯示篩選工具列，提升大量硬碟下的查找效率 -->
          <div v-if="showFilterBar" class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <input
              v-model.trim="searchQuery"
              type="search"
              placeholder="搜尋硬碟名稱或節點..."
              class="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 focus:outline-none focus:ring-2 focus:ring-blue-500/30"
            />
            <select
              v-model="selectedNodeFilter"
              class="w-full px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 focus:outline-none focus:ring-2 focus:ring-blue-500/30"
            >
              <option value="">全部節點（{{ availableFilterNodes.length }}）</option>
              <option v-for="nodeLabel in availableFilterNodes" :key="nodeLabel" :value="nodeLabel">
                {{ nodeLabel }}
              </option>
            </select>
          </div>
        </div>

        <!-- 獨立捲動的卡片列表 -->
        <div class="flex-1 min-h-0 overflow-y-auto px-5 sm:px-6 pb-4 space-y-2.5">
          <div v-if="loading" class="text-sm text-slate-400 py-8 text-center">
            載入硬碟清單中...
          </div>
          <div v-else-if="drives.length === 0" class="text-sm text-slate-400 py-8 text-center">
            此使用者尚未分配任何硬碟
          </div>
          <div v-else-if="filteredDrives.length === 0" class="text-sm text-slate-400 py-8 text-center">
            找不到符合篩選條件的硬碟
          </div>

          <div
            v-for="drive in filteredDrives"
            :key="drive.id"
            class="p-3.5 rounded-xl border border-slate-200 dark:border-slate-800 flex flex-wrap sm:flex-nowrap items-center justify-between gap-3 hover:border-slate-300 dark:hover:border-slate-700 transition-colors"
          >
            <div class="min-w-0 flex-1 space-y-1">
              <div class="font-medium text-sm truncate" :title="drive.name">{{ drive.name }}</div>
              <div class="text-xs text-slate-500 truncate" :title="`${drive.node_name || drive.node_id}`">
                節點：{{ drive.node_name || drive.node_id }} · 已用 {{ formatBytes(drive.used_bytes) }} / 上限 {{ formatBytes(drive.quota_bytes) }}
              </div>
              <UsageBar class="max-w-xs" capacity label="硬碟使用率" :value="drive.used_bytes" :max="drive.quota_bytes"/>
            </div>

            <div class="shrink-0 flex items-center gap-2">
              <button
                type="button"
                :disabled="busyDriveId === drive.id"
                class="text-xs px-2.5 py-1 rounded-lg border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30 disabled:opacity-50 transition-colors"
                @click="editDriveQuota(drive)"
              >
                修改額度
              </button>
              <button
                type="button"
                :disabled="busyDriveId === drive.id"
                class="text-xs px-2.5 py-1 rounded-lg border border-rose-300 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30 disabled:opacity-50 transition-colors"
                @click="deleteUserDrive(drive)"
              >
                移除
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- 3. 固定底部：分發新硬碟表單（支援收合，矮螢幕或瀏覽長清單時可釋放高度） -->
      <div class="shrink-0 border-t border-slate-200 dark:border-slate-800 bg-slate-50 dark:bg-slate-800/50 px-5 sm:px-6 py-3.5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-semibold text-slate-600 dark:text-slate-300">分發新硬碟至指定節點</span>
          <button
            type="button"
            class="text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 transition-colors"
            @click="isAssignFormExpanded = !isAssignFormExpanded"
          >
            {{ isAssignFormExpanded ? '收合表單' : '展開表單' }}
          </button>
        </div>

        <form v-if="isAssignFormExpanded" class="mt-3 space-y-3" @submit.prevent="assignNewDrive">
          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label class="block text-xs mb-1">目標節點</label>
              <select
                v-model="newDriveForm.node_id"
                :disabled="nodes.length === 0 || submitting"
                class="w-full px-2.5 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
              >
                <option value="">依方案自動分配</option><option v-if="nodes.length === 0" value="" disabled>尚無可用節點</option>
                <option v-for="node in nodes" :key="node.id" :value="node.id">
                  {{ node.name }} ({{ node.region }})
                </option>
              </select>
            </div>
            <div>
              <label class="block text-xs mb-1">硬碟名稱</label>
              <input
                v-model.trim="newDriveForm.name"
                required
                :disabled="submitting"
                placeholder="例如：TW-02 備份空間"
                class="w-full px-2.5 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
              />
            </div>
            <div>
              <label class="block text-xs mb-1">自定義額度 (GB)</label>
              <input
                v-model.number="newDriveForm.quota_gb"
                type="number"
                :min="MIN_QUOTA_GB"
                required
                :disabled="submitting"
                class="w-full px-2.5 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
              />
            </div>
          </div>
          <div class="flex justify-end">
            <button
              type="submit"
              :disabled="submitting || nodes.length === 0"
              class="px-4 py-2 text-xs rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white font-medium transition-colors"
            >
              {{ submitting ? '分發中...' : '立即分發此硬碟' }}
            </button>
          </div>
        </form>
      </div>
    </div>

    <!-- 自訂硬碟額度調配彈窗（支援 TB / GB / MB 精細調整，取代瀏覽器原生 prompt） -->
    <DriveQuotaModal
      :drive="editingQuotaDrive"
      :saving="savingQuota"
      :error-message="quotaModalError"
      @close="closeQuotaModal"
      @submit="submitDriveQuota"
    />
  </div>
</template>

<script setup lang="ts">
import UsageBar from '@/components/UsageBar.vue'
import DriveQuotaModal from '@/components/admin/DriveQuotaModal.vue'
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { apiRequest, formatBytes, type Drive, type NodeItem, type User } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'

// 避免魔法數字：集中定義額度與 UI 行為門檻
const DEFAULT_QUOTA_GB = 100
const MIN_QUOTA_GB = 1
const FILTER_BAR_DRIVE_THRESHOLD = 4


const props = defineProps<{
  user: User
  nodes: NodeItem[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated'): void
}>()

const { confirmDelete, isConfirmOpen } = useConfirm()

const drives = ref<Drive[]>([])
const loading = ref(false)
const submitting = ref(false)
const busyDriveId = ref<string | null>(null)
const errorMsg = ref('')
const editingQuotaDrive = ref<Drive | null>(null)
const savingQuota = ref(false)
const quotaModalError = ref('')

const searchQuery = ref('')
const selectedNodeFilter = ref('')
const isAssignFormExpanded = ref(true)

const newDriveForm = reactive({
  node_id: '',
  name: '',
  quota_gb: DEFAULT_QUOTA_GB,
})


// 切換目標使用者時重新載入該使用者的硬碟清單並重設篩選條件
watch(
  () => props.user.id,
  () => {
    searchQuery.value = ''
    selectedNodeFilter.value = ''
    errorMsg.value = ''
    void loadUserDrives()
  },
  { immediate: true },
)

const showFilterBar = computed(
  () => drives.value.length > FILTER_BAR_DRIVE_THRESHOLD || Boolean(searchQuery.value) || Boolean(selectedNodeFilter.value),
)

const availableFilterNodes = computed(() => {
  const uniqueNodes = new Set<string>()
  for (const drive of drives.value) {
    uniqueNodes.add(drive.node_name || drive.node_id)
  }
  return Array.from(uniqueNodes)
})

const filteredDrives = computed(() => {
  const keyword = searchQuery.value.toLowerCase()
  return drives.value.filter((drive) => {
    const nodeLabel = drive.node_name || drive.node_id
    if (selectedNodeFilter.value && nodeLabel !== selectedNodeFilter.value) {
      return false
    }
    if (keyword) {
      const matchesName = drive.name.toLowerCase().includes(keyword)
      const matchesNode = nodeLabel.toLowerCase().includes(keyword)
      return matchesName || matchesNode
    }
    return true
  })
})

const totalUsedBytes = computed(() => drives.value.reduce((sum, drive) => sum + (drive.used_bytes || 0), 0))
const totalQuotaBytes = computed(() => drives.value.reduce((sum, drive) => sum + (drive.quota_bytes || 0), 0))



async function loadUserDrives() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ drives: Drive[] }>(`/api/v1/admin/users/${props.user.id}/drives`)
    drives.value = res.drives || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '載入硬碟清單失敗'
  } finally {
    loading.value = false
  }
}

async function assignNewDrive() {
  if (!newDriveForm.name) return
  if (!Number.isFinite(newDriveForm.quota_gb) || newDriveForm.quota_gb < MIN_QUOTA_GB) {
    errorMsg.value = `額度必須為大於或等於 ${MIN_QUOTA_GB} GB 的有效數值`
    return
  }

  submitting.value = true
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/admin/drives', {
      method: 'POST',
      body: JSON.stringify({
        owner_user_id: props.user.id,
        node_id: newDriveForm.node_id,
        name: newDriveForm.name,
        quota_gb: Math.round(newDriveForm.quota_gb),
        is_shared: false,
      }),
    })
    newDriveForm.name = ''
    await loadUserDrives()
    emit('updated')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '分發硬碟失敗'
  } finally {
    submitting.value = false
  }
}

function editDriveQuota(drive: Drive) {
  quotaModalError.value = ''
  editingQuotaDrive.value = drive
}

function closeQuotaModal() {
  if (savingQuota.value) return
  editingQuotaDrive.value = null
  quotaModalError.value = ''
}

async function submitDriveQuota(newQuotaBytes: number) {
  const drive = editingQuotaDrive.value
  if (!drive) return

  savingQuota.value = true
  busyDriveId.value = drive.id
  quotaModalError.value = ''
  errorMsg.value = ''
  try {
    await apiRequest(`/api/v1/admin/drives/${drive.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        name: drive.name,
        quota_bytes: newQuotaBytes,
      }),
    })
    editingQuotaDrive.value = null
    await loadUserDrives()
    emit('updated')
  } catch (err) {
    quotaModalError.value = err instanceof Error ? err.message : '修改硬碟額度失敗'
  } finally {
    savingQuota.value = false
    busyDriveId.value = null
  }
}

async function deleteUserDrive(drive: Drive) {
  const confirmed = await confirmDelete({
    title: '移除使用者硬碟',
    message: `確定要移除使用者「${props.user.username}」的硬碟「${drive.name}」嗎？`,
    detail: `所屬節點：${drive.node_name || drive.node_id} · 目前已用 ${formatBytes(drive.used_bytes)}。移除後相關硬碟紀錄將被刪除且無法復原。`,
    confirmText: '確認移除硬碟',
  })
  if (!confirmed) return

  busyDriveId.value = drive.id
  errorMsg.value = ''
  try {
    await apiRequest(`/api/v1/admin/drives/${drive.id}`, { method: 'DELETE' })
    await loadUserDrives()
    emit('updated')
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '移除硬碟失敗'
  } finally {
    busyDriveId.value = null
  }
}

// 支援按 Escape 鍵快速關閉彈窗，提升鍵盤操作體驗
function handleKeydown(event: KeyboardEvent) {
  if (isConfirmOpen() || editingQuotaDrive.value) return
  if (event.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>
