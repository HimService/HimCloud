<script setup lang="ts">
import { onMounted } from 'vue'
import TitleBar from './components/TitleBar.vue'
import Sidebar from './components/Sidebar.vue'
import AccountModal from './components/AccountModal.vue'
import DrivesView from './views/DrivesView.vue'
import SyncCenterView from './views/SyncCenterView.vue'
import TransfersView from './views/TransfersView.vue'
import MountView from './views/MountView.vue'
import SettingsView from './views/SettingsView.vue'
import { useDesktopStore } from './stores/desktop'

const store = useDesktopStore()

onMounted(async () => {
  try {
    await store.bootstrap()
  } catch (err: any) {
    store.notify(err?.message || '初始化桌面應用程式失敗', 'error')
  }
})
</script>

<template>
  <div class="h-screen w-screen flex flex-col overflow-hidden bg-slate-50 dark:bg-slate-950 text-slate-900 dark:text-slate-100">
    <!-- 自訂無邊框原生標題列 -->
    <TitleBar />

    <!-- 主體內容區（左側導覽 + 右側檢視） -->
    <div class="flex-1 flex min-h-0 overflow-hidden">
      <Sidebar />

      <main class="flex-1 min-w-0 h-full overflow-hidden bg-white dark:bg-slate-950">
        <SyncCenterView v-if="store.section === 'sync'" />
        <TransfersView v-else-if="store.section === 'transfers'" />
        <MountView v-else-if="store.section === 'mount'" />
        <SettingsView v-else-if="store.section === 'settings'" />
        <DrivesView v-else />
      </main>
    </div>

    <!-- 初次連線精靈或新增多伺服器視窗 -->
    <AccountModal
      v-if="store.initialized && (!store.activeAccount || store.showAddAccountModal)"
      :closable="!!store.activeAccount"
      @close="store.showAddAccountModal = false"
    />

    <!-- 右下角輕量狀態提示（Toast） -->
    <transition name="fade">
      <div
        v-if="store.toastMessage"
        :class="[
          'fixed bottom-4 right-4 z-50 px-4 py-2.5 rounded-xl text-xs font-medium shadow-xl border max-w-sm',
          store.toastKind === 'error'
            ? 'bg-red-600 text-white border-red-500'
            : store.toastKind === 'success'
              ? 'bg-emerald-600 text-white border-emerald-500'
              : 'bg-slate-900 text-white border-slate-700 dark:bg-slate-800',
        ]"
      >
        {{ store.toastMessage }}
      </div>
    </transition>
  </div>
</template>
