<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">{{ title }}</h1>
        <p class="text-sm text-slate-500 mt-1">{{ subtitle }}</p>
      </div>

      <!-- 批次操作列（垃圾桶：還原／刪除；最近使用與星號：批次打包 ZIP 下載） -->
      <div v-if="mode === 'trash' && files.length > 0" class="flex items-center gap-2 flex-wrap">
        <button
          v-if="selectedIds.length > 0"
          type="button"
          class="px-3.5 py-2 text-xs rounded-lg bg-blue-600 hover:bg-blue-700 text-white font-medium"
          @click="batchRestore"
        >
          批次還原 ({{ selectedIds.length }})
        </button>
        <button
          v-if="selectedIds.length > 0"
          type="button"
          class="px-3.5 py-2 text-xs rounded-lg bg-rose-600 hover:bg-rose-700 text-white font-medium"
          @click="batchPermanentDelete"
        >
          批次永久刪除 ({{ selectedIds.length }})
        </button>
        <button
          type="button"
          class="px-3.5 py-2 text-xs rounded-lg border border-rose-300 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30 font-medium"
          @click="emptyTrash"
        >
          清空垃圾桶
        </button>
      </div>
      <div v-else-if="mode === 'shares' && isRequestsMode" class="flex items-center gap-2 flex-wrap">
        <button
          v-if="auth.drives.length > 0"
          type="button"
          class="px-3.5 py-2 text-xs rounded-lg bg-blue-600 hover:bg-blue-700 text-white font-medium shadow-sm"
          @click="createRequestModalOpen = true"
        >
          + 建立收集連結
        </button>
        <RouterLink
          v-else
          to="/drives"
          class="px-3.5 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 font-medium"
        >
          前往我的硬碟
        </RouterLink>
      </div>
      <div v-else-if="mode === 'shares' && !isRequestsMode" class="flex items-center gap-2 flex-wrap">
        <RouterLink
          to="/drives"
          class="px-3.5 py-2 text-xs rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 font-medium"
        >
          前往硬碟分享檔案
        </RouterLink>
      </div>
      <div v-else-if="mode !== 'shares' && selectedIds.length > 0" class="flex items-center gap-2 flex-wrap">
        <button
          type="button"
          :disabled="isPackingZip"
          class="px-3.5 py-2 text-xs rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
          @click="batchDownloadZip"
        >
          {{ isPackingZip ? '打包 ZIP 中...' : `下載 ZIP (${selectedIds.length})` }}
        </button>
      </div>
    </div>

    <div
      v-if="actionError"
      class="p-3.5 rounded-2xl bg-rose-50 dark:bg-rose-950/40 border border-rose-300 dark:border-rose-800 flex items-center justify-between gap-3 text-sm text-rose-700 dark:text-rose-200"
    >
      <span>{{ actionError }}</span>
      <button type="button" class="text-xs px-2.5 py-1 rounded-lg border border-rose-400 shrink-0" @click="actionError = ''">
        關閉
      </button>
    </div>

    <!-- 檔案收集模式（/requests）專屬介面 -->
    <div v-if="mode === 'shares' && isRequestsMode" class="space-y-6">
      <div class="p-4 rounded-2xl bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200 dark:border-blue-900/70 flex flex-wrap items-center justify-between gap-3 text-xs text-blue-800 dark:text-blue-200">
        <div>
          <span class="font-semibold">匿名檔案收集模式：</span>
          外部人士透過收集連結僅可上傳檔案至指定位置，無法瀏覽或下載既有檔案；您可隨時撤銷連結。
        </div>
        <span class="px-2.5 py-1 rounded-full bg-white/80 dark:bg-slate-900/70 border border-blue-200 dark:border-blue-800 font-semibold shrink-0">
          進行中 {{ shares.length }} 組
        </span>
      </div>

      <div
        v-if="newlyCreatedRequestUrl"
        class="p-4 rounded-2xl bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-300 dark:border-emerald-800 flex flex-wrap items-center justify-between gap-3"
      >
        <div class="text-sm min-w-0 flex-1">
          <div class="font-semibold text-emerald-800 dark:text-emerald-200">
            新的檔案收集連結已建立{{ newlyCreatedRequestTarget ? `（收檔位置：${newlyCreatedRequestTarget}）` : '' }}
          </div>
          <code class="text-xs break-all select-all">{{ newlyCreatedRequestUrl }}</code>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg border border-emerald-500 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-100 dark:hover:bg-emerald-900/40 font-medium"
            @click="copyRawUrl(newlyCreatedRequestUrl)"
          >
            {{ copiedShareId === 'new-request' ? '已複製 ✓' : '複製連結' }}
          </button>
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg bg-emerald-600 text-white"
            @click="newlyCreatedRequestUrl = ''"
          >
            關閉
          </button>
        </div>
      </div>

      <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
        <table class="w-full text-sm text-left">
          <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
            <tr>
              <th class="px-5 py-3">收檔位置（硬碟 / 資料夾）</th>
              <th class="px-5 py-3">收集連結</th>
              <th class="px-5 py-3">權限與保護</th>
              <th class="px-5 py-3">建立時間</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
            <tr v-if="shares.length === 0">
              <td colspan="5" class="px-5 py-12 text-center text-slate-400">
                尚未建立任何檔案收集連結。點擊右上角「+ 建立收集連結」，或進入任一資料夾即可建立專屬收檔連結。
              </td>
            </tr>
            <tr v-for="sh in shares" :key="sh.id" class="hover:bg-slate-50/70 dark:hover:bg-slate-800/30">
              <td class="px-5 py-3.5">
                <RouterLink
                  :to="sh.file_id ? { path: `/drives/${sh.drive_id}`, query: { folder: sh.file_id, label: sh.file_name || '資料夾' } } : `/drives/${sh.drive_id}`"
                  class="font-medium text-slate-900 dark:text-slate-100 hover:text-blue-600 hover:underline"
                >
                  {{ driveNameById(sh.drive_id) }} / {{ sh.file_name || '根目錄' }}
                </RouterLink>
              </td>
              <td class="px-5 py-3.5 font-mono text-xs text-blue-600">
                /request/{{ sh.token }}
              </td>
              <td class="px-5 py-3.5">
                <div class="flex flex-wrap items-center gap-1.5 text-xs">
                  <span class="px-2 py-0.5 rounded-full bg-blue-100 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300 font-medium">
                    僅限上傳
                  </span>
                  <span
                    v-if="sh.has_password"
                    class="px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 dark:bg-amber-950/70 dark:text-amber-300 font-medium"
                  >
                    密碼保護
                  </span>
                  <span v-else class="px-2 py-0.5 rounded-full bg-slate-100 text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                    免密碼
                  </span>
                  <span v-if="sh.expires_at" class="text-slate-400">
                    · 至 {{ new Date(sh.expires_at).toLocaleDateString('zh-TW') }}
                  </span>
                </div>
              </td>
              <td class="px-5 py-3.5 text-xs text-slate-500 whitespace-nowrap">
                {{ sh.created_at ? new Date(sh.created_at).toLocaleString('zh-TW') : '—' }}
              </td>
              <td class="px-5 py-3.5 text-right space-x-2 whitespace-nowrap">
                <a
                  :href="`/request/${sh.token}`"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-block text-xs px-3 py-1 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
                >
                  開啟頁面
                </a>
                <button type="button" class="text-xs px-3 py-1 rounded border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/40" @click="copyShareLink(sh)">
                  {{ copiedShareId === sh.id ? '已複製 ✓' : '複製連結' }}
                </button>
                <button type="button" :disabled="busyAction" class="text-xs px-3 py-1 rounded border border-rose-300 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-50" @click="revokeShare(sh)">
                  撤銷
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 檔案收集相關紀錄 -->
      <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-hidden">
        <div class="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 font-semibold text-sm">
          檔案收集紀錄
        </div>
        <div class="divide-y divide-slate-100 dark:divide-slate-800">
          <div v-if="filteredLogs.length === 0" class="p-6 text-sm text-slate-400 text-center">尚無檔案收集相關操作紀錄</div>
          <div v-for="log in filteredLogs" :key="log.id" class="px-5 py-3 flex items-center justify-between gap-4 text-sm">
            <div>
              <span>{{ log.detail }}</span>
              <span class="text-xs px-2 py-0.5 ml-2 rounded bg-slate-100 dark:bg-slate-800 text-slate-500">{{ log.action }}</span>
            </div>
            <div class="text-xs text-slate-400 shrink-0">{{ new Date(log.created_at).toLocaleString('zh-TW') }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- 公開分享管理清單（/shares） -->
    <div v-else-if="mode === 'shares'" class="space-y-6">
      <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
        <table class="w-full text-sm text-left">
          <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
            <tr>
              <th class="px-5 py-3">分享檔案</th>
              <th class="px-5 py-3">分享連結</th>
              <th class="px-5 py-3">下載次數 / 保護</th>
              <th class="px-5 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
            <tr v-if="shares.length === 0">
              <td colspan="4" class="px-5 py-12 text-center text-slate-400">
                目前沒有任何進行中的公開分享連結，可於硬碟中對檔案點選「分享」建立連結。
              </td>
            </tr>
            <tr v-for="sh in shares" :key="sh.id" class="hover:bg-slate-50/70 dark:hover:bg-slate-800/30">
              <td class="px-5 py-3.5 font-medium">{{ sh.file_name || sh.share_type }}</td>
              <td class="px-5 py-3.5 font-mono text-xs text-blue-600">
                /s/{{ sh.token }}
              </td>
              <td class="px-5 py-3.5">
                <div class="flex flex-wrap items-center gap-2 text-xs">
                  <span class="font-medium text-slate-700 dark:text-slate-200">
                    {{ sh.download_count }}{{ sh.max_downloads > 0 ? ` / ${sh.max_downloads}` : '' }} 次
                  </span>
                  <span
                    v-if="sh.has_password"
                    class="px-2 py-0.5 rounded-full bg-amber-100 text-amber-800 dark:bg-amber-950/70 dark:text-amber-300 font-medium"
                  >
                    密碼保護
                  </span>
                  <span v-if="sh.expires_at" class="text-slate-400">
                    · 至 {{ new Date(sh.expires_at).toLocaleDateString('zh-TW') }}
                  </span>
                </div>
              </td>
              <td class="px-5 py-3.5 text-right space-x-2 whitespace-nowrap">
                <a
                  :href="`/s/${sh.token}`"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="inline-block text-xs px-3 py-1 rounded border border-slate-300 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800"
                >
                  開啟連結
                </a>
                <button type="button" class="text-xs px-3 py-1 rounded border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/40" @click="copyShareLink(sh)">
                  {{ copiedShareId === sh.id ? '已複製 ✓' : '複製連結' }}
                </button>
                <button type="button" :disabled="busyAction" class="text-xs px-3 py-1 rounded border border-rose-300 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-50" @click="revokeShare(sh)">
                  撤銷
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 公開分享操作紀錄 -->
      <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-hidden">
        <div class="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 font-semibold text-sm">
          分享操作紀錄
        </div>
        <div class="divide-y divide-slate-100 dark:divide-slate-800">
          <div v-if="filteredLogs.length === 0" class="p-6 text-sm text-slate-400 text-center">尚無公開分享操作紀錄</div>
          <div v-for="log in filteredLogs" :key="log.id" class="px-5 py-3 flex items-center justify-between gap-4 text-sm">
            <div>
              <span>{{ log.detail }}</span>
              <span class="text-xs px-2 py-0.5 ml-2 rounded bg-slate-100 dark:bg-slate-800 text-slate-500">{{ log.action }}</span>
            </div>
            <div class="text-xs text-slate-400 shrink-0">{{ new Date(log.created_at).toLocaleString('zh-TW') }}</div>
          </div>
        </div>
      </div>
    </div>

    <!-- 一般檔案清單（最近使用 / 已加星號 / 垃圾桶）—— 皆支援直接點擊預覽 -->
    <div v-else class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
      <table class="w-full text-sm text-left">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
          <tr>
            <th class="px-4 py-3 w-10">
              <input type="checkbox" :checked="allSelected" @change="toggleSelectAll" />
            </th>
            <th class="px-5 py-3">名稱</th>
            <th class="px-5 py-3">大小</th>
            <th class="px-5 py-3">時間</th>
            <th class="px-5 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="files.length === 0">
            <td colspan="5" class="px-5 py-10 text-center text-slate-400">目前沒有任何項目</td>
          </tr>
          <tr
            v-for="f in files"
            :key="f.id"
            class="hover:bg-slate-50 dark:hover:bg-slate-800/40"
            :class="selectedIds.includes(f.id) ? 'bg-blue-50/50 dark:bg-blue-950/20' : ''"
          >
            <td class="px-4 py-3.5">
              <input type="checkbox" :checked="selectedIds.includes(f.id)" @change="toggleSelect(f.id)" />
            </td>
            <td class="px-5 py-3.5 font-medium">
              <button
                v-if="!f.is_dir"
                type="button"
                class="text-left hover:text-blue-600 underline-offset-2 hover:underline"
                @click="previewFile = f"
              >
                {{ f.name }}
              </button>
              <span v-else>{{ f.name }}</span>
            </td>
            <td class="px-5 py-3.5 text-slate-500">{{ f.is_dir ? '資料夾' : formatBytes(f.size_bytes) }}</td>
            <td class="px-5 py-3.5 text-slate-500">{{ new Date(f.updated_at).toLocaleString('zh-TW') }}</td>
            <td class="px-5 py-3.5 text-right space-x-2">
              <button
                v-if="!f.is_dir"
                type="button"
                class="text-xs px-3 py-1 rounded border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/40"
                @click="previewFile = f"
              >
                查看
              </button>
              <template v-if="mode === 'trash'">
                <button type="button" class="text-xs px-3 py-1 rounded bg-blue-600 text-white" @click="restore(f.id)">還原</button>
                <button type="button" class="text-xs px-3 py-1 rounded border border-rose-300 text-rose-600" @click="permanentDelete(f)">永久刪除</button>
              </template>
              <template v-else>
                <button
                  type="button"
                  :disabled="isPackingZip"
                  class="text-xs px-3 py-1 rounded border border-slate-300 dark:border-slate-700 disabled:opacity-40"
                  @click="f.is_dir ? downloadFolderZip(f) : download(f)"
                >
                  {{ f.is_dir ? '下載 ZIP' : '下載' }}
                </button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 建立檔案收集連結彈窗（可自由選擇目標硬碟與資料夾） -->
    <FileRequestCreateModal
      :open="createRequestModalOpen"
      :drives="auth.drives"
      @close="createRequestModalOpen = false"
      @created="handleRequestCreated"
    />

    <!-- 共用檔案預覽 Modal -->
    <FilePreviewModal
      :file="previewFile"
      :allow-edit="mode !== 'trash'"
      @close="previewFile = null"
      @saved="load"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import { apiRequest, formatBytes } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { useConfirm } from '@/composables/useConfirm'
import { copyToClipboard } from '@/utils/clipboard'
import { downloadItemsAsZip, triggerBrowserDownload } from '@/utils/archiveDownload'
import FilePreviewModal, { type PreviewFileInput } from '@/components/FilePreviewModal.vue'
import FileRequestCreateModal from '@/components/FileRequestCreateModal.vue'

interface FileItem {
  id: string
  name: string
  mime_type?: string
  is_dir: boolean
  size_bytes: number
  updated_at: string
}

interface ShareItem {
  id: string
  token: string
  share_type: string
  drive_id: string
  file_id?: string
  file_name: string
  has_password?: boolean
  expires_at?: string
  created_at?: string
  download_count: number
  max_downloads: number
  revoked: boolean
}

const route = useRoute()
const auth = useAuthStore()
const { confirmDelete } = useConfirm()
const mode = computed(() => (route.meta.specialMode as string) || 'recent')
const isRequestsMode = computed(() => route.name === 'requests')
const createRequestModalOpen = ref(false)
const newlyCreatedRequestUrl = ref('')
const newlyCreatedRequestTarget = ref('')
const files = ref<FileItem[]>([])
const shares = ref<ShareItem[]>([])
const myLogs = ref<{ id: string; action: string; detail: string; created_at: string }[]>([])
const copiedShareId = ref('')
const selectedIds = ref<string[]>([])
const previewFile = ref<PreviewFileInput | null>(null)
const isPackingZip = ref(false)
const busyAction = ref(false)
const actionError = ref('')

const allSelected = computed(() => files.value.length > 0 && selectedIds.value.length === files.value.length)

const title = computed(() => {
  switch (mode.value) {
    case 'starred':
      return '已加星號'
    case 'trash':
      return '垃圾桶'
    case 'shares':
      return route.name==='requests'?'檔案收集':'我的分享'
    default:
      return '最近使用'
  }
})

const subtitle = computed(() => {
  switch (mode.value) {
    case 'trash':
      return '可直接查看、勾選批次還原或永久清理實體物件'
    case 'shares':
      return isRequestsMode.value
        ? '建立匿名上傳連結讓外部人士提交檔案至指定資料夾（不可檢視既有檔案）'
        : '管理對外公開的檔案下載與預覽連結、密碼保護、下載次數與有效期限'
    default:
      return '點擊檔名或「查看」即可直接線上預覽檔案'
  }
})

// 依頁面類型過濾操作紀錄，避免 /requests 與 /shares 呈現完全相同的紀錄清單
const filteredLogs = computed(() => {
  return myLogs.value.filter((log) => {
    const isShareAction = log.action.startsWith('share.')
    if (!isShareAction) return false
    const mentionsRequest = /request|收集/i.test(log.detail || '')
    return isRequestsMode.value ? mentionsRequest : !mentionsRequest
  })
})

function driveNameById(driveId: string): string {
  return auth.drives.find((d) => d.id === driveId)?.name || '個人硬碟'
}

async function copyRawUrl(url: string) {
  const ok = await copyToClipboard(url)
  if (!ok) {
    actionError.value = '無法存取剪貼簿，請手動選取網址複製'
    return
  }
  copiedShareId.value = 'new-request'
  setTimeout(() => {
    if (copiedShareId.value === 'new-request') copiedShareId.value = ''
  }, 2000)
}

async function handleRequestCreated(payload: { shareUrl: string; targetLabel: string }) {
  newlyCreatedRequestUrl.value = payload.shareUrl
  newlyCreatedRequestTarget.value = payload.targetLabel
  await load()
}

function toggleSelect(id: string) {
  if (selectedIds.value.includes(id)) {
    selectedIds.value = selectedIds.value.filter((x) => x !== id)
  } else {
    selectedIds.value.push(id)
  }
}

function toggleSelectAll() {
  selectedIds.value = allSelected.value ? [] : files.value.map((f) => f.id)
}

async function load() {
  selectedIds.value = []
  if (mode.value === 'shares') {
    if (auth.drives.length === 0) {
      await auth.loadUserDrives().catch(() => {})
    }
    const [shRes, logRes] = await Promise.all([
      apiRequest<{ shares: ShareItem[] }>('/api/v1/shares'),
      apiRequest<{ logs: { id: string; action: string; detail: string; created_at: string }[] }>('/api/v1/me/activity-logs'),
    ])
    shares.value = (shRes.shares || []).filter(x=>(x.share_type==='request')===(route.name==='requests'))
    myLogs.value = logRes.logs || []
    return
  }
  const res = await apiRequest<{ files: FileItem[] }>(`/api/v1/files/${mode.value}`)
  files.value = res.files || []
}

async function copyShareLink(sh: ShareItem) {
  const full = `${window.location.origin}${sh.share_type === 'request' ? `/request/${sh.token}` : `/s/${sh.token}`}`
  const ok = await copyToClipboard(full)
  if (!ok) {
    actionError.value = '無法存取剪貼簿，請手動選取網址複製'
    return
  }
  copiedShareId.value = sh.id
  setTimeout(() => {
    if (copiedShareId.value === sh.id) copiedShareId.value = ''
  }, 2000)
}

async function restore(id: string) {
  if (busyAction.value) return
  actionError.value = ''
  busyAction.value = true
  try {
    await apiRequest(`/api/v1/files/${id}/restore`, { method: 'POST' })
    await load()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '還原項目失敗'
  } finally {
    busyAction.value = false
  }
}

async function permanentDelete(f: FileItem) {
  if (busyAction.value) return
  const confirmed = await confirmDelete({
    title: '永久刪除項目',
    message: `確定要永久刪除「${f.name}」嗎？`,
    detail: '此操作將同時清除儲存節點上的實體檔案且無法還原。',
    confirmText: '永久刪除',
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = true
  try {
    await apiRequest(`/api/v1/files/${f.id}?permanent=true`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '永久刪除失敗'
  } finally {
    busyAction.value = false
  }
}

async function batchRestore() {
  if (selectedIds.value.length === 0 || busyAction.value) return
  actionError.value = ''
  busyAction.value = true
  let succeeded = 0
  try {
    for (const id of selectedIds.value) {
      await apiRequest(`/api/v1/files/${id}/restore`, { method: 'POST' })
      succeeded++
    }
  } catch (err) {
    actionError.value = `批次還原中斷（已成功 ${succeeded} / ${selectedIds.value.length} 項）：${err instanceof Error ? err.message : '操作失敗'}`
  } finally {
    busyAction.value = false
    await load()
  }
}

async function batchPermanentDelete() {
  if (selectedIds.value.length === 0 || busyAction.value) return
  const confirmed = await confirmDelete({
    title: '批次永久刪除',
    message: `確定要永久刪除已勾選的 ${selectedIds.value.length} 個項目嗎？`,
    detail: '此操作將徹底清除實體儲存物件，刪除後無法還原。',
    confirmText: `永久刪除 (${selectedIds.value.length})`,
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = true
  let succeeded = 0
  try {
    for (const id of selectedIds.value) {
      await apiRequest(`/api/v1/files/${id}?permanent=true`, { method: 'DELETE' })
      succeeded++
    }
  } catch (err) {
    actionError.value = `批次刪除中斷（已刪除 ${succeeded} / ${selectedIds.value.length} 項）：${err instanceof Error ? err.message : '操作失敗'}`
  } finally {
    busyAction.value = false
    await load()
  }
}

async function emptyTrash() {
  if (files.value.length === 0 || busyAction.value) return
  const confirmed = await confirmDelete({
    title: '清空垃圾桶',
    message: `確定要清空垃圾桶內全部 ${files.value.length} 個項目嗎？`,
    detail: '所有項目與對應的實體檔案將被永久移除，此操作無法還原。',
    confirmText: '確認清空垃圾桶',
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = true
  let succeeded = 0
  const total = files.value.length
  try {
    for (const f of files.value) {
      await apiRequest(`/api/v1/files/${f.id}?permanent=true`, { method: 'DELETE' })
      succeeded++
    }
  } catch (err) {
    actionError.value = `清空垃圾桶中斷（已刪除 ${succeeded} / ${total} 項）：${err instanceof Error ? err.message : '操作失敗'}`
  } finally {
    busyAction.value = false
    await load()
  }
}

async function download(f: FileItem) {
  actionError.value = ''
  try {
    const res = await apiRequest<{ url: string }>(`/api/v1/files/${f.id}/download-ticket`, {
      method: 'POST',
      body: JSON.stringify({ purpose: 'download' }),
    })
    triggerBrowserDownload(res.url, f.name)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '下載檔案失敗'
  }
}

async function downloadFolderZip(f: FileItem) {
  if (isPackingZip.value) return
  actionError.value = ''
  isPackingZip.value = true
  try {
    await downloadItemsAsZip([f.id], `${f.name}.zip`)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '打包資料夾為 ZIP 失敗'
  } finally {
    isPackingZip.value = false
  }
}

async function batchDownloadZip() {
  if (selectedIds.value.length === 0 || isPackingZip.value) return
  actionError.value = ''
  isPackingZip.value = true
  try {
    await downloadItemsAsZip(selectedIds.value)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '批次打包 ZIP 下載失敗'
  } finally {
    isPackingZip.value = false
  }
}

async function revokeShare(sh: ShareItem) {
  if (busyAction.value) return
  const label = sh.file_name || (sh.share_type === 'request' ? '檔案收集連結' : sh.share_type)
  const confirmed = await confirmDelete({
    title: '撤銷分享連結',
    message: `確定要撤銷「${label}」的分享連結嗎？`,
    detail: '撤銷後該連結將立即失效，外部人員將無法再透過此連結存取或上傳。',
    confirmText: '確認撤銷',
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = true
  try {
    await apiRequest(`/api/v1/shares/${sh.id}`, { method: 'DELETE' })
    await load()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '撤銷分享連結失敗'
  } finally {
    busyAction.value = false
  }
}

watch(mode, load)
onMounted(load)
</script>
