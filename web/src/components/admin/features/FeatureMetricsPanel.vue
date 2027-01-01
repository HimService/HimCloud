<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">Prometheus 監控端點（GET /metrics）</h2>
        <p class="text-xs text-slate-500 mt-0.5">輸出節點在線數、硬碟容量、HTTP 請求數、秒傳次數與 Go 執行期指標</p>
      </div>
      <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
        <input v-model="model.metrics.enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 /metrics</span>
      </label>
    </div>

    <div>
      <label class="block text-xs text-slate-500 mb-1">
        選用 Bearer Token 保護
        {{ model.metrics.has_token ? '（已設定，留空不變）' : '（留空代表無需認證，建議搭配防火牆或設定 Token）' }}
      </label>
      <input
        v-model="model.metrics.bearer_token"
        type="password"
        placeholder="輸入保護 /metrics 的 Bearer Token"
        class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
