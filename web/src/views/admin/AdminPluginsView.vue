<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  FolderSearch,
  Power,
  PowerOff,
  Puzzle,
  RefreshCw,
  Settings,
  ShieldAlert,
  Terminal,
  Trash2,
  Upload,
} from 'lucide-vue-next'
import {
  disableAdminPlugin,
  enableAdminPlugin,
  installAdminPluginZip,
  listAdminPlugins,
  pingAdminPlugin,
  reloadAdminPlugin,
  rescanAdminPlugins,
  uninstallAdminPlugin,
  updateAdminPluginConfig,
  type PluginView,
} from '@/api/plugins'
import PluginApprovalModal from '@/components/plugins/PluginApprovalModal.vue'
import PluginConfigForm from '@/components/plugins/PluginConfigForm.vue'
import PluginLogsModal from '@/components/plugins/PluginLogsModal.vue'

const loading = ref(true)
const rescanning = ref(false)
const installing = ref(false)
const busyPluginId = ref('')
const systemEnabled = ref(true)
const pluginsDir = ref('plugins')
const plugins = ref<PluginView[]>([])
const bannerMessage = ref('')
const bannerError = ref('')

const fileInputRef = ref<HTMLInputElement | null>(null)
const approvalTarget = ref<PluginView | null>(null)
const configTarget = ref<PluginView | null>(null)
const logsTarget = ref<PluginView | null>(null)

const stats = computed(() => {
  let running = 0
  let disabled = 0
  let attention = 0
  for (const p of plugins.value) {
    if (p.status === 'running') running++
    else if (p.status === 'disabled') disabled++
    else attention++
  }
  return { total: plugins.value.length, running, disabled, attention }
})

async function fetchPlugins() {
  loading.value = true
  bannerError.value = ''
  try {
    const res = await listAdminPlugins()
    systemEnabled.value = res.enabled
    pluginsDir.value = res.plugins_dir || 'plugins'
    plugins.value = res.plugins || []
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '載入插件清單失敗'
  } finally {
    loading.value = false
  }
}

async function handleRescan() {
  rescanning.value = true
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await rescanAdminPlugins()
    systemEnabled.value = res.enabled
    pluginsDir.value = res.plugins_dir || 'plugins'
    plugins.value = res.plugins || []
    bannerMessage.value = res.message || '已完成插件目錄重新掃描'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '重新掃描失敗'
  } finally {
    rescanning.value = false
  }
}

async function handleZipSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return

  installing.value = true
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await installAdminPluginZip(file)
    replacePlugin(res.plugin)
    bannerMessage.value = res.message || '插件壓縮包安裝成功（預設為停用）'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '安裝插件壓縮包失敗'
  } finally {
    installing.value = false
  }
}

async function handleConfirmEnable(approvedCaps: string[]) {
  if (!approvalTarget.value) return
  const targetId = approvalTarget.value.id
  busyPluginId.value = targetId
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await enableAdminPlugin(targetId, approvedCaps)
    replacePlugin(res.plugin)
    approvalTarget.value = null
    bannerMessage.value = res.message || '插件已啟用'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '啟用插件失敗'
    await fetchPlugins()
  } finally {
    busyPluginId.value = ''
  }
}

async function handleDisable(plugin: PluginView) {
  busyPluginId.value = plugin.id
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await disableAdminPlugin(plugin.id)
    replacePlugin(res.plugin)
    bannerMessage.value = res.message || '插件已停用'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '停用插件失敗'
  } finally {
    busyPluginId.value = ''
  }
}

async function handleReload(plugin: PluginView) {
  busyPluginId.value = plugin.id
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await reloadAdminPlugin(plugin.id)
    replacePlugin(res.plugin)
    bannerMessage.value = res.message || '插件已重新載入'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '重新載入插件失敗'
    await fetchPlugins()
  } finally {
    busyPluginId.value = ''
  }
}

async function handlePing(plugin: PluginView) {
  busyPluginId.value = plugin.id
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await pingAdminPlugin(plugin.id)
    replacePlugin(res.plugin)
    bannerMessage.value = `插件「${plugin.name}」健康探測正常（RPC 延遲 ${res.latency_ms} ms）`
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '健康探測失敗'
  } finally {
    busyPluginId.value = ''
  }
}

