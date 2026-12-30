<template>
  <section class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-5 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-bold text-base">完整備份與災難復原（DB + 實體檔案增量倉庫）</h2>
        <p class="text-xs text-slate-500 mt-0.5">
          採內容尋址增量去重與唯讀保存，支援快照完整性 SHA-256 驗證、遠端 S3 推送、以及單一使用者／單一資料夾非破壞性還原
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="running"
          class="px-3.5 py-2 text-xs font-medium rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white"
          @click="runFullBackup(false)"
        >
          {{ running ? '增量備份執行中...' : '立即執行完整增量備份' }}
        </button>
        <button
          v-if="policy.remote_s3_url"
          type="button"
          :disabled="running"
          class="px-3.5 py-2 text-xs font-medium rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white"
          @click="runFullBackup(true)"
        >
          備份並推送 S3
        </button>
      </div>
    </div>

    <div
      v-if="message"
      class="p-3 rounded-xl text-xs border"
      :class="isError ? 'bg-rose-50 dark:bg-rose-950/40 border-rose-300 dark:border-rose-800 text-rose-700 dark:text-rose-200' : 'bg-emerald-50 dark:bg-emerald-950/40 border-emerald-300 dark:border-emerald-800 text-emerald-800 dark:text-emerald-200'"
    >
      {{ message }}
    </div>

    <!-- 保留天數與遠端 S3 策略設定 -->
    <form class="p-4 rounded-xl bg-slate-50 dark:bg-slate-800/50 border border-slate-200 dark:border-slate-700 grid grid-cols-1 md:grid-cols-12 gap-3 text-xs items-end" @submit.prevent="savePolicy">
      <div class="md:col-span-2">
        <label class="block font-medium mb-1 text-slate-600 dark:text-slate-300">保留天數</label>
        <input
          v-model.number="policy.retention_days"
          type="number"
          min="1"
          max="3650"
          class="w-full px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
        />
      </div>
      <div class="md:col-span-5">
        <label class="block font-medium mb-1 text-slate-600 dark:text-slate-300">遠端 S3 相容備份端點 URL（選填）</label>
        <input
          v-model="policy.remote_s3_url"
          type="url"
          placeholder="https://backup.example.com/s3/myclaud-vault"
          class="w-full px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
        />
      </div>
      <div class="md:col-span-3">
        <label class="block font-medium mb-1 text-slate-600 dark:text-slate-300">
          遠端認證 Token{{ policy.has_remote_s3_auth ? '（已設定，留空不變）' : '' }}
        </label>
        <input
          v-model="remoteTokenInput"
          type="password"
          placeholder="Bearer Token / API Key"
          class="w-full px-2.5 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
        />
      </div>
      <div class="md:col-span-2 flex justify-end">
        <button type="submit" class="w-full px-3 py-1.5 rounded-lg bg-slate-800 dark:bg-slate-700 hover:bg-slate-900 text-white font-medium">
          儲存策略
        </button>
      </div>
    </form>

    <!-- 快照清單 -->
    <div class="overflow-x-auto border border-slate-200 dark:border-slate-800 rounded-xl">
      <table class="w-full text-xs text-left">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-slate-500 uppercase">
          <tr>
            <th class="px-4 py-2.5">快照 ID / 建立時間</th>
            <th class="px-4 py-2.5">檔案與增量去重</th>
            <th class="px-4 py-2.5">資料量 / DB</th>
            <th class="px-4 py-2.5">完整性狀態</th>
            <th class="px-4 py-2.5 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="snapshots.length === 0">
            <td colspan="5" class="px-4 py-8 text-center text-slate-400">
              尚未建立任何完整增量快照，點擊右上方「立即執行完整增量備份」建立第一份快照。
            </td>
          </tr>
          <tr v-for="snap in snapshots" :key="snap.snapshot_id">
            <td class="px-4 py-3">
              <div class="font-mono font-semibold text-slate-800 dark:text-slate-200 flex items-center gap-2">
                <span>{{ snap.snapshot_id }}</span>
                <span
                  v-if="snap.status === 'running'"
                  class="px-2 py-0.5 rounded-full text-[11px] bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300 animate-pulse"
                >
                  備份中 {{ Math.round(snap.progress || 0) }}%
                </span>
                <span
                  v-else-if="snap.status === 'failed'"
                  class="px-2 py-0.5 rounded-full text-[11px] bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300"
                >
                  失敗
                </span>
              </div>
              <div class="text-slate-400 mt-0.5">{{ new Date(snap.created_at).toLocaleString('zh-TW') }}</div>
              <!-- 執行中即時進度條（狀態持久化於磁碟，重新整理頁面仍會持續顯示） -->
              <div v-if="snap.status === 'running'" class="mt-2 space-y-1 max-w-xs">
                <UsageBar label="備份進度" :value="snap.progress||0"/>
                <div class="text-[11px] text-blue-600 dark:text-blue-400">
                  <template v-if="snap.total_files > 0">
                    已處理 {{ snap.processed_files || 0 }} / {{ snap.total_files }} 檔（{{ Math.round(snap.progress || 0) }}%）
                  </template>
                  <template v-else>
                    正在掃描資料庫與硬碟目錄結構...
                  </template>
                </div>
              </div>
              <div v-if="snap.status === 'failed' && snap.error_message" class="text-[11px] text-rose-500 mt-1">
                {{ snap.error_message }}
              </div>
            </td>
            <td class="px-4 py-3">
              <div>{{ snap.total_files }} 檔 / {{ snap.total_folders }} 資料夾</div>
              <div class="text-slate-400 mt-0.5">
                新增物件 {{ snap.new_objects }} · 增量去重 {{ snap.reused_objects }}
                <span v-if="snap.pushed_to_s3" class="ml-1 text-blue-600 font-medium">· S3 已同步</span>
              </div>
            </td>
            <td class="px-4 py-3">
              <div>{{ formatBytes(snap.total_data_bytes) }}</div>
              <div class="text-slate-400 mt-0.5">DB {{ formatBytes(snap.db_size_bytes) }}</div>
            </td>
            <td class="px-4 py-3">
              <span
                v-if="snap.status === 'running'"
                class="px-2 py-0.5 rounded-full bg-blue-50 text-blue-600 dark:bg-blue-950/60 dark:text-blue-300 font-medium"
              >
                執行中...
              </span>
              <span
                v-else-if="snap.status === 'failed'"
                class="px-2 py-0.5 rounded-full bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300 font-semibold"
              >
                備份失敗
              </span>
              <span
                v-else-if="snap.last_verify_valid === true"
                class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300 font-semibold"
              >
                <CheckCircle2 class="w-3.5 h-3.5" />
                驗證通過
              </span>
              <span
                v-else-if="snap.last_verify_valid === false"
                class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300 font-semibold"
              >
                <XCircle class="w-3.5 h-3.5" />
                發現異常
              </span>
              <span v-else class="text-slate-400">尚未驗證</span>
            </td>
            <td class="px-4 py-3 text-right space-x-1.5 whitespace-nowrap">
              <button
                type="button"
                :disabled="snap.status === 'running' || snap.status === 'failed' || verifyingId === snap.snapshot_id"
                class="px-2.5 py-1 rounded border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30 disabled:opacity-40"
                @click="verifySnapshot(snap.snapshot_id)"
              >
                {{ verifyingId === snap.snapshot_id ? '驗證中...' : '驗證完整性' }}
              </button>
              <button
                type="button"
                :disabled="snap.status === 'running' || snap.status === 'failed'"
                class="px-2.5 py-1 rounded bg-amber-600 hover:bg-amber-700 disabled:opacity-40 text-white"
                @click="openRestoreModal(snap.snapshot_id)"
              >
                精準還原
              </button>
              <button
                type="button"
                :disabled="snap.status === 'running'"
                class="px-2.5 py-1 rounded border border-rose-300 dark:border-rose-800 text-rose-600 hover:bg-rose-50 dark:hover:bg-rose-950/30 disabled:opacity-40"
                @click="deleteSnapshot(snap.snapshot_id)"
              >
                刪除
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 精準還原 Modal（單一使用者 / 整顆虛擬硬碟 / 可展開資料夾樹） -->
    <div
      v-if="restoreSnapId"
      class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4"
      @click.self="restoreSnapId = ''"
    >
      <form class="bg-white dark:bg-slate-900 rounded-2xl max-w-2xl w-full p-6 space-y-4 shadow-2xl max-h-[88vh] flex flex-col" @submit.prevent="submitRestore">
        <div class="flex items-center justify-between gap-2 shrink-0">
          <h3 class="font-bold text-base truncate">精準還原快照：{{ restoreSnapId }}</h3>
          <button type="button" class="text-xs px-2.5 py-1 rounded border whitespace-nowrap" @click="restoreSnapId = ''">關閉</button>
        </div>

        <p class="text-xs text-slate-500 shrink-0">
          還原的檔案與資料夾會自動建立在目標硬碟根目錄的獨立「<code>還原-時間戳</code>」資料夾中，不會覆蓋使用者現有資料。
        </p>

        <!-- 三種還原模式切換 -->
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-2 text-xs shrink-0">
          <button
            type="button"
            class="px-3 py-2 rounded-xl border text-left transition"
            :class="restoreScope === 'user' ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40 text-blue-700 dark:text-blue-300 font-semibold' : 'border-slate-200 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800'"
            @click="restoreScope = 'user'"
          >
            <div>1. 單一使用者</div>
            <div class="text-[11px] font-normal text-slate-400 mt-0.5">還原該使用者的全部檔案</div>
          </button>
          <button
            type="button"
            class="px-3 py-2 rounded-xl border text-left transition"
            :class="restoreScope === 'drive' ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40 text-blue-700 dark:text-blue-300 font-semibold' : 'border-slate-200 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800'"
            @click="restoreScope = 'drive'"
          >
            <div>2. 整顆虛擬空間</div>
            <div class="text-[11px] font-normal text-slate-400 mt-0.5">回滾整顆被分發的虛擬硬碟</div>
          </button>
          <button
            type="button"
            class="px-3 py-2 rounded-xl border text-left transition"
            :class="restoreScope === 'folder' ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40 text-blue-700 dark:text-blue-300 font-semibold' : 'border-slate-200 dark:border-slate-700 hover:bg-slate-50 dark:hover:bg-slate-800'"
            @click="restoreScope = 'folder'"
          >
            <div>3. 單一資料夾（展開樹）</div>
            <div class="text-[11px] font-normal text-slate-400 mt-0.5">展開使用者與硬碟挑選資料夾</div>
          </button>
        </div>

        <!-- 內容選擇區（可捲動） -->
        <div class="flex-1 overflow-y-auto border border-slate-200 dark:border-slate-800 rounded-xl p-3 space-y-2 text-xs min-h-[220px]">
          <!-- 模式 1：單一使用者 -->
          <template v-if="restoreScope === 'user'">
            <div v-if="restoreUsers.length === 0" class="py-8 text-center text-slate-400">此快照中沒有可還原的使用者資料</div>
            <button
              v-for="u in restoreUsers"
              :key="u.user_id"
              type="button"
              class="w-full px-3.5 py-2.5 rounded-xl border text-left flex items-center justify-between gap-2 transition"
              :class="restoreUserId === u.user_id ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40' : 'border-slate-200 dark:border-slate-800 hover:bg-slate-50 dark:hover:bg-slate-800/50'"
              @click="restoreUserId = u.user_id"
            >
              <div>
                <div class="font-semibold text-slate-800 dark:text-slate-100 flex items-center gap-1.5">
                  <User class="w-4 h-4 text-blue-500 shrink-0" />
                  <span>{{ u.username }}</span>
                  <span v-if="u.email" class="font-normal text-slate-400">({{ u.email }})</span>
                </div>
                <div class="text-[11px] text-slate-400 mt-0.5 pl-5.5">
                  {{ u.drive_count }} 顆虛擬硬碟 · 共 {{ u.file_count }} 個檔案
                </div>
              </div>
              <span v-if="restoreUserId === u.user_id" class="inline-flex items-center gap-1 text-blue-600 font-semibold shrink-0">
                <Check class="w-3.5 h-3.5" /> 已選取
              </span>
            </button>
          </template>

          <!-- 模式 2：整顆虛擬空間（按使用者展開列出每顆被分發的硬碟） -->
          <template v-else-if="restoreScope === 'drive'">
            <div v-if="restoreUsers.length === 0" class="py-8 text-center text-slate-400">此快照中沒有可還原的虛擬硬碟</div>
            <div v-for="u in restoreUsers" :key="u.user_id" class="space-y-1">
              <button
                type="button"
                class="w-full px-2.5 py-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center gap-1.5 font-semibold text-slate-700 dark:text-slate-200"
                @click="toggleExpand('u:' + u.user_id)"
              >
                <ChevronDown v-if="isExpanded('u:' + u.user_id)" class="w-4 h-4 text-slate-400 shrink-0" />
                <ChevronRight v-else class="w-4 h-4 text-slate-400 shrink-0" />
                <User class="w-4 h-4 text-blue-500 shrink-0" />
                <span>{{ u.username }}</span>
                <span v-if="u.email" class="font-normal text-slate-400">({{ u.email }})</span>
              </button>
              <div v-if="isExpanded('u:' + u.user_id)" class="pl-6 space-y-1">
                <button
                  v-for="d in drivesOfUser(u.user_id)"
                  :key="d.drive_id"
                  type="button"
                  class="w-full px-3 py-2 rounded-xl border text-left flex items-center justify-between gap-2 transition"
                  :class="restoreDriveId === d.drive_id ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40' : 'border-slate-200 dark:border-slate-800 hover:bg-slate-50 dark:hover:bg-slate-800/50'"
                  @click="restoreDriveId = d.drive_id"
                >
                  <div>
                    <div class="font-semibold text-slate-800 dark:text-slate-100 flex items-center gap-1.5">
                      <HardDrive class="w-4 h-4 text-emerald-500 shrink-0" />
                      <span>{{ d.drive_name }}</span>
                    </div>
                    <div class="text-[11px] text-slate-400 mt-0.5 pl-5.5">
                      所屬：{{ d.owner_username }} · {{ d.file_count }} 個檔案 / {{ d.folder_count }} 個資料夾
                    </div>
                  </div>
                  <span v-if="restoreDriveId === d.drive_id" class="inline-flex items-center gap-1 text-blue-600 font-semibold shrink-0">
                    <Check class="w-3.5 h-3.5" /> 已選取
                  </span>
                </button>
              </div>
            </div>
          </template>

          <!-- 模式 3：單一資料夾（使用者 -> 虛擬硬碟 -> 多層可展開資料夾樹） -->
          <template v-else>
            <div v-if="restoreFolders.length === 0" class="py-8 text-center text-slate-400">此快照中沒有可還原的子資料夾</div>
            <div v-for="u in restoreUsers" :key="u.user_id" class="space-y-1">
              <button
                type="button"
                class="w-full px-2.5 py-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center gap-1.5 font-semibold text-slate-700 dark:text-slate-200"
                @click="toggleExpand('u:' + u.user_id)"
              >
                <ChevronDown v-if="isExpanded('u:' + u.user_id)" class="w-4 h-4 text-slate-400 shrink-0" />
                <ChevronRight v-else class="w-4 h-4 text-slate-400 shrink-0" />
                <User class="w-4 h-4 text-blue-500 shrink-0" />
                <span>{{ u.username }}</span>
                <span v-if="u.email" class="font-normal text-slate-400">({{ u.email }})</span>
              </button>

              <div v-if="isExpanded('u:' + u.user_id)" class="pl-5 space-y-1">
                <div v-for="d in drivesOfUser(u.user_id)" :key="d.drive_id" class="space-y-1">
                  <button
                    type="button"
                    class="w-full px-2.5 py-1.5 rounded-lg hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center gap-1.5 font-medium text-slate-700 dark:text-slate-200"
                    @click="toggleExpand('d:' + d.drive_id)"
                  >
                    <ChevronDown v-if="isExpanded('d:' + d.drive_id)" class="w-4 h-4 text-slate-400 shrink-0" />
                    <ChevronRight v-else class="w-4 h-4 text-slate-400 shrink-0" />
                    <HardDrive class="w-4 h-4 text-emerald-500 shrink-0" />
                    <span>{{ d.drive_name }}</span>
                    <span class="text-[11px] text-slate-400">（{{ d.folder_count }} 個資料夾）</span>
                  </button>

                  <div v-if="isExpanded('d:' + d.drive_id)" class="pl-4 space-y-0.5">
                    <div
                      v-for="row in visibleFolderTreeRows(d.drive_id)"
                      :key="row.folder.id"
                      class="flex items-center gap-1 rounded-lg transition"
                      :style="{ paddingLeft: `${row.depth * 16}px` }"
                      :class="restoreFolderId === row.folder.id ? 'bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-300 font-semibold' : 'hover:bg-slate-50 dark:hover:bg-slate-800/60'"
                    >
                      <button
                        v-if="row.hasChildren"
                        type="button"
                        class="w-5 h-6 flex items-center justify-center text-slate-400 hover:text-slate-700 shrink-0"
                        @click.stop="toggleExpand('f:' + row.folder.id)"
                      >
                        <ChevronDown v-if="isExpanded('f:' + row.folder.id)" class="w-3.5 h-3.5" />
                        <ChevronRight v-else class="w-3.5 h-3.5" />
                      </button>
                      <span v-else class="w-5 shrink-0" />
                      <button
                        type="button"
                        class="flex-1 py-1.5 pr-2 text-left flex items-center justify-between gap-2 min-w-0"
                        @click="restoreFolderId = row.folder.id"
                      >
                        <span class="inline-flex items-center gap-1.5 truncate">
                          <Folder class="w-4 h-4 text-amber-500 shrink-0" />
                          <span class="truncate">{{ row.folder.name }}</span>
                        </span>
                        <span class="text-[11px] font-mono text-slate-400 truncate max-w-[200px]">{{ row.folder.path }}</span>
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </template>
        </div>

        <!-- 已選目標摘要 -->
        <div v-if="selectedRestoreSummary" class="px-3 py-2 rounded-lg bg-slate-50 dark:bg-slate-800/60 text-xs text-slate-600 dark:text-slate-300 shrink-0">
          已選擇還原目標：<strong class="text-slate-900 dark:text-slate-100">{{ selectedRestoreSummary }}</strong>
        </div>

        <div class="flex justify-end gap-2 pt-1 shrink-0">
          <button type="button" class="px-3.5 py-2 text-xs rounded-lg border" @click="restoreSnapId = ''">取消</button>
          <button
            type="submit"
            :disabled="restoring || !canSubmitRestore"
            class="px-4 py-2 text-xs rounded-lg bg-amber-600 hover:bg-amber-700 disabled:opacity-40 text-white font-medium"
          >
            {{ restoring ? '還原中...' : '確認執行非破壞性還原' }}
          </button>
        </div>
      </form>
    </div>
  </section>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { Check, CheckCircle2, ChevronDown, ChevronRight, Folder, HardDrive, User, XCircle } from 'lucide-vue-next'
