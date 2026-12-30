<script setup lang="ts">
import { album, isAndroid } from '@/services/album'
import { computed, onMounted, ref } from 'vue'
import { CheckCircle2, CloudUpload, ImagePlus, Trash2, Wifi } from 'lucide-vue-next'
import {
  canRunPhotoBackup,
  PhotoBackupService,
  type PhotoBackupSummary,
} from '@/services/photoBackupService'
import { useDialogStore } from '@/stores/dialogStore'
import { useSessionStore } from '@/stores/sessionStore'
import { useSettingsStore } from '@/stores/settingsStore'

const session = useSessionStore()
const settingsStore = useSettingsStore()
const dialog = useDialogStore()

const photoInputRef = ref<HTMLInputElement | null>(null)
const ledgerCount = ref(0)
const running = ref(false)
const progressText = ref('')
const progressPercent = ref(0)
const lastSummary = ref<PhotoBackupSummary | null>(null)
const errorMessage = ref('')
let backupAbortController: AbortController | null = null

const backupService = computed(() => new PhotoBackupService(session.bridge.storage))

const targetDriveId = computed({
  get: () => settingsStore.settings.photoBackupDriveId || session.drives[0]?.id || '',
  set: (val: string) => {
    void settingsStore.updateSettings({ photoBackupDriveId: val })
  },
})

const folderName = computed({
  get: () => settingsStore.settings.photoBackupFolderName,
  set: (val: string) => {
    void settingsStore.updateSettings({ photoBackupFolderName: val })
  },
})

const wifiOnly = computed({
  get: () => settingsStore.settings.photoBackupWifiOnly,
  set: (val: boolean) => {
    void settingsStore.updateSettings({ photoBackupWifiOnly: val })
  },
})

const networkCheck = computed(() => canRunPhotoBackup(session.network, wifiOnly.value))

async function refreshLedgerCount() {
  const entries = await backupService.value.loadLedger()
  ledgerCount.value = entries.length
}

async function handlePhotosSelected(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files ?? [])
  input.value = ''
  if (files.length === 0) return

  errorMessage.value = ''
  lastSummary.value = null
  running.value = true
  progressPercent.value = 0
  backupAbortController = new AbortController()

  try {
    const driveId = targetDriveId.value
    if (!driveId) {
      throw new Error('尚未選擇目標備份硬碟')
    }
    const summary = await backupService.value.backupFiles({
      client: session.getClient(),
      driveId,
      folderName: folderName.value,
      files,
      network: session.network,
      wifiOnly: wifiOnly.value,
      chunkSizeBytes: settingsStore.settings.chunkSizeBytes,
      signal: backupAbortController.signal,
      onItemProgress: (idx, total, name, status) => {
        const label = status === 'skipped' ? '略過重複' : status === 'done' ? '完成' : '上傳中'
        progressText.value = `(${idx}/${total}) ${label}：${name}`
        progressPercent.value = total > 0 ? Math.min(100, Math.round((idx / total) * 100)) : 0
      },
    })
    lastSummary.value = summary
    await refreshLedgerCount()
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      errorMessage.value = '已取消相簿備份'
    } else {
      errorMessage.value = err instanceof Error ? err.message : '相簿備份失敗'
    }
  } finally {
    running.value = false
    progressText.value = ''
    progressPercent.value = 0
    backupAbortController = null
  }
}

function cancelBackup() {
  backupAbortController?.abort()
}

async function handleClearLedger() {
  const ok = await dialog.confirm({
    title: '清除本機去重紀錄',
    message: '確定要清除本機已備份去重紀錄嗎？（不會刪除任何雲端照片）',
    confirmText: '清除紀錄',
    danger: true,
  })
  if (!ok) return
  await backupService.value.clearLedger()
  await refreshLedgerCount()
}

