<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">系統總覽與維運中心</h1>
        <p class="text-sm text-slate-500 mt-1">即時檢視節點資源、資料庫熱備份、Discord Webhook 與背景排程任務</p>
      </div>
      <div class="flex items-center gap-2">
        <button
          type="button"
          :disabled="runningBackup"
          class="px-3.5 py-2 text-sm rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white font-medium"
          @click="runBackup"
        >
          {{ runningBackup ? '備份中...' : '立即執行資料庫熱備份' }}
        </button>
        <button
          type="button"
          :disabled="refreshing"
          class="px-3.5 py-2 text-sm rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
          @click="load"
        >
          {{ refreshing ? '讀取中...' : '重新整理' }}
        </button>
      </div>
    </div>

    <div v-if="notice" class="p-4 rounded-xl bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-300 dark:border-emerald-800 text-sm text-emerald-800 dark:text-emerald-200">
      {{ notice }}
    </div>
    <div v-if="errorMsg" role="alert" class="p-4 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-300 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-200">
      {{ errorMsg }}
    </div>

    <div v-if="summary" class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">註冊使用者</div>
        <div class="text-2xl font-bold mt-1">{{ summary.total_users }}</div>
      </div>
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">線上節點 / 總節點</div>
        <div class="text-2xl font-bold mt-1">
          <span class="text-emerald-600">{{ summary.online_nodes }}</span> / {{ summary.total_nodes }}
        </div>
      </div>
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">總實體容量上限</div>
        <div class="text-2xl font-bold mt-1">{{ formatBytes(summary.total_physical_bytes) }}</div>
      </div>
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">已分配容量</div>
        <div class="text-2xl font-bold mt-1">{{ formatBytes(summary.total_allocated_bytes) }}</div>
      </div>
    </div>

    <!-- 完整增量備份與災難復原倉庫 -->
    <BackupVaultPanel @changed="load" />

    <!-- Discord Webhook 通知設定 -->
    <section class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-3">
      <h2 class="font-semibold text-sm">Discord Webhook 事件通知</h2>
      <form class="flex gap-2" @submit.prevent="saveWebhook">
        <input
          v-model="webhookUrl"
          type="url"
          placeholder="https://discord.com/api/webhooks/..."
          class="flex-1 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <button type="submit" :disabled="savingWebhook" class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm font-medium">
          {{ savingWebhook ? '保存中...' : '保存' }}
        </button>
      </form>
    </section>

    <!-- 背景排程與遷移任務 -->
    <section class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-hidden">
      <div class="px-5 py-4 border-b border-slate-200 dark:border-slate-800 font-semibold">背景工作紀錄（備份 / 跨節點遷移）</div>
      <div class="divide-y divide-slate-100 dark:divide-slate-800">
        <div v-if="jobs.length === 0" class="p-6 text-sm text-slate-500 text-center">尚無背景工作</div>
        <div v-for="j in jobs" :key="j.id" class="px-5 py-3 flex items-center justify-between gap-4 text-sm">
          <div>
            <span class="font-mono text-xs px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 mr-2">{{ j.job_type }}</span>
            <span class="font-medium">{{ j.status }}</span>
            <span class="text-slate-400 ml-2">({{ Math.round(j.progress) }}%)</span>
            <span v-if="j.error_message" class="text-rose-500 text-xs ml-2">{{ j.error_message }}</span>
          </div>
          <div class="text-xs text-slate-400">{{ new Date(j.updated_at).toLocaleString('zh-TW') }}</div>
        </div>
      </div>
    </section>

    <!-- 最近操作紀錄 -->
    <section class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-hidden">
      <div class="px-5 py-4 border-b border-slate-200 dark:border-slate-800 font-semibold">最近操作紀錄</div>
      <div class="divide-y divide-slate-100 dark:divide-slate-800">
        <div v-if="auditLogs.length === 0" class="p-6 text-sm text-slate-500 text-center">尚無操作紀錄</div>
        <div v-for="log in auditLogs" :key="log.id" class="px-5 py-3 flex items-center justify-between gap-4 text-sm">
          <div>
            <span class="font-medium">{{ log.username || '系統' }}</span>
            <span class="text-slate-500 mx-2">{{ log.detail }}</span>
            <span class="text-xs px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-500">{{ log.action }}</span>
          </div>
          <div class="text-xs text-slate-400 shrink-0">{{ new Date(log.created_at).toLocaleString('zh-TW') }}</div>
        </div>
      </div>
    </section>

    <!-- 危險區域：徹底回復原廠設定 -->
    <section class="p-5 rounded-2xl bg-rose-50/70 dark:bg-rose-950/20 border border-rose-300 dark:border-rose-900 space-y-3">
      <div class="font-semibold text-rose-700 dark:text-rose-300 text-sm">危險區域：徹底回復原廠設定（Factory Reset）</div>
      <p class="text-xs text-rose-600/90 dark:text-rose-400">
        此操作將永久清空所有資料庫（含使用者、節點、檔案紀錄）、備份與本機儲存物件，不留任何殘留。執行後伺服器將自動關閉，重新啟動即回到初始化精靈。
      </p>
      <button
        type="button"
        class="px-4 py-2 text-xs rounded-lg bg-rose-600 hover:bg-rose-700 text-white font-medium"
        @click="factoryResetOpen = true"
      >
        回復原廠設定（清除全部資料）
      </button>
    </section>

    <!-- 回復原廠設定專用驗證視窗（確認字詞 + 管理員密碼 + 2FA） -->
    <FactoryResetModal
      :open="factoryResetOpen"
      @close="factoryResetOpen = false"
      @completed="onFactoryResetCompleted"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { apiRequest, formatBytes, type AuditLog } from '@/api/client'