import { apiRequest, formatBytes } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'

interface SnapshotItem {
  snapshot_id: string
  type: string
  status?: 'running' | 'completed' | 'failed'
  progress?: number
  processed_files?: number
  error_message?: string
  created_at: string
  db_size_bytes: number
  total_files: number
  total_folders: number
  new_objects: number
  reused_objects: number
  total_data_bytes: number
  pushed_to_s3: boolean
  last_verify_valid?: boolean
}

const emit = defineEmits<{ changed: [] }>()
const { confirmDelete } = useConfirm()

const snapshots = ref<SnapshotItem[]>([])
const policy = ref({
  retention_days: 30,
  remote_s3_url: '',
  has_remote_s3_auth: false,
})
const remoteTokenInput = ref('')
const running = ref(false)
const verifyingId = ref('')
const message = ref('')
const isError = ref(false)

interface RestoreUserOption {
  user_id: string
  username: string
  email: string
  drive_count: number
  file_count: number
}

interface RestoreDriveOption {
  drive_id: string
  drive_name: string
  owner_user_id: string
  owner_username: string
  owner_email: string
  file_count: number
  folder_count: number
}

interface RestoreFolderOption {
  id: string
  parent_id: string
  name: string
  path: string
  drive_id: string
  drive_name: string
  owner_user_id: string
  owner_username: string
  owner_email: string
}

