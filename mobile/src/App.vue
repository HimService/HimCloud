<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AppDialog from '@/components/AppDialog.vue'
import BottomNav from '@/components/BottomNav.vue'
import FilePreviewSheet from '@/components/FilePreviewSheet.vue'
import { backNavigation, bindHardwareBackButton } from '@/platform/backNavigation'
import { useDriveStore } from '@/stores/driveStore'
import { useSessionStore } from '@/stores/sessionStore'
import { useSettingsStore } from '@/stores/settingsStore'

const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const settings = useSettingsStore()
const driveStore = useDriveStore()

const exitToastVisible = ref(false)
let exitToastTimer: ReturnType<typeof setTimeout> | null = null
let unbindBackButton: (() => void) | null = null
let unregisterPreviewBack: (() => void) | null = null

const showBottomNav = computed(() => session.isAuthenticated && route.name !== 'connect')

function showExitPrompt() {
  exitToastVisible.value = true
  if (exitToastTimer) clearTimeout(exitToastTimer)
  exitToastTimer = setTimeout(() => {
    exitToastVisible.value = false
  }, 2000)
}

onMounted(async () => {
  await session.hydrate()
  await settings.hydrate()

  // 優先處理全螢幕預覽關閉
  unregisterPreviewBack = backNavigation.register(() => {
    if (driveStore.activePreview) {
      driveStore.closePreview()
      return true
    }
    return false
  })

  // 綁定 Android 硬體／手勢返回鍵
  unbindBackButton = bindHardwareBackButton(router, showExitPrompt)
})

onUnmounted(() => {
  unbindBackButton?.()
  unregisterPreviewBack?.()
  if (exitToastTimer) clearTimeout(exitToastTimer)
})
</script>

<template>
  <div class="min-h-full flex flex-col bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
    <!-- 離線橫幅提示 -->
    <div
      v-if="!session.network.connected"
      class="safe-top bg-amber-500 text-white text-xs font-medium text-center py-1.5 px-3"
    >
      目前處於離線狀態，部分雲端操作將在恢復連線後可用
    </div>

    <main class="flex-1 flex flex-col" :class="showBottomNav ? 'pb-20' : ''">
      <router-view />
    </main>

    <!-- 首頁雙擊返回鍵退出提示 -->
    <div
      v-if="exitToastVisible"
      class="fixed bottom-24 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-full bg-slate-900/90 dark:bg-slate-800 text-white text-xs font-medium shadow-lg whitespace-nowrap"
    >
      再按一次返回鍵退出 MyCloud
    </div>

    <BottomNav v-if="showBottomNav" />
    <FilePreviewSheet />
    <AppDialog />
  </div>
</template>
