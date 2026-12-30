<script setup lang="ts">
import { ref } from 'vue'
import {
  FolderSync,
  Plus,
  RefreshCw,
  FolderOpen,
  Trash2,
  FileCode2,
  Pause,
  Play,
  AlertTriangle,
  CheckCircle2,
  X,
} from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI, type SyncPairRecord } from '../api/bridge'

const store = useDesktopStore()

// 新增同步配對表單
const showAddForm = ref(false)
const selectedDriveId = ref('')
const localDir = ref('')
const conflictPolicy = ref<'keep-both' | 'local-wins' | 'remote-wins'>('keep-both')
const watchMode = ref(true)

// .mycloudignore 編輯器狀態
const ignoreModalDir = ref('')
const ignoreContent = ref('')

async function pickLocalDir() {
  const dir = await desktopAPI.selectFolder('選擇要雙向同步的本機資料夾')
  if (dir) localDir.value = dir
}

async function createPair() {
  const drive = store.drives.find((d) => d.id === selectedDriveId.value) ?? store.drives[0]
  if (!drive || !localDir.value) {
    store.notify('請選擇雲端硬碟與本機資料夾', 'error')
    return
  }
  try {
    await desktopAPI.addSyncPair(drive.id, drive.name, localDir.value, conflictPolicy.value, watchMode.value)
    showAddForm.value = false
    localDir.value = ''
    store.syncPairs = (await desktopAPI.listSyncPairs()) ?? []
    store.notify(`已建立雙向同步配對：${drive.name}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function syncNow(pair: SyncPairRecord) {
  await desktopAPI.syncPairNow(pair.id)
  store.notify(`開始同步：${pair.drive_name}`, 'info')
}

async function removePair(pair: SyncPairRecord) {
  if (!window.confirm(`確定移除「${pair.drive_name}」的同步配對嗎？（不會刪除本機或雲端檔案）`)) return
  await desktopAPI.removeSyncPair(pair.id)
  store.syncPairs = (await desktopAPI.listSyncPairs()) ?? []
  store.notify('已移除同步配對', 'success')
}

async function openIgnoreEditor(pair: SyncPairRecord) {
  ignoreModalDir.value = pair.local_dir
  ignoreContent.value = await desktopAPI.getIgnoreRules(pair.local_dir)
}

async function saveIgnoreRules() {
  await desktopAPI.saveIgnoreRules(ignoreModalDir.value, ignoreContent.value)
  ignoreModalDir.value = ''
  store.notify('已儲存 .mycloudignore 排除規則', 'success')
}

async function togglePauseAll() {
  store.syncPaused = await desktopAPI.togglePauseAllSync()
}
</script>

<template>
  <div class="h-full overflow-y-auto p-6 space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-bold flex items-center gap-2">
          <FolderSync class="w-5 h-5 text-blue-600" /> 雙向同步中心
        </h1>
        <p class="text-xs text-slate-500 mt-0.5">
          內建原生 Go 雙向同步引擎，支援即時監聽、三向衝突保護與 .mycloudignore 排除規則
        </p>
      </div>
      <div class="flex items-center gap-2">
        <button
          @click="togglePauseAll"
          class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 text-xs font-medium flex items-center gap-1.5 hover:bg-slate-100 dark:hover:bg-slate-800"
        >
          <Play v-if="store.syncPaused" class="w-3.5 h-3.5" />
          <Pause v-else class="w-3.5 h-3.5" />
          {{ store.syncPaused ? '恢復同步' : '暫停全部' }}
        </button>
        <button
          @click="desktopAPI.syncAllNow()"
          class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 text-xs font-medium flex items-center gap-1.5 hover:bg-slate-100 dark:hover:bg-slate-800"
        >
          <RefreshCw class="w-3.5 h-3.5" /> 立即同步全部
        </button>
        <button
          v-if="store.activeAccount"
          @click="selectedDriveId = store.drives[0]?.id || ''; showAddForm = true"
          class="px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium flex items-center gap-1.5"
        >
          <Plus class="w-3.5 h-3.5" /> 新增同步配對
        </button>
      </div>
    </div>

    <!-- 新增配對卡片 -->
    <div
      v-if="showAddForm"
      class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-blue-200 dark:border-blue-900 shadow-sm space-y-4"
    >
      <div class="flex items-center justify-between">
        <h3 class="text-sm font-semibold">建立新的雙向同步資料夾</h3>
        <button @click="showAddForm = false" class="p-1 text-slate-400 hover:text-slate-600">
          <X class="w-4 h-4" />
        </button>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4 text-xs">
        <div>
          <label class="block font-medium mb-1">目標雲端硬碟</label>
          <select
            v-model="selectedDriveId"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option v-for="d in store.drives" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
        </div>

        <div>
          <label class="block font-medium mb-1">衝突處理策略</label>
          <select
            v-model="conflictPolicy"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="keep-both">保留雙邊（安全預設，另存衝突副本）</option>
            <option value="local-wins">以本機版本為主覆蓋雲端</option>
            <option value="remote-wins">以雲端版本為主覆蓋本機</option>
          </select>
        </div>

        <div class="md:col-span-2">
          <label class="block font-medium mb-1">本機同步資料夾</label>
          <div class="flex gap-2">
            <input
              v-model="localDir"
              type="text"
              placeholder="例如：C:\Users\你\MyCloudSync"
              class="flex-1 px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
            />
            <button
              type="button"
              @click="pickLocalDir"
              class="px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
            >
              瀏覽資料夾
            </button>
          </div>
        </div>
      </div>

      <div class="flex items-center justify-between pt-2">
        <label class="flex items-center gap-2 text-xs">
          <input v-model="watchMode" type="checkbox" class="rounded" />
          啟用即時變更監聽（偵測本機異動自動同步）
        </label>
        <button
          @click="createPair"
          class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold"
        >
          建立並開始同步
        </button>
      </div>
    </div>

    <!-- 配對清單 -->
    <div v-if="store.syncPairs.length === 0" class="p-10 rounded-2xl border border-dashed border-slate-300 dark:border-slate-700 text-center text-slate-400">
      <FolderSync class="w-10 h-10 mx-auto mb-2 opacity-40" />
      <div class="text-sm font-medium">尚未建立任何雙向同步資料夾</div>
      <div class="text-xs mt-1">建立配對後，即使關閉主視窗，背景常駐服務也會自動保持本機與雲端檔案同步</div>
    </div>

    <div v-else class="grid grid-cols-1 gap-3">
      <div
        v-for="pair in store.syncPairs"
        :key="pair.id"
        class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 flex flex-wrap items-center justify-between gap-4"
      >
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="font-semibold text-sm">{{ pair.drive_name }}</span>
            <span
              :class="[
                'text-[10px] px-2 py-0.5 rounded-full font-medium inline-flex items-center gap-1',
                pair.status === 'syncing'
                  ? 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
                  : pair.status === 'error'
                    ? 'bg-red-100 text-red-700 dark:bg-red-950 dark:text-red-300'
                    : pair.status === 'conflict'
                      ? 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300'
                      : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300',
              ]"
            >
              <RefreshCw v-if="pair.status === 'syncing'" class="w-3 h-3 animate-spin" />
              <AlertTriangle v-else-if="pair.status === 'error' || pair.status === 'conflict'" class="w-3 h-3" />
              <CheckCircle2 v-else class="w-3 h-3" />
              {{
                pair.status === 'syncing'
                  ? '同步中'
                  : pair.status === 'error'
                    ? '同步錯誤'
                    : pair.status === 'conflict'
                      ? `衝突 (${pair.last_conflicts})`
                      : '已同步'
              }}
            </span>
            <span class="text-[11px] text-slate-400">策略：{{ pair.conflict_policy }}</span>
          </div>
          <div class="text-xs text-slate-500 mt-1 truncate">{{ pair.local_dir }}</div>
          <div v-if="pair.last_error" class="text-xs text-red-500 mt-1">{{ pair.last_error }}</div>
        </div>

        <div class="flex items-center gap-1.5">
          <button
            @click="syncNow(pair)"
            class="px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
            title="立即同步"
          >
            <RefreshCw class="w-3.5 h-3.5" /> 同步
          </button>
          <button
            @click="desktopAPI.openInFileManager(pair.local_dir)"
            class="px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
            title="在檔案總管中開啟"
          >
            <FolderOpen class="w-3.5 h-3.5" /> 開啟
          </button>
          <button
            @click="openIgnoreEditor(pair)"
            class="px-2.5 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs flex items-center gap-1"
            title="編輯 .mycloudignore 規則"
          >
            <FileCode2 class="w-3.5 h-3.5" /> 排除規則
          </button>
          <button
            @click="removePair(pair)"
            class="p-1.5 rounded-lg text-red-500 hover:bg-red-50 dark:hover:bg-red-950/60"
            title="移除配對"
          >
            <Trash2 class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
    </div>

    <!-- 同步活動歷史時間軸 -->
    <div class="space-y-2.5">
      <h2 class="text-sm font-semibold">最近同步活動紀錄</h2>
      <div class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 divide-y divide-slate-100 dark:divide-slate-800">
        <div v-if="store.activities.length === 0" class="p-6 text-center text-xs text-slate-400">
          尚無同步活動紀錄
        </div>
        <div
          v-for="act in store.activities"
          :key="act.id"
          class="px-4 py-3 flex items-center justify-between gap-3 text-xs"
        >
          <div class="min-w-0">
            <span class="font-semibold mr-2">[{{ act.pair_name }}]</span>
            <span :class="act.level === 'error' ? 'text-red-500' : act.level === 'warning' ? 'text-amber-600' : 'text-slate-600 dark:text-slate-300'">
              {{ act.message }}
            </span>
          </div>
          <span class="text-[11px] text-slate-400 shrink-0">
            {{ new Date(act.created_at).toLocaleTimeString('zh-TW') }}
          </span>
        </div>
      </div>
    </div>

    <!-- .mycloudignore 編輯彈窗 -->
    <div v-if="ignoreModalDir" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4">
      <div class="w-full max-w-lg rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 shadow-2xl overflow-hidden">
        <div class="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between">
          <div class="text-sm font-semibold">編輯 .mycloudignore 排除規則</div>
          <button @click="ignoreModalDir = ''" class="p-1 text-slate-400 hover:text-slate-600">
            <X class="w-4 h-4" />
          </button>
        </div>
        <div class="p-5 space-y-3">
          <div class="text-[11px] text-slate-500 truncate">{{ ignoreModalDir }}\.mycloudignore</div>
          <textarea
            v-model="ignoreContent"
            rows="10"
            class="w-full p-3 text-xs font-mono rounded-xl border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-slate-950 outline-none focus:border-blue-500"
          />
          <div class="flex justify-end gap-2">
            <button @click="ignoreModalDir = ''" class="px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 text-xs">
              取消
            </button>
            <button @click="saveIgnoreRules" class="px-4 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold">
              儲存規則
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
