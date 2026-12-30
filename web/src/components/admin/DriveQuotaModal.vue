<template>
  <Teleport to="body">
    <div
      v-if="drive"
      class="fixed inset-0 z-[70] bg-slate-950/60 backdrop-blur-[1px] flex items-center justify-center p-3 sm:p-4"
      role="dialog"
      aria-modal="true"
      aria-labelledby="drive-quota-modal-title"
      @click.self="handleClose"
    >
      <form
        class="w-full max-w-lg rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/90 dark:border-slate-800 shadow-2xl overflow-hidden flex flex-col max-h-[90vh]"
        @submit.prevent="handleSubmit"
      >
        <!-- 頂部標題列 -->
        <div class="px-5 sm:px-6 py-4 border-b border-slate-200 dark:border-slate-800 flex items-start justify-between gap-3">
          <div class="min-w-0 flex items-start gap-3">
            <div class="shrink-0 w-9 h-9 rounded-xl bg-blue-50 dark:bg-blue-950/50 border border-blue-200/70 dark:border-blue-800/70 flex items-center justify-center text-blue-600 dark:text-blue-400">
              <HardDrive class="w-4 h-4" />
            </div>
            <div class="min-w-0">
              <h3 id="drive-quota-modal-title" class="text-base font-bold text-slate-900 dark:text-slate-100 truncate">
                修改硬碟額度：{{ drive.name }}
              </h3>
              <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5 truncate">
                節點：{{ drive.node_name || drive.node_id }} · 自由調配 TB / GB / MB 精細空間上限
              </p>
            </div>
          </div>
          <button
            type="button"
            :disabled="saving"
            class="shrink-0 p-1.5 rounded-lg text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50 transition-colors"
            aria-label="關閉視窗"
            @click="handleClose"
          >
            <X class="w-4 h-4" />
          </button>
        </div>

        <!-- 中間內容區 -->
        <div class="px-5 sm:px-6 py-4 space-y-4 overflow-y-auto">
          <!-- 目前空間與調整預覽卡片 -->
          <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 border border-slate-200/80 dark:border-slate-700/70 space-y-2.5">
            <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
              <span class="text-slate-500 dark:text-slate-400">
                目前已用：<strong class="text-slate-700 dark:text-slate-200 font-semibold">{{ formatBytes(drive.used_bytes) }}</strong>
              </span>
              <span class="text-slate-500 dark:text-slate-400">
                原上限：<strong class="text-slate-700 dark:text-slate-200 font-semibold">{{ formatBytes(drive.quota_bytes) }}</strong>
              </span>
            </div>

            <div class="flex flex-wrap items-baseline justify-between gap-2 pt-1 border-t border-slate-200/70 dark:border-slate-700/70">
              <span class="text-xs font-medium text-slate-600 dark:text-slate-300">調整後總額度</span>
              <div class="text-right">
                <div class="text-sm font-bold text-blue-600 dark:text-blue-400">
                  {{ detailedSummary }}
                </div>
                <div class="text-[11px] text-slate-500 dark:text-slate-400">
                  約 {{ formatBytes(computedBytes) }}（{{ computedBytes.toLocaleString() }} Bytes）
                </div>
              </div>
            </div>

            <UsageBar
              capacity
              label="調整後使用率預覽"
              :value="drive.used_bytes"
              :max="Math.max(1, computedBytes)"
            />
          </div>

          <!-- TB / GB / MB 三欄細節調配區 -->
          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-semibold text-slate-700 dark:text-slate-200">細節容量調配</span>
              <div class="flex items-center gap-2">
                <button
                  v-if="canNormalize"
                  type="button"
                  :disabled="saving"
                  class="text-[11px] px-2 py-0.5 rounded-md bg-blue-50 dark:bg-blue-950/50 text-blue-600 dark:text-blue-300 border border-blue-200 dark:border-blue-800 hover:bg-blue-100 dark:hover:bg-blue-900/50 transition-colors"
                  @click="applyNormalize"
                >
                  自動進位整理
                </button>
                <button
                  type="button"
                  :disabled="saving"
                  class="text-[11px] text-slate-500 hover:text-slate-800 dark:hover:text-slate-200 underline transition-colors"
                  @click="resetToCurrent"
                >
                  還原目前額度
                </button>
              </div>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <!-- TB 欄位 -->
              <div class="p-3 rounded-xl border border-slate-200 dark:border-slate-700/80 bg-white dark:bg-slate-950/60 space-y-2">
                <div class="flex items-center justify-between">
                  <label for="quota-input-tb" class="text-xs font-bold text-slate-700 dark:text-slate-200">TB</label>
                  <span class="text-[10px] text-slate-400">1 TB = 1024 GB</span>
                </div>
                <div class="flex items-center gap-1.5">
                  <button
                    type="button"
                    :disabled="saving || form.tb <= 0"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="減少 1 TB"
                    @click="stepUnit('tb', -1)"
                  >
                    <Minus class="w-3.5 h-3.5" />
                  </button>
                  <input
                    id="quota-input-tb"
                    v-model.number="form.tb"
                    type="number"
                    inputmode="numeric"
                    min="0"
                    :max="MAX_QUOTA_TB"
                    step="1"
                    :disabled="saving"
                    class="w-full min-w-0 h-8 px-2 text-center text-sm font-semibold rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40"
                    @blur="sanitizeField('tb')"
                  />
                  <button
                    type="button"
                    :disabled="saving || form.tb >= MAX_QUOTA_TB"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="增加 1 TB"
                    @click="stepUnit('tb', 1)"
                  >
                    <Plus class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>

              <!-- GB 欄位 -->
              <div class="p-3 rounded-xl border border-slate-200 dark:border-slate-700/80 bg-white dark:bg-slate-950/60 space-y-2">
                <div class="flex items-center justify-between">
                  <label for="quota-input-gb" class="text-xs font-bold text-slate-700 dark:text-slate-200">GB</label>
                  <span class="text-[10px] text-slate-400">1 GB = 1024 MB</span>
                </div>
                <div class="flex items-center gap-1.5">
                  <button
                    type="button"
                    :disabled="saving || form.gb <= 0"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="減少 1 GB"
                    @click="stepUnit('gb', -1)"
                  >
                    <Minus class="w-3.5 h-3.5" />
                  </button>
                  <input
                    id="quota-input-gb"
                    ref="gbInputRef"
                    v-model.number="form.gb"
                    type="number"
                    inputmode="numeric"
                    min="0"
                    step="1"
                    :disabled="saving"
                    class="w-full min-w-0 h-8 px-2 text-center text-sm font-semibold rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40"
                    @blur="sanitizeField('gb')"
                  />
                  <button
                    type="button"
                    :disabled="saving"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="增加 1 GB"
                    @click="stepUnit('gb', 1)"
                  >
                    <Plus class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>

              <!-- MB 欄位 -->
              <div class="p-3 rounded-xl border border-slate-200 dark:border-slate-700/80 bg-white dark:bg-slate-950/60 space-y-2">
                <div class="flex items-center justify-between">
                  <label for="quota-input-mb" class="text-xs font-bold text-slate-700 dark:text-slate-200">MB</label>
                  <span class="text-[10px] text-slate-400">精細微調</span>
                </div>
                <div class="flex items-center gap-1.5">
                  <button
                    type="button"
                    :disabled="saving || form.mb <= 0"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="減少 64 MB"
                    title="減少 64 MB"
                    @click="stepUnit('mb', -MB_STEP_INCREMENT)"
                  >
                    <Minus class="w-3.5 h-3.5" />
                  </button>
                  <input
                    id="quota-input-mb"
                    v-model.number="form.mb"
                    type="number"
                    inputmode="numeric"
                    min="0"
                    step="1"
                    :disabled="saving"
                    class="w-full min-w-0 h-8 px-2 text-center text-sm font-semibold rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-900 dark:text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500/40"
                    @blur="sanitizeField('mb')"
                  />
                  <button
                    type="button"
                    :disabled="saving"
                    class="w-7 h-8 shrink-0 rounded-lg border border-slate-300 dark:border-slate-700 flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 transition-colors"
                    aria-label="增加 64 MB"
                    title="增加 64 MB"
                    @click="stepUnit('mb', MB_STEP_INCREMENT)"
                  >
                    <Plus class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </div>

          <!-- 常用容量快速套用 -->
          <div class="space-y-2">
            <div class="text-xs font-semibold text-slate-700 dark:text-slate-200">快速套用常用額度</div>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="preset in presets"
                :key="preset.label"
                type="button"
                :disabled="saving"
                class="px-2.5 py-1 text-xs rounded-lg border transition-colors disabled:opacity-50"
                :class="
                  computedBytes === preset.bytes
                    ? 'border-blue-500 bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-300 font-semibold'
                    : 'border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:border-slate-300 dark:hover:border-slate-600 hover:bg-slate-50 dark:hover:bg-slate-800'
                "
                @click="applyPreset(preset.bytes)"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>

          <!-- 驗證錯誤 / 伺服器錯誤提示 -->
          <div
            v-if="displayError"
            role="alert"
            class="px-3.5 py-2.5 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs text-rose-600 dark:text-rose-300 flex items-start gap-2"
          >
            <AlertCircle class="w-4 h-4 shrink-0 mt-0.5" />
            <span>{{ displayError }}</span>
          </div>

          <!-- 低於已使用空間的友善警示 -->
          <div
            v-else-if="validation.warning"
            class="px-3.5 py-2.5 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-xs text-amber-700 dark:text-amber-300 flex items-start gap-2"
          >
            <AlertTriangle class="w-4 h-4 shrink-0 mt-0.5" />
            <span>{{ validation.warning }}</span>
          </div>
        </div>

        <!-- 底部操作列 -->
        <div class="px-5 sm:px-6 py-3.5 border-t border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-800/40 flex items-center justify-end gap-2">
          <button
            type="button"
            :disabled="saving"
            class="px-4 py-2 text-xs font-medium rounded-xl border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50 transition-colors"
            @click="handleClose"
          >
            取消
          </button>
          <button
            type="submit"
            :disabled="saving || !validation.valid"
            class="px-4 py-2 text-xs font-medium rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white shadow-sm transition-colors"
          >
            {{ saving ? '儲存中...' : '確認修改額度' }}
          </button>
        </div>
      </form>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { AlertCircle, AlertTriangle, HardDrive, Minus, Plus, X } from 'lucide-vue-next'