const restoreSnapId = ref('')
const restoreScope = ref<'user' | 'drive' | 'folder'>('user')
const restoreUserId = ref('')
const restoreDriveId = ref('')
const restoreFolderId = ref('')
const restoreUsers = ref<RestoreUserOption[]>([])
const restoreDrives = ref<RestoreDriveOption[]>([])
const restoreFolders = ref<RestoreFolderOption[]>([])
const expandedKeys = ref<Record<string, boolean>>({})
const restoring = ref(false)
let pollTimer: ReturnType<typeof setInterval> | null = null

function toggleExpand(key: string) {
  expandedKeys.value = {
    ...expandedKeys.value,
    [key]: !expandedKeys.value[key],
  }
}

function isExpanded(key: string): boolean {
  return Boolean(expandedKeys.value[key])
}

function drivesOfUser(userId: string): RestoreDriveOption[] {
  return restoreDrives.value.filter((d) => d.owner_user_id === userId)
}

function visibleFolderTreeRows(driveId: string): Array<{ folder: RestoreFolderOption; depth: number; hasChildren: boolean }> {
  const inDrive = restoreFolders.value.filter((f) => f.drive_id === driveId)
  const childrenMap = new Map<string, RestoreFolderOption[]>()
  for (const f of inDrive) {
    const key = f.parent_id || ''
    const list = childrenMap.get(key) || []
    list.push(f)
    childrenMap.set(key, list)
  }
  const rows: Array<{ folder: RestoreFolderOption; depth: number; hasChildren: boolean }> = []
  const walk = (parentId: string, depth: number) => {
    const list = childrenMap.get(parentId) || []
    for (const folder of list) {
      const sub = childrenMap.get(folder.id) || []
      const hasChildren = sub.length > 0
      rows.push({ folder, depth, hasChildren })
      if (hasChildren && isExpanded('f:' + folder.id)) {
        walk(folder.id, depth + 1)
      }
    }
  }
  walk('', 0)
  return rows
}

