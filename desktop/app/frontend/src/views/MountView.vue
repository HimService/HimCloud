<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { Server, HardDrive, FolderOpen, Unplug, Plus, ShieldAlert, CheckCircle2, Wrench } from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI, type WebDAVDiagnostics } from '../api/bridge'

const store = useDesktopStore()
const selectedDriveId = ref(store.drives[0]?.id || '')
const driveLetter = ref('Z:')
const busy = ref(false)
const diag = ref<WebDAVDiagnostics | null>(null)

const letters = ['Z:', 'Y:', 'X:', 'W:', 'V:', 'U:', 'T:', 'M:', 'N:']

async function refreshDiagnostics() {
  try {
    diag.value = await desktopAPI.diagnoseWebDAV()
  } catch {
    diag.value = null
  }
}

async function enableHTTP() {
  busy.value = true
  try {
    await desktopAPI.enableHTTPWebDAV()
    await refreshDiagnostics()
    store.notify('已啟用 Windows HTTP WebDAV 支援並重啟 WebClient 服務', 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  } finally {
    busy.value = false
  }
}

async function mountDrive() {
  const targetDriveId = selectedDriveId.value || store.drives[0]?.id
  if (!targetDriveId) {
    store.notify('請先選擇要掛載的雲端硬碟', 'error')
    return
  }
  busy.value = true
  try {
    await desktopAPI.mountDriveWebDAV(targetDriveId, driveLetter.value)
    await store.refreshMountedDrives()
    store.notify(`已將雲端硬碟掛載為本機磁碟 ${driveLetter.value}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
    await refreshDiagnostics()
  } finally {
    busy.value = false
  }
}

async function unmount(letter: string) {
  if (!window.confirm(`確定要卸載磁碟機 ${letter}\\ 嗎？請先確認沒有程式正在讀寫此磁碟上的檔案。`)) return
  busy.value = true
  try {
    await desktopAPI.unmountDriveWebDAV(letter)
    await store.refreshMountedDrives()
    store.notify(`已卸載網路磁碟 ${letter}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  await refreshDiagnostics()
  await store.refreshMountedDrives()
})
</script>

<template>
  <div class="h-full overflow-y-auto p-6 space-y-6">
    <div>
      <h1 class="text-lg font-bold flex items-center gap-2">
        <Server class="w-5 h-5 text-blue-600" /> Windows 本機磁碟掛載（WebDAV）
      </h1>
      <p class="text-xs text-slate-500 mt-0.5">
        將 MyCloud 雲端硬碟直接映射為 Windows 檔案總管中的本機磁碟機（例如 Z:\），免佔用本機硬碟空間即可隨選讀寫
      </p>
    </div>

    <!-- Windows WebDAV 環境診斷卡片 -->
    <div
      v-if="diag"
      :class="[
        'p-4 rounded-2xl border flex flex-wrap items-center justify-between gap-3 text-xs',
        diag.webclient_running && diag.supports_http
          ? 'bg-emerald-50/70 border-emerald-200 dark:bg-emerald-950/30 dark:border-emerald-900'
          : 'bg-amber-50/80 border-amber-200 dark:bg-amber-950/30 dark:border-amber-900',
      ]"
    >
      <div class="flex items-start gap-2.5 min-w-0 flex-1">
        <CheckCircle2
          v-if="diag.webclient_running && diag.supports_http"
          class="w-4 h-4 text-emerald-600 shrink-0 mt-0.5"
        />
        <ShieldAlert v-else class="w-4 h-4 text-amber-600 shrink-0 mt-0.5" />
        <div class="space-y-0.5">
          <div class="font-semibold">
            Windows WebClient：{{ diag.webclient_running ? '運行中' : '未啟動' }} · BasicAuthLevel = {{ diag.basic_auth_level }}
          </div>
          <div class="text-[11px] opacity-85">{{ diag.summary }}</div>
        </div>
      </div>

      <button
        v-if="!diag.webclient_running || !diag.supports_http"
        @click="enableHTTP"
        :disabled="busy"
        class="px-3 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white text-xs font-semibold flex items-center gap-1.5 shrink-0"
      >
        <Wrench class="w-3.5 h-3.5" /> 一鍵啟用 HTTP WebDAV（需管理員授權）
      </button>
    </div>

    <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 space-y-4">
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 text-xs">
        <div class="sm:col-span-2">
          <label class="block font-medium mb-1">選擇雲端硬碟</label>
          <select
            v-model="selectedDriveId"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option v-for="d in store.drives" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
        </div>
        <div>
          <label class="block font-medium mb-1">指定磁碟機代號</label>
          <select
            v-model="driveLetter"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option v-for="l in letters" :key="l" :value="l">{{ l }}</option>
          </select>
        </div>
      </div>

      <div class="flex items-center justify-between gap-3">
        <span class="text-[11px] text-slate-500">
          提示：請同時確認 MyCloud 伺服器管理後台（/admin/features）已開啟 WebDAV 功能。
        </span>
        <button
          @click="mountDrive"
          :disabled="busy || !store.activeAccount"
          class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-xs font-semibold flex items-center gap-1.5 shrink-0"
        >
          <Plus class="w-3.5 h-3.5" /> 立即掛載磁碟
        </button>
      </div>
    </div>

    <div class="space-y-2.5">
      <h2 class="text-sm font-semibold">目前已掛載的 WebDAV 磁碟</h2>
      <div
        v-if="store.mountedDrives.length === 0"
        class="p-8 rounded-2xl border border-dashed border-slate-300 dark:border-slate-700 text-center text-xs text-slate-400"
      >
        尚未掛載任何 WebDAV 網路磁碟
      </div>
      <div v-else class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div
          v-for="letter in store.mountedDrives"
          :key="letter"
          class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 flex items-center justify-between"
        >
          <div class="flex items-center gap-3">
            <HardDrive class="w-6 h-6 text-emerald-500" />
            <div>
              <div class="text-sm font-bold">{{ letter }}\</div>
              <div class="text-[11px] text-slate-500">MyCloud WebDAV 網路磁碟</div>
            </div>
          </div>
          <div class="flex items-center gap-1.5">
            <button
              @click="desktopAPI.openInFileManager(letter + '\\')"
              class="px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
            >
              <FolderOpen class="w-3.5 h-3.5" /> 開啟
            </button>
            <button
              @click="unmount(letter)"
              class="px-2.5 py-1.5 rounded-lg text-red-600 hover:bg-red-50 dark:hover:bg-red-950/60 text-xs flex items-center gap-1"
            >
              <Unplug class="w-3.5 h-3.5" /> 卸載
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