import UsageBar from '@/components/UsageBar.vue'
import { formatBytes, type Drive } from '@/api/client'
import {
  DEFAULT_QUOTA_PRESETS,
  MAX_QUOTA_TB,
  combineQuotaToBytes,
  formatQuotaDetail,
  needsNormalization,
  normalizeQuotaBreakdown,
  sanitizeUnitValue,
  splitBytesToQuota,
  validateQuotaBytes,
  type QuotaBreakdown,
  type QuotaPreset,
} from '@/utils/quotaUnits'

// MB 快捷加減步長（64 MB，方便以常見 64/128/256/512 MB 微調）
const MB_STEP_INCREMENT = 64

const props = withDefaults(
  defineProps<{
    drive: Drive | null
    saving?: boolean
    errorMessage?: string
    presets?: readonly QuotaPreset[]
  }>(),
  {
    saving: false,
    errorMessage: '',
    presets: () => DEFAULT_QUOTA_PRESETS,
  },
)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'submit', quotaBytes: number): void
}>()

const gbInputRef = ref<HTMLInputElement | null>(null)

const form = reactive<QuotaBreakdown>({
  tb: 0,
  gb: 0,
  mb: 0,
})

const computedBytes = computed(() => combineQuotaToBytes(form))
const detailedSummary = computed(() => formatQuotaDetail(form))
const canNormalize = computed(() => needsNormalization(form))