const canSubmitRestore = computed(() => {
  if (restoreScope.value === 'user') return Boolean(restoreUserId.value)
  if (restoreScope.value === 'drive') return Boolean(restoreDriveId.value)
  return Boolean(restoreFolderId.value)
})

const selectedRestoreSummary = computed(() => {
  if (restoreScope.value === 'user') {
    const u = restoreUsers.value.find((x) => x.user_id === restoreUserId.value)
    return u ? `使用者 ${u.username}${u.email ? ` (${u.email})` : ''} 的全部空間` : ''
  }
  if (restoreScope.value === 'drive') {
    const d = restoreDrives.value.find((x) => x.drive_id === restoreDriveId.value)
    return d ? `${d.owner_username} / 虛擬硬碟「${d.drive_name}」（整顆空間）` : ''
  }
  const f = restoreFolders.value.find((x) => x.id === restoreFolderId.value)
  return f ? `${f.owner_username} / ${f.drive_name}${f.path}` : ''
})

function syncPollingState() {
  const hasRunning = snapshots.value.some((s) => s.status === 'running')
  if (hasRunning && pollTimer === null) {
    pollTimer = setInterval(() => {
      void loadBackups(true)
    }, 1200)
  } else if (!hasRunning && pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
    emit('changed')
  }
}

