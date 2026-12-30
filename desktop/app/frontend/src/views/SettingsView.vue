<script setup lang="ts">
import { ref, watch } from 'vue'
import { Settings, FolderOpen, FileArchive, Trash2, Plus, Save, Power } from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI, type AppSettings } from '../api/bridge'

const store = useDesktopStore()
const draft = ref<AppSettings>({ ...store.settings })
const saving = ref(false)

watch(
  () => store.settings,
  (val) => {
    draft.value = { ...val }
  },
  { deep: true },
)

async function pickDownloadDir() {
  const dir = await desktopAPI.selectFolder('選擇預設下載資料夾')
  if (dir) draft.value.download_dir = dir
}

async function saveAll() {
  saving.value = true
  try {
    const saved = await desktopAPI.saveSettings(draft.value)
    store.settings = saved
    store.applyTheme(saved.theme)
    store.notify('偏好設定已儲存並立即套用', 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  } finally {
    saving.value = false
  }
}

async function exportLogs() {
  try {
    const zipPath = await desktopAPI.exportDiagnostics()
    store.notify(`已匯出診斷日誌（已自動遮蔽敏感金鑰）：${zipPath}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

async function removeAccount(id: string, label: string) {
  if (!window.confirm(`確定移除伺服器帳號「${label}」及其相關同步配對嗎？`)) return
  await desktopAPI.removeAccount(id)
  await store.refreshAccounts()
  store.notify('已移除帳號與 Windows 憑證管理員中的金鑰', 'success')
}

function confirmQuitApp() {
  if (!window.confirm('確定要完全結束 MyCloud 桌面版嗎？背景同步與進行中的傳輸將會中止。')) return
  void desktopAPI.quitApp()
}
</script>

<template>
  <div class="h-full overflow-y-auto p-6 space-y-6 max-w-3xl">
    <div class="flex items-center justify-between">
      <div>
        <h1 class="text-lg font-bold flex items-center gap-2">
          <Settings class="w-5 h-5 text-blue-600" /> 偏好設定與帳號管理
        </h1>
        <p class="text-xs text-slate-500 mt-0.5">設定開機自啟、系統匣行為、外觀主題、傳輸參數與多伺服器帳號</p>
      </div>
      <button
        @click="saveAll"
        :disabled="saving"
        class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold flex items-center gap-1.5"
      >
        <Save class="w-3.5 h-3.5" /> 儲存設定
      </button>
    </div>

    <!-- 一般與系統匣設定 -->
    <section class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 space-y-4 text-xs">
      <h2 class="text-sm font-semibold">桌面整合與外觀</h2>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <div>
          <label class="block font-medium mb-1">外觀主題</label>
          <select
            v-model="draft.theme"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="system">跟隨 Windows 系統主題</option>
            <option value="light">淺色模式</option>
            <option value="dark">深色模式</option>
          </select>
        </div>

        <div>
          <label class="block font-medium mb-1">日誌詳細等級</label>
          <select
            v-model="draft.log_level"
            class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="info">一般 (Info)</option>
            <option value="debug">除錯 (Debug)</option>
            <option value="warn">僅警告 (Warn)</option>
            <option value="error">僅錯誤 (Error)</option>
          </select>
        </div>
      </div>

      <div>
        <label class="block font-medium mb-1">預設下載資料夾</label>
        <div class="flex gap-2">
          <input
            v-model="draft.download_dir"
            type="text"
            class="flex-1 px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          />
          <button
            @click="pickDownloadDir"
            class="px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center gap-1"
          >
            <FolderOpen class="w-3.5 h-3.5" /> 瀏覽
          </button>
        </div>
      </div>

      <div class="space-y-2.5 pt-2">
        <label class="flex items-center justify-between">
          <span>Windows 開機時自動啟動 MyCloud Desktop</span>
          <input v-model="draft.launch_at_startup" type="checkbox" class="rounded" />
        </label>
        <label class="flex items-center justify-between">
          <span>啟動時自動靜默最小化至系統匣</span>
          <input v-model="draft.start_minimized" type="checkbox" class="rounded" />
        </label>
        <label class="flex items-center justify-between">
          <span>點擊視窗關閉按鈕時縮小至系統匣背景常駐</span>
          <input v-model="draft.close_to_tray" type="checkbox" class="rounded" />
        </label>
        <label class="flex items-center justify-between">
          <span>同步完成或發生衝突時發送 Windows 系統通知</span>
          <input v-model="draft.notify_on_sync" type="checkbox" class="rounded" />
        </label>
        <label class="flex items-center justify-between">
          <span>原生傳輸（上傳／下載）完成時發送系統通知</span>
          <input v-model="draft.notify_on_transfer" type="checkbox" class="rounded" />
        </label>
      </div>
    </section>

    <!-- 已連線伺服器帳號管理 -->
    <section class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 space-y-3 text-xs">
      <div class="flex items-center justify-between">
        <h2 class="text-sm font-semibold">已連線的 MyCloud 伺服器帳號</h2>
        <button
          @click="store.showAddAccountModal = true"
          class="px-3 py-1.5 rounded-lg bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-300 font-medium flex items-center gap-1"
        >
          <Plus class="w-3.5 h-3.5" /> 新增伺服器
        </button>
      </div>

      <div class="divide-y divide-slate-100 dark:divide-slate-800">
        <div
          v-for="acc in store.accounts"
          :key="acc.id"
          class="py-3 flex items-center justify-between gap-3"
        >
          <div class="min-w-0">
            <div class="font-semibold flex items-center gap-2">
              <span>{{ acc.label }}</span>
              <span v-if="acc.is_active" class="text-[10px] px-1.5 py-0.5 rounded bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300">
                目前使用中
              </span>
            </div>
            <div class="text-[11px] text-slate-500 mt-0.5">
              {{ acc.username }} · {{ acc.server_url }} · 金鑰前綴：{{ acc.key_prefix }}
            </div>
          </div>
          <div class="flex items-center gap-2">
            <button
              v-if="!acc.is_active"
              @click="store.switchAccount(acc.id)"
              class="px-2.5 py-1 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
            >
              切換
            </button>
            <button
              @click="removeAccount(acc.id, acc.label)"
              class="p-1.5 rounded-lg text-red-500 hover:bg-red-50 dark:hover:bg-red-950/60"
              title="登出並移除帳號"
            >
              <Trash2 class="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- 診斷與應用程式控制 -->
    <section class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 flex flex-wrap items-center justify-between gap-3 text-xs">
      <div>
        <div class="font-semibold">診斷日誌與程式控制</div>
        <div class="text-[11px] text-slate-500 mt-0.5">匯出 ZIP 診斷包時會自動遮蔽所有 API Key 與 Token</div>
      </div>
      <div class="flex items-center gap-2">
        <button
          @click="exportLogs"
          class="px-3 py-1.5 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center gap-1.5"
        >
          <FileArchive class="w-3.5 h-3.5" /> 匯出診斷日誌
        </button>
        <button
          @click="confirmQuitApp"
          class="px-3 py-1.5 rounded-lg bg-red-50 text-red-600 hover:bg-red-100 dark:bg-red-950/60 dark:text-red-300 flex items-center gap-1.5"
        >
          <Power class="w-3.5 h-3.5" /> 完全結束程式
        </button>
      </div>
    </section>
  </div>
</template>
