<template>
  <div
    v-if="node"
    class="fixed inset-0 z-50 bg-black/60 backdrop-blur-[1px] flex items-center justify-center p-4"
    @click.self="$emit('close')"
  >
    <div class="bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 rounded-2xl max-w-4xl w-full max-h-[90vh] flex flex-col overflow-hidden shadow-2xl">
      <!-- 標題列 -->
      <div class="px-6 py-4 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-3">
        <div class="min-w-0">
          <div class="flex items-center gap-2 flex-wrap">
            <h3 class="font-bold text-lg truncate">節點即時監控：{{ node.name }}</h3>
            <span
              v-if="node.maintenance_mode"
              class="px-2 py-0.5 rounded-full text-xs font-semibold bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300"
            >
              維護模式（禁寫入／可下載）
            </span>
          </div>
          <p class="text-xs text-slate-400 mt-0.5">
            地區：{{ node.region }} · 每 5 秒自動刷新 · 節點 ID：{{ node.id.slice(0, 8) }}
          </p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
            @click="fetchMetrics"
          >
            立即刷新
          </button>
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg bg-slate-800 dark:bg-slate-700 text-white whitespace-nowrap"
            @click="$emit('close')"
          >
            關閉
          </button>
        </div>
      </div>

      <div class="p-6 overflow-y-auto space-y-6">
        <div v-if="errorMsg" class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/40 text-xs text-rose-600">
          {{ errorMsg }}
        </div>

        <!-- 關鍵指標摘要卡 -->
        <div class="grid grid-cols-2 md:grid-cols-5 gap-3 text-xs">
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700">
            <div class="text-slate-400">CPU 使用率</div>
            <div class="text-lg font-bold mt-1">{{ (stats?.cpu_percent ?? 0).toFixed(1) }}%</div>
          </div>
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700">
            <div class="text-slate-400">記憶體 (RAM)</div>
            <div class="text-base font-bold mt-1">{{ formatBytes(stats?.memory_used_bytes || 0) }}</div>
            <div v-if="stats?.memory_max_bytes" class="text-[11px] text-slate-400">
              上限 {{ formatBytes(stats.memory_max_bytes) }}
            </div>
          </div>
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700">
            <div class="text-slate-400">磁碟使用率</div>
            <div class="text-lg font-bold mt-1" :class="diskPercent >= 90 ? 'text-rose-600' : ''">
              {{ diskPercent.toFixed(1) }}%
            </div>
            <div class="text-[11px] text-slate-400">
              {{ formatBytes(node.storage_used_bytes) }} / {{ formatBytes(node.storage_limit_bytes) }}
            </div>
          </div>
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700">
            <div class="text-slate-400">連線延遲</div>
            <div class="text-lg font-bold mt-1">
              {{ latencyMs >= 0 ? `${latencyMs} ms` : '離線' }}
            </div>
          </div>
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/70 border border-slate-200 dark:border-slate-700">
            <div class="text-slate-400">進行中傳輸</div>
            <div class="text-base font-bold mt-1">
              ↑ {{ stats?.active_uploads || 0 }} / ↓ {{ stats?.active_downloads || 0 }}
            </div>
          </div>
        </div>

        <!-- 歷史時序趨勢圖（CPU % 與磁碟使用率 %） -->
        <div class="p-4 rounded-2xl border border-slate-200 dark:border-slate-800 space-y-3">
          <div class="flex items-center justify-between text-xs">
            <span class="font-semibold">資源趨勢（最近 {{ history.length }} 筆採樣）</span>
            <div class="flex items-center gap-4">
              <span class="inline-flex items-center gap-1.5 text-blue-600">
                <span class="w-2.5 h-2.5 rounded-full bg-blue-600 inline-block" /> CPU (%)
              </span>
              <span class="inline-flex items-center gap-1.5 text-emerald-600">
                <span class="w-2.5 h-2.5 rounded-full bg-emerald-500 inline-block" /> 磁碟 (%)
              </span>
            </div>
          </div>
          <div class="w-full h-32">
            <svg viewBox="0 0 600 100" preserveAspectRatio="none" class="w-full h-full overflow-visible">
              <line x1="0" y1="10" x2="600" y2="10" stroke="#ef4444" stroke-dasharray="4 4" stroke-opacity="0.4" stroke-width="1" />
              <line x1="0" y1="50" x2="600" y2="50" stroke="currentColor" class="text-slate-200 dark:text-slate-800" stroke-width="1" />
              <line x1="0" y1="90" x2="600" y2="90" stroke="currentColor" class="text-slate-200 dark:text-slate-800" stroke-width="1" />
              <path v-if="cpuPath" :d="cpuPath" fill="none" stroke="#2563eb" stroke-width="2" stroke-linejoin="round" />
              <path v-if="diskPath" :d="diskPath" fill="none" stroke="#10b981" stroke-width="2" stroke-linejoin="round" />
            </svg>
          </div>
        </div>

        <!-- 節點排空遷移區塊 -->
        <div class="p-4 rounded-2xl border border-amber-200 dark:border-amber-900 bg-amber-50/40 dark:bg-amber-950/20 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div>
              <div class="font-semibold text-sm">節點維護與一鍵排空遷移</div>
              <div class="text-xs text-slate-500 mt-0.5">
                此節點目前承載 <strong>{{ drives.length }}</strong> 顆硬碟。啟動排空將自動開啟維護模式（禁止新寫入），並將所有硬碟背景遷移至目標節點。
              </div>
            </div>
          </div>

          <div v-if="targetCandidates.length > 0 && drives.length > 0" class="flex flex-wrap items-center gap-2">
            <select
              v-model="targetNodeId"
              class="px-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
            >
              <option value="">請選擇接收遷移的目標節點...</option>
              <option v-for="cand in targetCandidates" :key="cand.id" :value="cand.id">
                {{ cand.name }}（{{ cand.region }} · 已用 {{ formatBytes(cand.storage_used_bytes) }} / {{ formatBytes(cand.storage_limit_bytes) }}）
              </option>
            </select>
            <button
              type="button"
              :disabled="!targetNodeId || draining"
              class="px-3.5 py-1.5 text-xs font-medium rounded-lg bg-amber-600 hover:bg-amber-700 disabled:opacity-40 text-white"
              @click="startDrain"
            >
              {{ draining ? '排空排程中...' : `排空全部 ${drives.length} 顆硬碟` }}
            </button>
          </div>
          <div v-else-if="drives.length === 0" class="text-xs text-emerald-600 dark:text-emerald-400">
            此節點目前已無任何承載硬碟，可安全下線或進行硬體維護。
          </div>
          <div v-else class="text-xs text-slate-500">
            目前沒有其他可用的在線目標節點，請先新增並連線外部儲存節點後再執行排空遷移。
          </div>

          <div v-if="drainMessage" class="text-xs text-emerald-700 dark:text-emerald-300 font-medium">
            {{ drainMessage }}
          </div>

          <!-- 排空遷移任務進度 -->
          <div v-if="drainJobs.length > 0" class="space-y-1.5 pt-2 border-t border-amber-200/70 dark:border-amber-900/60">
            <div class="text-xs font-semibold text-slate-600 dark:text-slate-300">近期遷移排空任務</div>
            <div
              v-for="job in drainJobs.slice(0, 8)"
              :key="job.id"
              class="flex items-center justify-between text-xs py-1"
            >
              <span class="font-mono text-slate-500 truncate max-w-md">{{ job.id.slice(0, 8) }} · {{ job.status }}</span>
              <div class="flex items-center gap-2">
                <UsageBar class="w-24" label="任務進度" :value="job.progress||0"/>
                <span class="w-9 text-right">{{ job.progress || 0 }}%</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import { computed, onUnmounted, ref, watch } from 'vue'