async function loadBackups(silent = false) {
  try {
    const res = await apiRequest<{
      snapshots: SnapshotItem[]
      policy: typeof policy.value
    }>('/api/v1/admin/backups')
    snapshots.value = res.snapshots || []
    if (res.policy) {
      policy.value = res.policy
    }
    syncPollingState()
  } catch (err) {
    if (!silent) {
      isError.value = true
      message.value = err instanceof Error ? err.message : '讀取備份清單失敗'
    }
  }
}

async function runFullBackup(pushS3: boolean) {
  running.value = true
  isError.value = false
  message.value = ''
  try {
    const res = await apiRequest<{ snapshot: SnapshotItem }>('/api/v1/admin/backups/full', {
      method: 'POST',
      body: JSON.stringify({ push_s3: pushS3, async: true }),
    })
    // 立即將進行中的快照置於列表最上方並啟動自動輪詢（重新整理網頁也會從後端持續讀取進度）
    if (res.snapshot) {
      snapshots.value = [res.snapshot, ...snapshots.value.filter((s) => s.snapshot_id !== res.snapshot.snapshot_id)]
      message.value = `已啟動背景完整增量備份：${res.snapshot.snapshot_id}（可自由切換或重新整理頁面，進度不會中斷）。`
    }
    syncPollingState()
    emit('changed')
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '啟動完整增量備份失敗'
  } finally {
    running.value = false
  }
}