async function handleUninstall(plugin: PluginView) {
  if (!window.confirm(`確定要徹底卸載插件「${plugin.name}」（${plugin.id}）嗎？\n這將停止插件、刪除其目錄並清空所有隔離 KV 資料。`)) {
    return
  }
  busyPluginId.value = plugin.id
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await uninstallAdminPlugin(plugin.id)
    plugins.value = plugins.value.filter((p) => p.id !== plugin.id)
    bannerMessage.value = res.message || '插件已徹底卸載'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '卸載插件失敗'
  } finally {
    busyPluginId.value = ''
  }
}

async function handleSaveConfig(newCfg: Record<string, unknown>) {
  if (!configTarget.value) return
  const targetId = configTarget.value.id
  busyPluginId.value = targetId
  bannerMessage.value = ''
  bannerError.value = ''
  try {
    const res = await updateAdminPluginConfig(targetId, newCfg)
    replacePlugin(res.plugin)
    configTarget.value = null
    bannerMessage.value = res.message || '插件設定已儲存並套用'
  } catch (err) {
    bannerError.value = err instanceof Error ? err.message : '儲存設定失敗'
  } finally {
    busyPluginId.value = ''
  }
}

function replacePlugin(updated: PluginView | null | undefined) {
  if (!updated) return
  const idx = plugins.value.findIndex((p) => p.id === updated.id)
  if (idx >= 0) {
    plugins.value[idx] = updated
  } else {
    plugins.value.push(updated)
  }
}

function statusMeta(status: string) {
  switch (status) {
    case 'running':
      return { label: '執行中', cls: 'bg-emerald-100 text-emerald-700 border-emerald-200' }
    case 'needs_approval':
      return { label: '待權限審閱', cls: 'bg-amber-100 text-amber-800 border-amber-200' }
    case 'error':
      return { label: '執行異常', cls: 'bg-rose-100 text-rose-700 border-rose-200' }
    case 'invalid':
      return { label: '設定無效', cls: 'bg-rose-100 text-rose-700 border-rose-200' }
    default:
      return { label: '已停用', cls: 'bg-slate-100 text-slate-600 border-slate-200' }
  }
}