import { apiRequest, formatBytes } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'

export interface MonitorNodeInfo {
  id: string
  name: string
  region: string
  status: string
  maintenance_mode: boolean
  storage_used_bytes: number
  storage_limit_bytes: number
}

interface MetricPoint {
  timestamp: string
  cpu_percent: number
  memory_used_bytes: number
  memory_max_bytes: number
  storage_used_bytes: number
  storage_limit_bytes: number
  active_uploads: number
  active_downloads: number
  latency_ms: number
}

const props = defineProps<{
  node: MonitorNodeInfo | null
  allNodes: MonitorNodeInfo[]
}>()

const emit = defineEmits<{
  close: []
  updated: []
}>()

const { confirm } = useConfirm()

const stats = ref<{
  cpu_percent: number
  memory_used_bytes: number
  memory_max_bytes: number
  active_uploads: number
  active_downloads: number
} | null>(null)
const latencyMs = ref(-1)
const history = ref<MetricPoint[]>([])
const drives = ref<Array<{ id: string; name: string; used_bytes: number }>>([])
const drainJobs = ref<Array<{ id: string; status: string; progress: number; error_message?: string }>>([])
const targetNodeId = ref('')
const draining = ref(false)
const drainMessage = ref('')
const errorMsg = ref('')

let pollTimer: ReturnType<typeof setInterval> | null = null

