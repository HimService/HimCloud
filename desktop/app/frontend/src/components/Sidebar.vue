<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import {
  HardDrive,
  Clock,
  Star,
  Trash2,
  FolderSync,
  ArrowDownUp,
  Server,
  Settings,
  Plus,
  ChevronDown,
  Users,
} from 'lucide-vue-next'
import { useDesktopStore } from '../stores/desktop'
import { formatBytes } from '../api/bridge'

const store = useDesktopStore()
const showAccountMenu = ref(false)
const accountMenuContainerRef = ref<HTMLElement | null>(null)

function handleOutsideClick(e: MouseEvent) {
  if (!showAccountMenu.value) return
  if (accountMenuContainerRef.value && !accountMenuContainerRef.value.contains(e.target as Node)) {
    showAccountMenu.value = false
  }
}

function handleEscapeKey(e: KeyboardEvent) {
  if (showAccountMenu.value && e.key === 'Escape') {
    showAccountMenu.value = false
  }
}

onMounted(() => {
  document.addEventListener('click', handleOutsideClick)
  window.addEventListener('keydown', handleEscapeKey)
})

onUnmounted(() => {
  document.removeEventListener('click', handleOutsideClick)
  window.removeEventListener('keydown', handleEscapeKey)
})

async function pickAccount(id: string) {
  showAccountMenu.value = false
  await store.switchAccount(id)
}

function usagePercent(used: number, quota: number): number {
  if (!quota || quota <= 0) return 0
  return Math.min(100, Math.round((used / quota) * 100))
}
</script>