async function savePolicy() {
  isError.value = false
  message.value = ''
  try {
    await apiRequest('/api/v1/admin/backups/policy', {
      method: 'PUT',
      body: JSON.stringify({
        retention_days: policy.value.retention_days,
        remote_s3_url: policy.value.remote_s3_url,
        remote_s3_token: remoteTokenInput.value,
      }),
    })
    remoteTokenInput.value = ''
    message.value = '備份保留天數與遠端 S3 策略已保存。'
    await loadBackups()
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '儲存備份策略失敗'
  }
}

async function verifySnapshot(snapId: string) {
  verifyingId.value = snapId
  isError.value = false
  message.value = ''
  try {
    const res = await apiRequest<{
      result: { valid: boolean; db_valid: boolean; checked_objects: number; missing_objects: string[]; corrupt_objects: string[] }
    }>(`/api/v1/admin/backups/${snapId}/verify`, { method: 'POST' })
    const r = res.result
    if (r.valid) {
      message.value = `快照 ${snapId} 完整性驗證通過（資料庫正確，已驗證 ${r.checked_objects} 個去重實體物件 SHA-256 皆無損）。`
    } else {
      isError.value = true
      message.value = `快照 ${snapId} 驗證發現異常：DB正常=${r.db_valid}，遺失 ${r.missing_objects.length} 個、損毀 ${r.corrupt_objects.length} 個物件。`
    }
    await loadBackups()
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '驗證失敗'
  } finally {
    verifyingId.value = ''
  }
}

