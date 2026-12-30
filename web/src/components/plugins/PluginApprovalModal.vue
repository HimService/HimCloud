<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ShieldAlert, ShieldCheck, X } from 'lucide-vue-next'
import type { PluginView } from '@/api/plugins'

const props = defineProps<{
  plugin: PluginView | null
  submitting: boolean
}>()

const emit = defineEmits<{
  close: []
  confirm: [approvedCapabilities: string[]]
}>()

const accepted = ref(false)

watch(
  () => props.plugin?.id,
  () => {
    accepted.value = false
  },
)

const pendingSet = computed(() => new Set((props.plugin?.pending_capabilities || []).map((c) => c.id)))

function riskBadgeClass(risk: string) {
  if (risk === 'high') return 'bg-rose-100 text-rose-700 border-rose-200'
  if (risk === 'medium') return 'bg-amber-100 text-amber-700 border-amber-200'
  return 'bg-emerald-100 text-emerald-700 border-emerald-200'
}

function riskLabel(risk: string) {
  if (risk === 'high') return '高風險'
  if (risk === 'medium') return '中風險'
  return '低風險'
}

function handleConfirm() {
  if (!props.plugin || !accepted.value || props.submitting) return
  const allCapIDs = (props.plugin.capabilities || []).map((c) => c.id)
  emit('confirm', allCapIDs)
}
</script>

<template>
  <div
    v-if="plugin"
    class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div class="w-full max-w-xl rounded-2xl bg-white shadow-2xl border border-slate-200 overflow-hidden">
      <div class="flex items-center justify-between border-b border-slate-200 px-6 py-4">
        <div class="flex items-center gap-2.5">
          <ShieldAlert class="size-5 text-amber-600" />
          <div>
            <h3 class="font-semibold text-slate-900">啟用前權限審閱</h3>
            <p class="text-xs text-slate-500">{{ plugin.name }} ({{ plugin.id }} · v{{ plugin.version }})</p>
          </div>
        </div>
        <button
          type="button"
          class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
          @click="emit('close')"
        >
          <X class="size-4" />
        </button>
      </div>

      <div class="max-h-[65vh] overflow-y-auto px-6 py-5 space-y-4">
        <p class="text-sm text-slate-600">
          此插件將以獨立子行程執行，並僅能存取以下經您明確核准的能力。請確認您信任此插件來源後再啟用。
        </p>

        <div v-if="plugin.capabilities.length === 0" class="rounded-xl border border-emerald-200 bg-emerald-50 p-4 text-sm text-emerald-800 flex items-center gap-2">
          <ShieldCheck class="size-4 shrink-0" />
          此插件未請求任何特殊 Host 權限（僅使用基礎日誌與生命週期介面）。
        </div>

        <div v-else class="space-y-2.5">
          <div
            v-for="cap in plugin.capabilities"
            :key="cap.id"
            class="rounded-xl border border-slate-200 bg-slate-50/70 p-3.5"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="font-medium text-sm text-slate-900">
                {{ cap.label }}
                <span
                  v-if="pendingSet.has(cap.id)"
                  class="ml-1.5 inline-flex items-center rounded-full bg-blue-100 px-2 py-0.5 text-[11px] font-medium text-blue-700"
                >
                  待核准
                </span>
              </div>
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium"
                :class="riskBadgeClass(cap.risk)"
              >
                {{ riskLabel(cap.risk) }}
              </span>
            </div>
            <p class="mt-1 text-xs text-slate-600">{{ cap.description }}</p>
            <code class="mt-1.5 inline-block text-[11px] text-slate-400">{{ cap.id }}</code>
          </div>
        </div>

        <label class="flex items-start gap-2.5 rounded-xl border border-slate-200 bg-white p-3.5 cursor-pointer select-none">
          <input
            v-model="accepted"
            type="checkbox"
            class="mt-0.5 size-4 rounded border-slate-300 text-blue-600 focus:ring-blue-500"
          />
          <span class="text-sm text-slate-700">
            我已仔細審閱上述權限清單，確認此插件來源可信，並同意啟用。
          </span>
        </label>
      </div>

      <div class="flex items-center justify-end gap-2.5 border-t border-slate-200 bg-slate-50 px-6 py-4">
        <button
          type="button"
          class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          @click="emit('close')"
        >
          取消
        </button>
        <button
          type="button"
          :disabled="!accepted || submitting"
          class="rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
          @click="handleConfirm"
        >
          {{ submitting ? '啟用中…' : '確認核准並啟用' }}
        </button>
      </div>
    </div>
  </div>
</template>
