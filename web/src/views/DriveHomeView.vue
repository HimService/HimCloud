<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">歡迎回來，{{ auth.user?.username }}</h1>
        <p class="text-sm text-slate-500 mt-1">
          目前為 V0.1 基礎架構版本，已就緒多節點架構、權限隔離與硬碟資源管理。
        </p>
      </div>
      <span class="px-3 py-1 rounded-full text-xs font-medium bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300">
        傳輸模式：{{ auth.setupStatus?.transfer_mode || 'cloudflare' }}
      </span>
    </div>

    <!-- 硬碟列表 -->
    <section>
      <h2 class="text-sm font-semibold text-slate-500 uppercase tracking-wider mb-3">我的雲端硬碟</h2>
      <div v-if="auth.drives.length === 0" class="p-8 rounded-2xl border border-dashed border-slate-300 dark:border-slate-700 text-center text-slate-500">
        尚未分配任何雲端硬碟，請由管理員於節點建立硬碟空間。
      </div>
      <div v-else class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
        <div
          v-for="drive in auth.drives"
          :key="drive.id"
          class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 shadow-sm space-y-3"
        >
          <div class="flex items-start justify-between">
            <div class="flex items-center gap-3">
              <div class="w-10 h-10 rounded-xl bg-blue-50 dark:bg-blue-950/60 text-blue-600 dark:text-blue-400 flex items-center justify-center">
                <HardDrive class="w-5 h-5" />
              </div>
              <div>
                <div class="font-semibold">{{ drive.name }}</div>
                <div class="text-xs text-slate-500">節點：{{ drive.node_name || drive.node_id }}</div>
              </div>
            </div>
          </div>

          <div class="space-y-1.5">
            <div class="flex justify-between text-xs text-slate-500">
              <span>已使用 {{ formatBytes(drive.used_bytes) }}</span>
              <span>上限 {{ formatBytes(drive.quota_bytes) }}</span>
            </div>
            <UsageBar capacity label="硬碟使用率" :value="drive.used_bytes" :max="drive.quota_bytes"/>
          </div>

          <div class="text-xs text-slate-400 pt-1 border-t border-slate-100 dark:border-slate-800">
            分片上傳與檔案瀏覽器將於 V0.2 / V0.3 階段掛載至此硬碟
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import { HardDrive } from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'
import { formatBytes } from '@/api/client'

const auth = useAuthStore()


</script>