async function openRestoreModal(snapId: string) {
  isError.value = false
  message.value = ''
  try {
    const res = await apiRequest<{
      users: RestoreUserOption[]
      drives: RestoreDriveOption[]
      folders: RestoreFolderOption[]
    }>(`/api/v1/admin/backups/${snapId}`)
    restoreUsers.value = res.users || []
    restoreDrives.value = res.drives || []
    restoreFolders.value = res.folders || []
    restoreUserId.value = restoreUsers.value[0]?.user_id || ''
    restoreDriveId.value = restoreDrives.value[0]?.drive_id || ''
    restoreFolderId.value = restoreFolders.value[0]?.id || ''
    // 預設自動展開所有使用者與硬碟第一層，讓管理員一眼就看清階層
    const initExp: Record<string, boolean> = {}
    for (const u of restoreUsers.value) initExp['u:' + u.user_id] = true
    for (const d of restoreDrives.value) initExp['d:' + d.drive_id] = true
    expandedKeys.value = initExp
    restoreScope.value = 'drive'
    restoreSnapId.value = snapId
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '讀取快照內容失敗'
  }
}

async function submitRestore() {
  if (!restoreSnapId.value || !canSubmitRestore.value) return
  restoring.value = true
  isError.value = false
  try {
    const res = await apiRequest<{
      restore_folder_name: string
      restored_files: number
      restored_folders: number
    }>(`/api/v1/admin/backups/${restoreSnapId.value}/restore`, {
      method: 'POST',
      body: JSON.stringify({
        scope: restoreScope.value,
        user_id: restoreScope.value === 'user' ? restoreUserId.value : '',
        drive_id: restoreScope.value === 'drive' ? restoreDriveId.value : '',
        folder_id: restoreScope.value === 'folder' ? restoreFolderId.value : '',
      }),
    })
    message.value = `還原完成！已還原 ${res.restored_files} 個檔案與 ${res.restored_folders} 個資料夾至獨立資料夾「${res.restore_folder_name}」。`
    restoreSnapId.value = ''
    emit('changed')
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '執行快照還原失敗'
  } finally {
    restoring.value = false
  }
}

async function deleteSnapshot(snapId: string) {
  const ok = await confirmDelete({
    title: '確認刪除備份快照',
    message: `確定要永久刪除備份快照「${snapId}」嗎？`,
    detail: '系統將移除此快照紀錄，並自動垃圾回收已不被其他快照引用的備份實體物件。',
    confirmText: '永久刪除快照',
  })
  if (!ok) return
  isError.value = false
  try {
    const res = await apiRequest<{ freed_blobs: number }>(`/api/v1/admin/backups/${snapId}`, { method: 'DELETE' })
    message.value = `已刪除快照 ${snapId}，並自動回收 ${res.freed_blobs} 個孤兒備份物件。`
    await loadBackups()
  } catch (err) {
    isError.value = true
    message.value = err instanceof Error ? err.message : '刪除快照失敗'
  }
}

onMounted(() => {
  void loadBackups()
})

onUnmounted(() => {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>