const validation = computed(() =>
  validateQuotaBytes(computedBytes.value, {
    usedBytes: props.drive?.used_bytes ?? 0,
  }),
)

const displayError = computed(() => {
  if (!validation.value.valid && validation.value.error) {
    return validation.value.error
  }
  return props.errorMessage
})

function syncFromBytes(bytes: number) {
  const parts = splitBytesToQuota(bytes)
  form.tb = parts.tb
  form.gb = parts.gb
  form.mb = parts.mb
}

// 開啟或切換硬碟時自動拆解目前額度到 TB / GB / MB 欄位
watch(
  () => props.drive,
  async (targetDrive) => {
    if (!targetDrive) return
    syncFromBytes(targetDrive.quota_bytes)
    await nextTick()
    gbInputRef.value?.focus()
    gbInputRef.value?.select()
  },
  { immediate: true },
)

function sanitizeField(unit: keyof QuotaBreakdown) {
  form[unit] = sanitizeUnitValue(Number(form[unit]))
}

function stepUnit(unit: keyof QuotaBreakdown, delta: number) {
  const nextValue = Math.max(0, sanitizeUnitValue(Number(form[unit])) + delta)
  form[unit] = unit === 'tb' ? Math.min(MAX_QUOTA_TB, nextValue) : nextValue
}

function applyNormalize() {
  const normalized = normalizeQuotaBreakdown(form)
  form.tb = normalized.tb
  form.gb = normalized.gb
  form.mb = normalized.mb
}

function applyPreset(bytes: number) {
  syncFromBytes(bytes)
}

function resetToCurrent() {
  if (!props.drive) return
  syncFromBytes(props.drive.quota_bytes)
}

function handleClose() {
  if (props.saving) return
  emit('close')
}

function handleSubmit() {
  if (props.saving || !validation.value.valid) return
  emit('submit', computedBytes.value)
}

// 以捕獲階段監聽 Escape，確保只關閉最上層的額度調配彈窗，不連帶關閉外層硬碟列表彈窗
function handleKeydown(event: KeyboardEvent) {
  if (!props.drive) return
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopImmediatePropagation()
    handleClose()
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown, true)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown, true)
})
</script>
