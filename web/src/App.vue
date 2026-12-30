<template>
  <RouterView v-slot="{ Component, route }">
    <Transition name="sign-in" :css="enteringHome">
      <div v-if="Component" :key="route.matched[0]?.path">
        <component :is="Component" />
      </div>
    </Transition>
  </RouterView>
  <!-- 全域下載與 ZIP 打包進度浮動視窗（類似 Google 雲端硬碟右下角狀態列） -->
  <DownloadActivityTray />
  <!-- 全域危險操作二次確認對話框，永遠渲染於最上層 -->
  <ConfirmDialog />
  <!-- 全域文字／密碼輸入對話框（取代原生 window.prompt） -->
  <InputDialog />
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { RouterView, useRoute } from 'vue-router'
import ConfirmDialog from '@/components/ConfirmDialog.vue'
import InputDialog from '@/components/InputDialog.vue'
import DownloadActivityTray from '@/components/DownloadActivityTray.vue'
import { useConfirmStore } from '@/stores/confirm'
import { useInputDialogStore } from '@/stores/inputDialog'

const route = useRoute()
const confirmStore = useConfirmStore()
const inputDialogStore = useInputDialogStore()
const enteringHome = ref(false)

watch(() => route.name, (to, from) => {
  enteringHome.value = to === 'home' && (from === 'login' || from === 'login-2fa')
})

// 路由切換時自動取消殘留的確認／輸入對話框，避免舊頁面狀態誤觸執行
watch(() => route.fullPath, () => {
  if (confirmStore.isOpen) {
    confirmStore.cancelAll()
  }
  if (inputDialogStore.isOpen) {
    inputDialogStore.cancelAll()
  }
})
</script>

<style>
@media (prefers-reduced-motion: no-preference) {
  .sign-in-leave-active {
    position: fixed;
    inset: 0;
    z-index: 100;
    pointer-events: none;
    transition: opacity 420ms ease-in-out;
  }

  .sign-in-leave-to {
    opacity: 0;
  }

  .sign-in-enter-active {
    transition: transform 460ms cubic-bezier(.22, 1, .36, 1);
  }

  .sign-in-enter-from {
    transform: translateY(8px);
  }
}
</style>
