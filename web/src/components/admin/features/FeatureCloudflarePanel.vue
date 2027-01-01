<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">Cloudflare 免費隧道防護與專屬診斷</h2>
        <p class="text-xs text-slate-500 mt-0.5">
          管理真實 IP（CF-Connecting-IP）受信任代理、Turnstile 人機驗證，並即時檢測 100 MiB／防快取／隧道合規狀態
        </p>
      </div>
      <button
        type="button"
        :disabled="runningCFDiag"
        class="px-4 py-2 rounded-lg border border-blue-600 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-950/40 text-sm font-medium disabled:opacity-50"
        @click="runCloudflareDiagnostics"
      >
        {{ runningCFDiag ? '診斷中...' : '執行 CF 隧道診斷' }}
      </button>
    </div>

    <!-- 真實 IP 受信任代理設定 -->
    <div class="space-y-3 pt-2 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">真實 IP 信任代理（防止限流誤封與 IP 偽造）</h3>
      <div class="flex flex-wrap gap-6 text-sm">
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.trust_local_cloudflared" type="checkbox" class="size-4 accent-blue-600" />
          <span>信任本機 cloudflared 迴路（127.0.0.1 / ::1）</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.trust_cloudflare_cidrs" type="checkbox" class="size-4 accent-blue-600" />
          <span>信任 Cloudflare 官方邊緣 IPv4 / IPv6 網段</span>
        </label>
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">
          額外受信任代理 IP / CIDR（逗號或空白分隔，例如 Docker Bridge 網段 172.17.0.0/16）
        </label>
        <input
          v-model="extraProxiesText"
          type="text"
          placeholder="例如：172.17.0.0/16, 10.0.0.2"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono"
          @input="syncExtraProxies"
        />
      </div>
    </div>

    <!-- Cloudflare Turnstile 人機驗證 -->
    <div class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-sm font-semibold">Cloudflare Turnstile 人機驗證</h3>
          <p class="text-xs text-slate-500">免費防機器人驗證，保護公開登入、註冊、忘記密碼與分享密碼輸入頁</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="model.cloudflare.turnstile_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 Turnstile</span>
        </label>
      </div>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <div>
          <label class="block text-xs text-slate-500 mb-1">Site Key（公開金鑰）</label>
          <input
            v-model="model.cloudflare.turnstile_site_key"
            type="text"
            placeholder="0x4AAAAAAA..."
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">
            Secret Key {{ model.cloudflare.has_turnstile_secret ? '（已儲存，留空不變）' : '（伺服器端機密金鑰）' }}
          </label>
          <input
            v-model="model.cloudflare.turnstile_secret_key"
            type="password"
            placeholder="0x4AAAAAAA..."
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono"
          />
        </div>
      </div>
      <div class="flex flex-wrap gap-5 text-sm">
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.turnstile_protect_register" type="checkbox" class="size-4 accent-blue-600" />
          <span>保護自助註冊</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.turnstile_protect_forgot" type="checkbox" class="size-4 accent-blue-600" />
          <span>保護忘記密碼</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.turnstile_protect_share" type="checkbox" class="size-4 accent-blue-600" />
          <span>保護公開分享密碼頁</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.cloudflare.turnstile_protect_login" type="checkbox" class="size-4 accent-blue-600" />
          <span>保護帳密登入（進階）</span>
        </label>
      </div>
    </div>

    <!-- 即時診斷報告 -->
    <div v-if="cfReport" class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div class="flex flex-wrap items-center gap-3 text-slate-600 dark:text-slate-300">
          <span>來源連線：<strong class="font-mono">{{ cfReport.request.remote_ip }}</strong></span>
          <span>
            解析真實 IP：<strong class="font-mono text-blue-600 dark:text-blue-400">{{ cfReport.request.resolved_ip }}</strong>
            （{{ cfReport.request.source_header }}）
          </span>
          <span v-if="cfReport.request.cf_ray">CF-Ray：<strong class="font-mono">{{ cfReport.request.cf_ray }}</strong></span>
        </div>
        <span
          class="px-2.5 py-0.5 rounded-full font-semibold"
          :class="
            cfReport.summary === 'healthy'
              ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
              : cfReport.summary === 'action_required'
                ? 'bg-rose-100 text-rose-700 dark:bg-rose-950/60 dark:text-rose-300'
                : 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'
          "
        >
          {{ cfReport.summary === 'healthy' ? '狀態良好' : cfReport.summary === 'action_required' ? '需立即修正' : '建議調整' }}
        </span>
      </div>

      <div class="space-y-2">
        <div
          v-for="chk in cfReport.checks"
          :key="chk.id"
          class="p-3 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40 space-y-1"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="text-sm font-medium">{{ chk.title }}</span>
            <span
              class="text-xs px-2 py-0.5 rounded-full font-semibold shrink-0"
              :class="
                chk.status === 'pass'
                  ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
                  : chk.status === 'fail'
                    ? 'bg-rose-100 text-rose-700 dark:bg-rose-950/60 dark:text-rose-300'
                    : 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'
              "
            >
              {{ chk.status === 'pass' ? '通過' : chk.status === 'fail' ? '異常' : '注意' }}
            </span>
          </div>
          <p class="text-xs text-slate-600 dark:text-slate-300">{{ chk.detail }}</p>
          <p v-if="chk.recommendation" class="text-xs text-blue-600 dark:text-blue-400">建議：{{ chk.recommendation }}</p>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { apiRequest } from '@/api/client'
import type { CloudflareDiagnosticReport, FeatureSettings } from '@/types/adminFeatures'
import { formatDelimitedList, parseDelimitedList } from '@/utils/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const extraProxiesText = ref('')
const cfReport = ref<CloudflareDiagnosticReport | null>(null)
const runningCFDiag = ref(false)

watch(
  () => model.value.cloudflare.extra_trusted_proxies,
  (list) => {
    if (JSON.stringify(parseDelimitedList(extraProxiesText.value)) !== JSON.stringify(list || [])) {
      extraProxiesText.value = formatDelimitedList(list)
    }
  },
  { immediate: true, deep: true },
)

function syncExtraProxies() {
  model.value.cloudflare.extra_trusted_proxies = parseDelimitedList(extraProxiesText.value)
}

async function runCloudflareDiagnostics() {
  runningCFDiag.value = true
  try {
    const res = await apiRequest<{ report: CloudflareDiagnosticReport }>('/api/v1/admin/diagnostics/cloudflare')
    cfReport.value = res.report
    emit('notice', 'Cloudflare 隧道診斷已完成')
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '執行 Cloudflare 隧道診斷失敗')
  } finally {
    runningCFDiag.value = false
  }
}
</script>
