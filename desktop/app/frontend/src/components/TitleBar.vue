<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import {
  Cloud,
  Search,
  RefreshCw,
  Pause,
  Play,
  Minus,
  Square,
  X,
  AlertTriangle,
  CheckCircle2,
} from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { desktopAPI } from '../api/bridge'

const store = useDesktopStore()
const searchInput = ref<HTMLInputElement | null>(null)
const keyword = ref('')

function onSearchSubmit() {
  if (!keyword.value.trim()) return
  store.runGlobalSearch(keyword.value)
}

async function onSyncNow() {
  await desktopAPI.syncAllNow()
  store.notify('已觸發全部配對立即同步', 'info')
}

async function onTogglePause() {
  const paused = await desktopAPI.togglePauseAllSync()
  store.syncPaused = paused
  store.notify(paused ? '已暫停背景同步' : '已恢復背景同步', 'info')
}

function onKeyDown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    searchInput.value?.focus()
    searchInput.value?.select()
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown))
</script>

<template>
  <header
    style="--wails-draggable: drag"
    @dblclick="desktopAPI.windowToggleMaximize()"
    class="relative z-[60] wails-drag h-11 shrink-0 flex items-center justify-between px-3 border-b border-slate-200/80 dark:border-slate-800 bg-white/95 dark:bg-slate-900/95"
  >
    <!-- 左側品牌與伺服器標籤（保持穿透可拖曳視窗） -->
    <div class="flex items-center gap-2.5 min-w-0 pointer-events-none">
      <div class="w-7 h-7 rounded-lg bg-blue-600 text-white flex items-center justify-center shadow-sm">
        <Cloud class="w-4 h-4" />
      </div>
      <div class="flex items-baseline gap-2 truncate">
        <span class="font-semibold text-sm tracking-tight text-slate-900 dark:text-slate-100">MyCloud</span>
        <span class="text-[11px] font-medium px-1.5 py-0.5 rounded bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300">
          Desktop v{{ store.appVersion }}
        </span>
      </div>
    </div>

    <!-- 左側可拖曳彈性空白區 -->
    <div style="--wails-draggable: drag" class="flex-1 h-full min-w-4" />

    <!-- 中間全域搜尋列 -->
    <form
      v-if="store.activeAccount"
      style="--wails-draggable: no-drag"
      @submit.prevent="onSearchSubmit"
      @dblclick.stop
      class="wails-nodrag w-64 md:w-80 lg:w-96 mx-2 relative"
    >
      <Search class="w-3.5 h-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
      <input
        ref="searchInput"
        v-model="keyword"
        type="text"
        placeholder="搜尋雲端檔案… (Ctrl+K)"
        class="w-full h-7.5 pl-8 pr-3 text-xs rounded-lg bg-slate-100/90 dark:bg-slate-800/90 border border-transparent focus:border-blue-500 focus:bg-white dark:focus:bg-slate-900 outline-none transition"
      />
    </form>

    <!-- 右側可拖曳彈性空白區 -->
    <div style="--wails-draggable: drag" class="flex-1 h-full min-w-4" />

    <!-- 右側同步狀態控制 + 原生視窗控制按鈕 -->
    <div
      style="--wails-draggable: no-drag"
      @dblclick.stop
      class="wails-nodrag flex items-center gap-1.5"
    >
      <div
        v-if="store.activeAccount"
        class="flex items-center gap-1 mr-2 px-2 py-1 rounded-md bg-slate-100 dark:bg-slate-800 text-xs"
      >
        <button
          @click="store.openSection('sync')"
          class="flex items-center gap-1.5 text-slate-700 dark:text-slate-200 hover:text-blue-600 dark:hover:text-blue-400 transition"
          title="開啟雙向同步中心"
        >
          <RefreshCw
            v-if="store.syncSummaryStatus === 'syncing'"
            class="w-3.5 h-3.5 text-blue-500 animate-spin"
          />
          <AlertTriangle
            v-else-if="store.syncSummaryStatus === 'conflict' || store.syncSummaryStatus === 'error'"
            class="w-3.5 h-3.5 text-amber-500"
          />
          <Pause
            v-else-if="store.syncSummaryStatus === 'paused'"
            class="w-3.5 h-3.5 text-slate-400"
          />
          <CheckCircle2 v-else class="w-3.5 h-3.5 text-emerald-500" />
          <span class="hidden sm:inline">
            {{
              store.syncSummaryStatus === 'syncing'
                ? '同步中'
                : store.syncSummaryStatus === 'paused'
                  ? '已暫停'
                  : store.syncSummaryStatus === 'error'
                    ? '同步錯誤'
                    : store.syncSummaryStatus === 'conflict'
                      ? '有衝突'
                      : '已同步'
            }}
          </span>
        </button>
        <span class="text-slate-300 dark:text-slate-600">|</span>
        <button
          @click="onSyncNow"
          class="p-0.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700"
          title="立即同步全部"
        >
          <RefreshCw class="w-3 h-3" />
        </button>
        <button
          @click="onTogglePause"
          class="p-0.5 rounded hover:bg-slate-200 dark:hover:bg-slate-700"
          :title="store.syncPaused ? '繼續背景同步' : '暫停背景同步'"
        >
          <Play v-if="store.syncPaused" class="w-3 h-3" />
          <Pause v-else class="w-3 h-3" />
        </button>
      </div>

      <!-- Windows 原生風格視窗按鈕 -->
      <button
        @click="desktopAPI.windowMinimize()"
        class="w-8 h-7 rounded-md flex items-center justify-center text-slate-500 hover:bg-slate-200/70 dark:hover:bg-slate-800 transition"
        title="最小化"
      >
        <Minus class="w-3.5 h-3.5" />
      </button>
      <button
        @click="desktopAPI.windowToggleMaximize()"
        class="w-8 h-7 rounded-md flex items-center justify-center text-slate-500 hover:bg-slate-200/70 dark:hover:bg-slate-800 transition"
        title="最大化 / 還原"
      >
        <Square class="w-3 h-3" />
      </button>
      <button
        @click="desktopAPI.windowCloseOrHide()"
        class="w-8 h-7 rounded-md flex items-center justify-center text-slate-500 hover:bg-red-500 hover:text-white transition"
        :title="store.settings.close_to_tray ? '縮小至系統匣背景常駐' : '關閉應用程式'"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    </div>
  </header>
</template>