import BackupVaultPanel from '@/components/BackupVaultPanel.vue'
import FactoryResetModal from '@/components/FactoryResetModal.vue'

interface DashboardSummary {
  total_users: number
  total_nodes: number
  online_nodes: number
  offline_nodes: number
  total_physical_bytes: number
  total_used_bytes: number
  total_allocated_bytes: number
}

interface JobItem {
  id: string
  job_type: string
  status: string
  progress: number
  error_message?: string
  updated_at: string
}

const summary = ref<DashboardSummary | null>(null)
const auditLogs = ref<AuditLog[]>([])
const jobs = ref<JobItem[]>([])
const webhookUrl = ref('')
const notice = ref('')
const errorMsg = ref('')
const refreshing = ref(false)
const runningBackup = ref(false)
const savingWebhook = ref(false)
const factoryResetOpen = ref(false)

async function load() {
  if (refreshing.value) return
  refreshing.value = true
  errorMsg.value = ''
  try {
    const [dash, jobRes] = await Promise.all([
      apiRequest<{ summary: DashboardSummary; audit_logs: AuditLog[]; discord_webhook_url?: string }>('/api/v1/admin/dashboard'),
      apiRequest<{ jobs: JobItem[] }>('/api/v1/admin/jobs'),
    ])
    summary.value = dash.summary
    auditLogs.value = dash.audit_logs || []
    jobs.value = jobRes.jobs || []
    if (typeof dash.discord_webhook_url === 'string') {
      webhookUrl.value = dash.discord_webhook_url
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '載入系統總覽資料失敗'
  } finally {
    refreshing.value = false
  }
}

async function runBackup() {
  if (runningBackup.value) return
  runningBackup.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ manifest: { backup_file: string; sha256: string } }>('/api/v1/admin/backups/run', {
      method: 'POST',
    })
    notice.value = `資料庫熱備份完成：${res.manifest.backup_file}（SHA-256: ${res.manifest.sha256.slice(0, 16)}...）`
    await load()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '執行資料庫熱備份失敗'
  } finally {
    runningBackup.value = false
  }
}

async function saveWebhook() {
  if (savingWebhook.value) return
  savingWebhook.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/admin/settings/webhook', {
      method: 'PUT',
      body: JSON.stringify({ discord_webhook_url: webhookUrl.value }),
    })
    notice.value = '已更新 Discord Webhook 設定'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '保存 Discord Webhook 失敗'
  } finally {
    savingWebhook.value = false
  }
}

function onFactoryResetCompleted(message: string) {
  notice.value = message
}

onMounted(load)
</script>