<template>
  <aside
    class="w-60 shrink-0 h-full flex flex-col border-r border-slate-200/80 dark:border-slate-800 bg-slate-50/90 dark:bg-slate-900/70"
  >
    <!-- 帳號切換區 -->
    <div ref="accountMenuContainerRef" class="p-3 border-b border-slate-200/70 dark:border-slate-800 relative">
      <button
        @click="showAccountMenu = !showAccountMenu"
        class="w-full flex items-center justify-between gap-2 px-2.5 py-2 rounded-lg bg-white dark:bg-slate-800 border border-slate-200/80 dark:border-slate-700 hover:border-blue-400 transition text-left"
      >
        <div class="min-w-0">
          <div class="text-xs font-semibold truncate text-slate-800 dark:text-slate-100">
            {{ store.activeAccount ? store.activeAccount.label : '未連線伺服器' }}
          </div>
          <div class="text-[11px] text-slate-500 dark:text-slate-400 truncate">
            {{ store.activeAccount ? store.activeAccount.server_url : '點擊新增 MyCloud 帳號' }}
          </div>
        </div>
        <ChevronDown class="w-4 h-4 text-slate-400 shrink-0" />
      </button>

      <!-- 多帳號下拉選單 -->
      <div
        v-if="showAccountMenu"
        class="absolute left-3 right-3 top-16 z-30 rounded-xl bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 shadow-xl py-1.5"
      >
        <div class="px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-slate-400">
          已連線伺服器
        </div>
        <button
          v-for="acc in store.accounts"
          :key="acc.id"
          @click="pickAccount(acc.id)"
          class="w-full px-3 py-2 text-left text-xs flex items-center justify-between hover:bg-slate-100 dark:hover:bg-slate-700/70 transition"
        >
          <div class="min-w-0">
            <div class="font-medium truncate">{{ acc.label }}</div>
            <div class="text-[11px] text-slate-500 truncate">{{ acc.username }} · {{ acc.server_url }}</div>
          </div>
          <span
            v-if="store.activeAccount?.id === acc.id"
            class="w-2 h-2 rounded-full bg-emerald-500 shrink-0"
          />
        </button>
        <div class="my-1 border-t border-slate-200 dark:border-slate-700" />
        <button
          @click="showAccountMenu = false; store.showAddAccountModal = true"
          class="w-full px-3 py-2 text-left text-xs font-medium text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-950/50 flex items-center gap-2"
        >
          <Plus class="w-3.5 h-3.5" />
          新增伺服器帳號
        </button>
      </div>
    </div>

    <!-- 主導覽選單 -->
    <nav class="flex-1 overflow-y-auto px-2.5 py-3 space-y-4">
      <!-- 雲端硬碟列表 -->
      <div v-if="store.activeAccount">
        <div class="px-2.5 mb-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
          雲端硬碟
        </div>
        <div class="space-y-1">
          <button
            v-for="drive in store.drives"
            :key="drive.id"
            @click="store.selectDrive(drive.id)"
            :class="[
              'w-full px-2.5 py-2 rounded-lg text-left transition group',
              store.section === 'drives' && store.selectedDriveId === drive.id
                ? 'bg-blue-600 text-white shadow-sm'
                : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <div class="flex items-center gap-2">
              <Users v-if="drive.is_shared" class="w-4 h-4 shrink-0 opacity-85" />
              <HardDrive v-else class="w-4 h-4 shrink-0 opacity-85" />
              <span class="text-xs font-medium truncate flex-1">{{ drive.name }}</span>
            </div>
            <div class="mt-1.5">
              <div
                :class="[
                  'h-1 rounded-full overflow-hidden',
                  store.section === 'drives' && store.selectedDriveId === drive.id
                    ? 'bg-blue-400/50'
                    : 'bg-slate-200 dark:bg-slate-700',
                ]"
              >
                <div
                  :class="[
                    'h-full rounded-full transition-all',
                    store.section === 'drives' && store.selectedDriveId === drive.id
                      ? 'bg-white'
                      : 'bg-blue-500',
                  ]"
                  :style="{ width: usagePercent(drive.used_bytes, drive.quota_bytes) + '%' }"
                />
              </div>
              <div
                :class="[
                  'mt-1 text-[10px] flex justify-between',
                  store.section === 'drives' && store.selectedDriveId === drive.id
                    ? 'text-blue-100'
                    : 'text-slate-400',
                ]"
              >
                <span>{{ formatBytes(drive.used_bytes) }}</span>
                <span>{{ drive.quota_bytes > 0 ? formatBytes(drive.quota_bytes) : '無上限' }}</span>
              </div>
            </div>
          </button>
        </div>

        <!-- 快捷檢視 -->
        <div class="mt-3 space-y-0.5">
          <button
            @click="store.openSection('recent')"
            :class="[
              'w-full px-2.5 py-1.5 rounded-lg text-xs font-medium flex items-center gap-2.5 transition',
              store.section === 'recent'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <Clock class="w-4 h-4" /> 最近使用
          </button>
          <button
            @click="store.openSection('starred')"
            :class="[
              'w-full px-2.5 py-1.5 rounded-lg text-xs font-medium flex items-center gap-2.5 transition',
              store.section === 'starred'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <Star class="w-4 h-4" /> 已加星號
          </button>
          <button
            @click="store.openSection('trash')"
            :class="[
              'w-full px-2.5 py-1.5 rounded-lg text-xs font-medium flex items-center gap-2.5 transition',
              store.section === 'trash'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <Trash2 class="w-4 h-4" /> 垃圾桶
          </button>
        </div>
      </div>

      <!-- 桌面專屬原生功能 -->
      <div>
        <div class="px-2.5 mb-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
          桌面原生功能
        </div>
        <div class="space-y-0.5">
          <button
            @click="store.openSection('sync')"
            :class="[
              'w-full px-2.5 py-2 rounded-lg text-xs font-medium flex items-center justify-between transition',
              store.section === 'sync'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <span class="flex items-center gap-2.5">
              <FolderSync class="w-4 h-4" /> 雙向同步中心
            </span>
            <span
              v-if="store.syncPairs.length > 0"
              class="text-[10px] px-1.5 py-0.5 rounded-full bg-slate-200 dark:bg-slate-700 text-slate-700 dark:text-slate-200"
            >
              {{ store.syncPairs.length }}
            </span>
          </button>

          <button
            @click="store.openSection('transfers')"
            :class="[
              'w-full px-2.5 py-2 rounded-lg text-xs font-medium flex items-center justify-between transition',
              store.section === 'transfers'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <span class="flex items-center gap-2.5">
              <ArrowDownUp class="w-4 h-4" /> 原生傳輸佇列
            </span>
            <span
              v-if="store.activeTransferCount > 0"
              class="text-[10px] px-1.5 py-0.5 rounded-full bg-blue-600 text-white"
            >
              {{ store.activeTransferCount }}
            </span>
          </button>

          <button
            @click="store.openSection('mount')"
            :class="[
              'w-full px-2.5 py-2 rounded-lg text-xs font-medium flex items-center justify-between transition',
              store.section === 'mount'
                ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
                : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-800',
            ]"
          >
            <span class="flex items-center gap-2.5">
              <Server class="w-4 h-4" /> 本機磁碟掛載
            </span>
            <span
              v-if="store.mountedDrives.length > 0"
              class="text-[10px] px-1.5 py-0.5 rounded-full bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300"
            >
              {{ store.mountedDrives.length }}
            </span>
          </button>
        </div>
      </div>
    </nav>

    <!-- 底部偏好設定 -->
    <div class="p-2.5 border-t border-slate-200/70 dark:border-slate-800">
      <button
        @click="store.openSection('settings')"
        :class="[
          'w-full px-2.5 py-2 rounded-lg text-xs font-medium flex items-center gap-2.5 transition',
          store.section === 'settings'
            ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/70 dark:text-blue-300'
            : 'text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-slate-800',
        ]"
      >
        <Settings class="w-4 h-4" /> 偏好設定與帳號管理
      </button>
    </div>
  </aside>
</template>
