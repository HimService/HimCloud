<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { RefreshCw, Terminal, X } from 'lucide-vue-next'
import { getAdminPluginLogs, type PluginLogEntry, type PluginView } from '@/api/plugins'

const props = defineProps<{
  plugin: PluginView | null
}>()

const emit = defineEmits<{
  close: []
}>()

const loading = ref(false)
const autoRefresh = ref(true)
const logs = ref<PluginLogEntry[]>([])
const errorMsg = ref('')
let timer: ReturnType<typeof setInterval> | null = null

async function loadLogs() {
  if (!props.plugin) return
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await getAdminPluginLogs(props.plugin.id, 200)
    logs.value = res.logs || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '讀取日誌失敗'
  } finally {
    loading.value = false
  }
}

function stopTimer() {
  if (timer) {
    clearInterval(timer)
    timer = null
  }
}

function startTimer() {
  stopTimer()
  if (props.plugin && autoRefresh.value) {
    timer = setInterval(loadLogs, 3000)
  }
}

watch(
  () => props.plugin?.id,
  (id) => {
    stopTimer()
    logs.value = []
    if (id) {
      loadLogs()
      startTimer()
    }
  },
  { immediate: true },
)

watch(autoRefresh, () => startTimer())
onUnmounted(stopTimer)

function levelClass(level: string) {
  if (level === 'error') return 'text-rose-400'
  if (level === 'warn') return 'text-amber-300'
  if (level === 'debug') return 'text-slate-400'
  return 'text-emerald-400'
}

function formatTime(iso: string) {
  try {
    return new Date(iso).toLocaleTimeString('zh-TW', { hour12: false })
  } catch {
    return iso
  }
}
</script>

<template>
  <div
    v-if="plugin"
    class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/70 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div class="w-full max-w-3xl rounded-2xl bg-slate-950 text-slate-100 shadow-2xl border border-slate-800 overflow-hidden flex flex-col max-h-[82vh]">
      <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <Terminal class="size-4 text-blue-400" />
          <div>
            <h3 class="text-sm font-semibold">插件即時日誌 — {{ plugin.name }}</h3>
            <p class="text-[11px] text-slate-400 font-mono">{{ plugin.id }}（最近 200 筆）</p>
          </div>
        </div>
        <div class="flex items-center gap-3">
          <label class="flex items-center gap-1.5 text-xs text-slate-300 cursor-pointer select-none">
            <input v-model="autoRefresh" type="checkbox" class="rounded border-slate-600 bg-slate-800 text-blue-500" />
            每 3 秒自動刷新
          </label>
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg bg-slate-800 px-2.5 py-1 text-xs text-slate-200 hover:bg-slate-700"
            @click="loadLogs"
          >
            <RefreshCw class="size-3.5" :class="{ 'animate-spin': loading }" />
            刷新
          </button>
          <button type="button" class="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white" @click="emit('close')">
            <X class="size-4" />
          </button>
        </div>
      </div>

      <div v-if="errorMsg" class="bg-rose-950/60 px-5 py-2 text-xs text-rose-300 border-b border-rose-900">
        {{ errorMsg }}
      </div>

      <div class="flex-1 overflow-y-auto p-4 font-mono text-xs space-y-1.5">
        <div v-if="logs.length === 0" class="py-12 text-center text-slate-500">
          目前尚無日誌紀錄。啟用插件並觸發事件後，日誌將即時顯示於此。
        </div>
        <div v-for="(entry, idx) in logs" :key="idx" class="flex flex-wrap items-baseline gap-2 leading-relaxed">
          <span class="text-slate-500 shrink-0">{{ formatTime(entry.timestamp) }}</span>
          <span class="uppercase font-semibold shrink-0 w-11" :class="levelClass(entry.level)">{{ entry.level }}</span>
          <span class="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-slate-300 shrink-0">{{ entry.source }}</span>
          <span class="text-slate-100 break-all">{{ entry.message }}</span>
          <span v-if="entry.fields && Object.keys(entry.fields).length > 0" class="text-slate-400 text-[11px]">
            {{ JSON.stringify(entry.fields) }}
          </span>
        </div>
      </div>
    </div>
  </div>
</template>