onMounted(fetchPlugins)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold text-slate-900 flex items-center gap-2.5">
          <Puzzle class="size-6 text-blue-600" />
          插件管理中心
        </h1>
        <p class="mt-1 text-sm text-slate-500">
          掃描目錄：<code class="rounded bg-slate-100 px-1.5 py-0.5 text-slate-700">{{ pluginsDir }}</code>
          · 新安裝或放入目錄的插件一律預設停用，須由管理員審閱權限後手動啟用。
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2.5">
        <input
          ref="fileInputRef"
          type="file"
          accept=".zip,.mcplugin"
          class="hidden"
          @change="handleZipSelected"
        />
        <button
          type="button"
          :disabled="installing || !systemEnabled"
          class="inline-flex items-center gap-2 rounded-xl border border-slate-300 bg-white px-4 py-2.5 text-sm font-medium text-slate-700 shadow-2xs hover:bg-slate-50 disabled:opacity-50"
          @click="fileInputRef?.click()"
        >
          <Upload class="size-4" />
          {{ installing ? '安裝中…' : '上傳安裝 (.zip)' }}
        </button>
        <button
          type="button"
          :disabled="rescanning || !systemEnabled"
          class="inline-flex items-center gap-2 rounded-xl bg-blue-600 px-4 py-2.5 text-sm font-medium text-white shadow-xs hover:bg-blue-700 disabled:opacity-50"
          @click="handleRescan"
        >
          <FolderSearch class="size-4" :class="{ 'animate-pulse': rescanning }" />
          {{ rescanning ? '掃描中…' : '重新掃描插件目錄' }}
        </button>
      </div>
    </div>

    <div v-if="!systemEnabled" class="rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-800 flex items-center gap-2.5">
      <AlertTriangle class="size-5 shrink-0" />
      Panel 插件系統目前已於設定檔（<code>plugins.enabled=false</code>）停用。
    </div>

    <div v-if="bannerMessage" class="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-800 flex items-center gap-2">
      <CheckCircle2 class="size-4 shrink-0" />
      {{ bannerMessage }}
    </div>

    <div v-if="bannerError" class="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700 flex items-center gap-2">
      <AlertTriangle class="size-4 shrink-0" />
      {{ bannerError }}
    </div>

    <!-- 摘要統計卡 -->
    <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <div class="rounded-2xl border border-slate-200 bg-white p-4">
        <div class="text-xs text-slate-500">已發現插件</div>
        <div class="mt-1 text-2xl font-bold text-slate-900">{{ stats.total }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200 bg-white p-4">
        <div class="text-xs text-slate-500">執行中</div>
        <div class="mt-1 text-2xl font-bold text-emerald-600">{{ stats.running }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200 bg-white p-4">
        <div class="text-xs text-slate-500">停用中</div>
        <div class="mt-1 text-2xl font-bold text-slate-600">{{ stats.disabled }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200 bg-white p-4">
        <div class="text-xs text-slate-500">待審核 / 異常</div>
        <div class="mt-1 text-2xl font-bold text-amber-600">{{ stats.attention }}</div>
      </div>
    </div>

    <!-- 插件列表 -->
    <div v-if="loading" class="rounded-2xl border border-slate-200 bg-white p-10 text-center text-sm text-slate-500">
      正在載入插件清單…
    </div>

    <div v-else-if="plugins.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white p-10 text-center space-y-2">
      <Puzzle class="mx-auto size-10 text-slate-300" />
      <div class="font-medium text-slate-700">目前尚未在 {{ pluginsDir }} 目錄發現任何插件</div>
      <p class="text-sm text-slate-500 max-w-md mx-auto">
        可直接點擊右上角「上傳安裝 (.zip)」，或將插件資料夾放入 <code>{{ pluginsDir }}/</code> 後按重新掃描。
      </p>
    </div>

    <div v-else class="grid gap-4">
      <div
        v-for="plugin in plugins"
        :key="plugin.id"
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-2xs transition hover:border-slate-300"
      >
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <h2 class="text-base font-semibold text-slate-900">{{ plugin.name }}</h2>
              <span v-if="plugin.version" class="rounded-md bg-slate-100 px-2 py-0.5 text-xs font-mono text-slate-600">
                v{{ plugin.version }}
              </span>
              <span
                class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-medium"
                :class="statusMeta(plugin.status).cls"
              >
                {{ statusMeta(plugin.status).label }}
              </span>
            </div>
            <div class="text-xs text-slate-400 font-mono">
              {{ plugin.id }}
              <span v-if="plugin.author"> · 作者：{{ plugin.author }}</span>
              <span v-if="plugin.runtime"> · Runtime：{{ plugin.runtime }}</span>
            </div>
            <p v-if="plugin.description" class="text-sm text-slate-600">{{ plugin.description }}</p>

            <!-- 擴充點與權限摘要 -->
            <div class="flex flex-wrap items-center gap-1.5 pt-1.5">
              <span
                v-for="hook in plugin.extensions?.hooks || []"
                :key="'h-' + hook"
                class="rounded-md bg-blue-50 px-2 py-0.5 text-xs text-blue-700 border border-blue-100"
              >
                Event: {{ hook }}
              </span>
              <span
                v-for="sh in plugin.extensions?.sync_hooks || []"
                :key="'sh-' + sh"
                class="rounded-md bg-rose-50 px-2 py-0.5 text-xs text-rose-700 border border-rose-100"
              >
                Intercept: {{ sh }}
              </span>
              <span
                v-for="act in plugin.extensions?.file_actions || []"
                :key="'a-' + act.id"
                class="rounded-md bg-violet-50 px-2 py-0.5 text-xs text-violet-700 border border-violet-100"
              >
                Action: {{ act.label }}
              </span>
              <span
                v-for="pv in plugin.extensions?.previewers || []"
                :key="'pv-' + pv.id"
                class="rounded-md bg-cyan-50 px-2 py-0.5 text-xs text-cyan-700 border border-cyan-100"
              >
                Preview: {{ pv.label }}
              </span>
              <span
                v-for="sc in plugin.extensions?.schedules || []"
                :key="'sc-' + sc.id"
                class="rounded-md bg-teal-50 px-2 py-0.5 text-xs text-teal-700 border border-teal-100"
              >
                Cron: {{ sc.schedule }}
              </span>
              <span
                v-for="wh in plugin.extensions?.webhooks || []"
                :key="'wh-' + wh"
                class="rounded-md bg-indigo-50 px-2 py-0.5 text-xs text-indigo-700 border border-indigo-100"
              >
                Webhook: {{ wh }}
              </span>
              <span
                v-if="plugin.pending_capabilities.length > 0"
                class="inline-flex items-center gap-1 rounded-md bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-700 border border-amber-200"
              >
                <ShieldAlert class="size-3.5" />
                {{ plugin.pending_capabilities.length }} 項待核准
              </span>
            </div>

            <!-- 即時執行統計 -->
            <div v-if="plugin.stats" class="flex flex-wrap items-center gap-3 pt-1 text-[11px] text-slate-500">
              <span>事件：<b>{{ plugin.stats.events_dispatched }}</b></span>
              <span>動作：<b>{{ plugin.stats.actions_invoked }}</b></span>
              <span>攔截：<b>{{ plugin.stats.intercepts_run }}</b></span>
              <span>Webhook：<b>{{ plugin.stats.webhooks_handled }}</b></span>
              <span>錯誤：<b :class="plugin.stats.errors_count > 0 ? 'text-rose-600' : ''">{{ plugin.stats.errors_count }}</b></span>
              <span v-if="plugin.status === 'running'">延遲：<b>{{ plugin.stats.last_ping_ms }} ms</b></span>
            </div>

            <div
              v-if="plugin.last_error"
              class="mt-2 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
            >
              錯誤訊息：{{ plugin.last_error }}
            </div>
          </div>

          <!-- 操作按鈕 -->
          <div class="flex flex-wrap items-center gap-2 shrink-0">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              @click="logsTarget = plugin"
            >
              <Terminal class="size-3.5" />
              日誌
            </button>

            <button
              v-if="plugin.status === 'running'"
              type="button"
              :disabled="busyPluginId === plugin.id"
              class="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              @click="handlePing(plugin)"
            >
              <Activity class="size-3.5" />
              探測
            </button>

            <button
              v-if="plugin.status !== 'invalid'"
              type="button"
              :disabled="busyPluginId === plugin.id"
              class="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              @click="configTarget = plugin"
            >
              <Settings class="size-3.5" />
              設定
            </button>

            <button
              type="button"
              :disabled="busyPluginId === plugin.id"
              class="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              @click="handleReload(plugin)"
            >
              <RefreshCw class="size-3.5" :class="{ 'animate-spin': busyPluginId === plugin.id }" />
              重載
            </button>

            <button
              v-if="plugin.enabled && plugin.status !== 'needs_approval'"
              type="button"
              :disabled="busyPluginId === plugin.id"
              class="inline-flex items-center gap-1.5 rounded-lg border border-rose-200 bg-rose-50 px-2.5 py-1.5 text-xs font-medium text-rose-700 hover:bg-rose-100 disabled:opacity-50"
              @click="handleDisable(plugin)"
            >
              <PowerOff class="size-3.5" />
              停用
            </button>

            <button
              v-else-if="plugin.status !== 'invalid'"
              type="button"
              :disabled="busyPluginId === plugin.id || !systemEnabled"
              class="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-blue-700 disabled:opacity-50"
              @click="approvalTarget = plugin"
            >
              <Power class="size-3.5" />
              {{ plugin.status === 'needs_approval' ? '審閱新權限並啟用' : '審閱權限並啟用' }}
            </button>

            <button
              type="button"
              :disabled="busyPluginId === plugin.id"
              title="卸載插件"
              class="inline-flex items-center rounded-lg border border-slate-200 bg-white p-1.5 text-slate-400 hover:border-rose-200 hover:bg-rose-50 hover:text-rose-600 disabled:opacity-50"
              @click="handleUninstall(plugin)"
            >
              <Trash2 class="size-3.5" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <PluginApprovalModal
      :plugin="approvalTarget"
      :submitting="!!approvalTarget && busyPluginId === approvalTarget.id"
      @close="approvalTarget = null"
      @confirm="handleConfirmEnable"
    />

    <PluginConfigForm
      :plugin="configTarget"
      :saving="!!configTarget && busyPluginId === configTarget.id"
      @close="configTarget = null"
      @save="handleSaveConfig"
    />

    <PluginLogsModal :plugin="logsTarget" @close="logsTarget = null" />
  </div>
</template>