const targetCandidates = computed(() =>
  props.allNodes.filter(
    (n) =>
      props.node &&
      n.id !== props.node.id &&
      n.status === 'online' &&
      !n.maintenance_mode,
  ),
)

const diskPercent = computed(() => {
  if (!props.node || !props.node.storage_limit_bytes) return 0
  return Math.min(100, (props.node.storage_used_bytes / props.node.storage_limit_bytes) * 100)
})

function buildLinePath(values: number[]): string {
  if (values.length === 0) return ''
  const stepX = values.length === 1 ? 0 : 600 / (values.length - 1)
  return values
    .map((v, idx) => {
      const clamped = Math.min(100, Math.max(0, v))
      const x = Number((idx * stepX).toFixed(1))
      const y = Number((96 - (clamped / 100) * 88).toFixed(1))
      return `${idx === 0 ? 'M' : 'L'}${x},${y}`
    })
    .join(' ')
}

const cpuPath = computed(() => buildLinePath(history.value.map((p) => p.cpu_percent || 0)))
const diskPath = computed(() =>
  buildLinePath(
    history.value.map((p) =>
      p.storage_limit_bytes > 0 ? (p.storage_used_bytes / p.storage_limit_bytes) * 100 : 0,
    ),
  ),
)

async function fetchMetrics() {
  if (!props.node) return
  errorMsg.value = ''
  try {
    const res = await apiRequest<{
      stats: typeof stats.value
      latency_ms: number
      history: MetricPoint[]
      drives: typeof drives.value
      drain_jobs: typeof drainJobs.value
    }>(`/api/v1/admin/nodes/${props.node.id}/metrics`)
    stats.value = res.stats || null
    latencyMs.value = typeof res.latency_ms === 'number' ? res.latency_ms : -1
    history.value = res.history || []
    drives.value = res.drives || []
    drainJobs.value = res.drain_jobs || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '讀取節點監控指標失敗'
  }
}

async function startDrain() {
  if (!props.node || !targetNodeId.value) return
  const target = targetCandidates.value.find((n) => n.id === targetNodeId.value)
  const ok = await confirm({
    title: '確認啟動節點排空遷移',
    message: `確定要將節點「${props.node.name}」的 ${drives.value.length} 顆硬碟全部遷移至「${target?.name || targetNodeId.value}」嗎？`,
    detail: '系統會自動將來源節點切入維護模式（禁止新檔案寫入，保留下載），並由背景排程器逐一搬移實體物件。',
    confirmText: '開始排空遷移',
    severity: 'warning',
  })
  if (!ok) return

  draining.value = true
  drainMessage.value = ''
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ queued_count: number }>(`/api/v1/admin/nodes/${props.node.id}/drain`, {
      method: 'POST',
      body: JSON.stringify({ target_node_id: targetNodeId.value }),
    })
    drainMessage.value = `已將節點切入維護模式，並成功排入 ${res.queued_count} 個硬碟遷移任務。`
    emit('updated')
    await fetchMetrics()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '啟動排空遷移失敗'
  } finally {
    draining.value = false
  }
}

function stopPolling() {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

watch(
  () => props.node?.id,
  (id) => {
    stopPolling()
    drainMessage.value = ''
    targetNodeId.value = ''
    if (id) {
      void fetchMetrics()
      pollTimer = setInterval(() => {
        void fetchMetrics()
      }, 5000)
    }
  },
  { immediate: true },
)

onUnmounted(stopPolling)
</script>
