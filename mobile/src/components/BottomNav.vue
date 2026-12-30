<script setup lang="ts">
import { useRoute, useRouter } from 'vue-router'
import { ArrowUpDown, Folder, Home, Image as ImageIcon, Settings } from 'lucide-vue-next'
import { useTransferStore } from '@/stores/transferStore'

const route = useRoute()
const router = useRouter()
const transfers = useTransferStore()

const items = [
  { name: 'home', label: '首頁', icon: Home },
  { name: 'files', label: '檔案', icon: Folder },
  { name: 'photos', label: '相簿', icon: ImageIcon },
  { name: 'transfers', label: '傳輸', icon: ArrowUpDown },
  { name: 'settings', label: '設定', icon: Settings },
] as const
</script>

<template>
  <nav
    class="fixed bottom-0 inset-x-0 z-30 border-t border-slate-200/80 dark:border-slate-800 bg-white/95 dark:bg-slate-900/95 backdrop-blur-md safe-bottom"
  >
    <div class="max-w-lg mx-auto grid grid-cols-5 h-15">
      <button
        v-for="item in items"
        :key="item.name"
        type="button"
        class="relative flex flex-col items-center justify-center gap-0.5 text-xs transition-colors"
        :class="
          route.name === item.name
            ? 'text-blue-600 dark:text-blue-400 font-semibold'
            : 'text-slate-500 dark:text-slate-400'
        "
        @click="router.push({ name: item.name })"
      >
        <div class="relative">
          <component :is="item.icon" class="w-5 h-5" />
          <span
            v-if="item.name === 'transfers' && transfers.activeCount > 0"
            class="absolute -top-1.5 -right-2.5 min-w-4 h-4 px-1 rounded-full bg-blue-600 text-white text-[10px] leading-4 text-center font-bold"
          >
            {{ transfers.activeCount }}
          </span>
        </div>
        <span>{{ item.label }}</span>
      </button>
    </div>
  </nav>
</template>
