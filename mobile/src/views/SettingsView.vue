<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { Check, Gift, History, Moon, Plus, Server, Sun, Trash2 } from 'lucide-vue-next'
import type { ActivityLogItem } from '@/domain/models'
import { useDialogStore } from '@/stores/dialogStore'
import { useSessionStore } from '@/stores/sessionStore'
import { useSettingsStore } from '@/stores/settingsStore'
import { formatDateTime } from '@/utils/format'

const router = useRouter()
const session = useSessionStore()
const settingsStore = useSettingsStore()
const dialog = useDialogStore()

const redeemInput = ref('')
const redeemMsg = ref('')
const redeemLoading = ref(false)

const showLogs = ref(false)
const logs = ref<ActivityLogItem[]>([])
const logsLoading = ref(false)

async function handleRedeem() {
  if (!redeemInput.value.trim()) return
  redeemLoading.value = true
  redeemMsg.value = ''
  try {
    const msg = await session.getClient().redeemCode(redeemInput.value)
    redeemMsg.value = msg
    redeemInput.value = ''
    await session.refreshAccount()
  } catch (err) {
    redeemMsg.value = err instanceof Error ? err.message : '兌換失敗'
  } finally {
    redeemLoading.value = false
  }
}

async function toggleLogs() {
  showLogs.value = !showLogs.value
  if (showLogs.value && logs.value.length === 0) {
    logsLoading.value = true
    try {
      logs.value = (await session.getClient().listActivityLogs()).slice(0, 20)
    } catch {
      logs.value = []
    } finally {
      logsLoading.value = false
    }
  }
}

async function handleRemoveServer(id: string) {
  const ok = await dialog.confirm({
    title: '移除伺服器連線',
    message: '確定要移除此伺服器連線設定嗎？',
    confirmText: '移除',
    danger: true,
  })
  if (!ok) return
  await session.removeServer(id)
  if (!session.isAuthenticated) {
    await router.replace({ name: 'connect' })
  }
}
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-5">
    <header class="pt-2">
      <h1 class="text-lg font-bold">設定與伺服器</h1>
    </header>

    <!-- 多伺服器管理 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3">
      <div class="flex items-center justify-between">
        <h2 class="text-sm font-semibold flex items-center gap-1.5">
          <Server class="w-4 h-4 text-blue-500" /> 已連線伺服器
        </h2>
        <button
          type="button"
          class="inline-flex items-center gap-1 text-xs font-semibold text-blue-600 dark:text-blue-400"
          @click="router.push({ name: 'connect' })"
        >
          <Plus class="w-3.5 h-3.5" /> 新增伺服器
        </button>
      </div>

      <ul class="space-y-2">
        <li
          v-for="srv in session.servers"
          :key="srv.id"
          class="flex items-center justify-between gap-2 p-3 rounded-xl border"
          :class="
            srv.id === session.activeServerId
              ? 'border-blue-500 bg-blue-50/60 dark:bg-blue-950/30'
              : 'border-slate-200 dark:border-slate-800'
          "
        >
          <button type="button" class="min-w-0 flex-1 text-left" @click="session.switchServer(srv.id)">
            <div class="flex items-center gap-1.5">
              <p class="text-sm font-semibold truncate">{{ srv.name }}</p>
              <Check v-if="srv.id === session.activeServerId" class="w-3.5 h-3.5 text-blue-600 shrink-0" />
            </div>
            <p class="text-xs text-slate-500 truncate">{{ srv.username }} · {{ srv.baseUrl }}</p>
          </button>
          <button
            type="button"
            class="p-2 text-slate-400 hover:text-red-500"
            aria-label="移除伺服器"
            @click="handleRemoveServer(srv.id)"
          >
            <Trash2 class="w-4 h-4" />
          </button>
        </li>
      </ul>
    </section>

    <!-- 空間／方案兌換碼 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3">
      <h2 class="text-sm font-semibold flex items-center gap-1.5">
        <Gift class="w-4 h-4 text-amber-500" /> 空間／方案兌換碼
      </h2>
      <form class="flex gap-2" @submit.prevent="handleRedeem">
        <input
          v-model="redeemInput"
          type="text"
          placeholder="輸入兌換碼..."
          class="flex-1 px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent text-sm uppercase"
        />
        <button
          type="submit"
          :disabled="redeemLoading"
          class="px-4 py-2 rounded-xl bg-blue-600 text-white text-xs font-semibold disabled:opacity-50"
        >
          兌換
        </button>
      </form>
      <p v-if="redeemMsg" class="text-xs text-blue-600 dark:text-blue-400">{{ redeemMsg }}</p>
    </section>

    <!-- 個人操作紀錄 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3">
      <button type="button" class="w-full flex items-center justify-between text-sm font-semibold" @click="toggleLogs">
        <span class="flex items-center gap-1.5">
          <History class="w-4 h-4 text-violet-500" /> 個人最近操作紀錄
        </span>
        <span class="text-xs text-blue-600 dark:text-blue-400">{{ showLogs ? '收合' : '檢視' }}</span>
      </button>
      <div v-if="showLogs" class="pt-1">
        <p v-if="logsLoading" class="text-xs text-slate-400 text-center py-4">載入紀錄中...</p>
        <p v-else-if="logs.length === 0" class="text-xs text-slate-400 text-center py-4">目前沒有操作紀錄</p>
        <ul v-else class="divide-y divide-slate-200 dark:divide-slate-800 text-xs">
          <li v-for="log in logs" :key="log.id" class="py-2 space-y-0.5">
            <p class="font-medium text-slate-700 dark:text-slate-200">{{ log.detail || log.action }}</p>
            <p class="text-[11px] text-slate-400">
              {{ formatDateTime(log.created_at) }}
              <span v-if="log.ip_address"> · {{ log.ip_address }}</span>
            </p>
          </li>
        </ul>
      </div>
    </section>

    <!-- 外觀主題 -->
    <section class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-3">
      <h2 class="text-sm font-semibold flex items-center gap-1.5">
        <Sun class="w-4 h-4 text-amber-500 dark:hidden" />
        <Moon class="w-4 h-4 text-blue-400 hidden dark:inline" />
        外觀主題
      </h2>
      <div class="grid grid-cols-3 gap-2">
        <button
          v-for="opt in [
            { value: 'system', label: '跟隨系統' },
            { value: 'light', label: '淺色' },
            { value: 'dark', label: '深色' },
          ] as const"
          :key="opt.value"
          type="button"
          class="py-2 rounded-xl border text-xs font-medium transition-colors"
          :class="
            settingsStore.settings.theme === opt.value
              ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/40 text-blue-600 dark:text-blue-300'
              : 'border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-400'
          "
          @click="settingsStore.updateSettings({ theme: opt.value })"
        >
          {{ opt.label }}
        </button>
      </div>
    </section>

    <!-- 應用程式資訊 -->
    <section class="text-center text-xs text-slate-400 space-y-1 pt-2">
      <p>MyCloud Mobile v3.0.0（{{ session.bridge.isNative ? 'Capacitor 原生模式' : 'Web / PWA 模式' }}）</p>
      <p>目前網路：{{ session.network.connected ? session.network.connectionType.toUpperCase() : '離線' }}</p>
    </section>
  </div>
</template>