const schedule = ref('')
async function refreshSchedule() {
  if (isAndroid) schedule.value = (await album.status()).status
}
async function configure(enable: boolean) {
  try {
    if (!enable) await album.disable()
    else {
      const server = session.activeServer
      const drive = targetDriveId.value
      if (!server?.apiKey || !drive || !server.baseUrl.startsWith('https://')) throw Error('請以 HTTPS 和 API 金鑰登入並選擇硬碟')
      const parent = await backupService.value.ensureBackupFolder(session.getClient(), drive, folderName.value)
      await album.enable({server:server.id,base:session.getClient().baseUrl,key:server.apiKey,drive,parent,wifi:wifiOnly.value})
    }
    await refreshSchedule()
  } catch (e) { errorMessage.value = e instanceof Error ? e.message : '無法更新排程' }
}
onMounted(() => {
  void refreshSchedule()
  void refreshLedgerCount()
})
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-4">
    <section v-if="isAndroid" class="rounded-xl border p-4 space-y-2"><strong>背景相簿備份 · {{schedule}}</strong><p class="text-sm">選取手機資料夾後，Android 約每 15 分鐘安排一次照片與影片備份，包含子資料夾。重新設定會取代先前伺服器的排程，套用下方設定。</p><button class="text-blue-600 mr-5" @click="configure(true)">選擇資料夾並啟用</button><button @click="configure(false)">停止排程</button></section>
    <header class="pt-2">
      <h1 class="text-lg font-bold">相簿智慧備份</h1>
      <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
        內建指紋與 SHA-256 雙重去重，避免重複上傳相同照片與影片
      </p>
    </header>

    <!-- 備份設定卡 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3.5">
      <div>
        <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
          目標雲端硬碟
        </label>
        <select
          v-model="targetDriveId"
          class="w-full px-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
        >
          <option v-for="drive in session.drives" :key="drive.id" :value="drive.id">
            {{ drive.name }}
          </option>
        </select>
      </div>

      <div>
        <label class="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1">
          備份資料夾名稱
        </label>
        <input
          v-model="folderName"
          type="text"
          placeholder="MobileBackup"
          class="w-full px-3 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm"
        />
      </div>

      <label class="flex items-center justify-between pt-1">
        <span class="flex items-center gap-2 text-sm">
          <Wifi class="w-4 h-4 text-blue-500" />
          僅在 Wi-Fi 環境下備份
        </span>
        <input v-model="wifiOnly" type="checkbox" class="w-4 h-4 accent-blue-600" />
      </label>
    </section>

    <!-- 操作卡 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-5 text-center space-y-3">
      <div class="w-12 h-12 rounded-2xl bg-emerald-100 dark:bg-emerald-950/60 text-emerald-600 dark:text-emerald-300 mx-auto flex items-center justify-center">
        <CloudUpload class="w-6 h-6" />
      </div>
      <div>
        <p class="text-sm font-semibold">本機已記錄 {{ ledgerCount }} 筆已備份媒體</p>
        <p class="text-xs text-slate-500 mt-0.5">
          {{ networkCheck.allowed ? '目前網路狀態允許備份' : networkCheck.reason }}
        </p>
      </div>

      <input
        ref="photoInputRef"
        type="file"
        accept="image/*,video/*"
        multiple
        class="hidden"
        @change="handlePhotosSelected"
      />

      <button
        type="button"
        :disabled="running || !networkCheck.allowed"
        class="w-full py-3 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-sm font-semibold inline-flex items-center justify-center gap-2 disabled:opacity-50"
        @click="photoInputRef?.click()"
      >
        <ImagePlus class="w-4 h-4" />
        {{ running ? '相簿備份執行中...' : '選取相簿照片／影片立即備份' }}
      </button>

      <div v-if="running" class="space-y-2">
        <div class="flex items-center justify-between gap-2 text-xs text-blue-600 dark:text-blue-400">
          <span class="truncate">{{ progressText || '準備備份中...' }}</span>
          <span class="shrink-0 tabular-nums font-semibold">{{ progressPercent }}%</span>
        </div>
        <div class="h-1.5 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
          <div class="h-full bg-blue-600 rounded-full transition-all" :style="{ width: `${progressPercent}%` }" />
        </div>
        <button
          type="button"
          class="w-full py-2 rounded-xl border border-red-300 dark:border-red-800 text-red-600 dark:text-red-400 text-xs font-medium hover:bg-red-50 dark:hover:bg-red-950/40"
          @click="cancelBackup"
        >
          取消備份
        </button>
      </div>

      <button
        v-if="ledgerCount > 0"
        type="button"
        class="inline-flex items-center gap-1 text-xs text-slate-400 hover:text-red-500"
        @click="handleClearLedger"
      >
        <Trash2 class="w-3.5 h-3.5" /> 清除本機去重紀錄
      </button>
    </section>

    <div
      v-if="errorMessage"
      class="rounded-xl bg-red-50 dark:bg-red-950/40 text-red-600 dark:text-red-400 text-xs p-3"
    >
      {{ errorMessage }}
    </div>

    <section
      v-if="lastSummary"
      class="rounded-2xl bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-800 p-4 space-y-1.5 text-xs"
    >
      <div class="flex items-center gap-1.5 font-semibold text-emerald-700 dark:text-emerald-300">
        <CheckCircle2 class="w-4 h-4" /> 本次相簿備份完成
      </div>
      <p>共選取：{{ lastSummary.totalSelected }} 項</p>
      <p>成功上傳：{{ lastSummary.uploadedCount }} 項（其中秒傳 {{ lastSummary.instantHitCount }} 項）</p>
      <p>自動略過重複：{{ lastSummary.skippedDuplicateCount }} 項</p>
      <div v-if="lastSummary.failedCount > 0" class="space-y-1 text-red-600 dark:text-red-400">
        <p class="font-medium">失敗：{{ lastSummary.failedCount }} 項</p>
        <ul v-if="lastSummary.errors && lastSummary.errors.length > 0" class="list-disc pl-4 space-y-0.5 text-[11px] break-all">
          <li v-for="(errText, idx) in lastSummary.errors" :key="idx">{{ errText }}</li>
        </ul>
      </div>
    </section>
  </div>
</template>
