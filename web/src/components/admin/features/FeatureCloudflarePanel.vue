<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">Cloudflare 免費隧道防護與專屬診斷</h2>
        <p class="text-xs text-slate-500 mt-0.5">
          管理真實 IP（CF-Connecting-IP）受信任代理、Turnstile 人機驗證，並即時檢測 100 MiB／防快取／隧道合規狀態
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <RouterLink
          to="/docs/cloudflare"
          class="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-slate-800 text-sm font-medium transition-colors"
        >
          <BookOpen class="size-4 text-blue-600 dark:text-blue-400" />
          <span>設定說明（Docs）</span>
        </RouterLink>
        <button
          type="button"
          :disabled="runningCFDiag || saving"
          class="px-4 py-2 rounded-lg border text-sm font-medium disabled:opacity-50 transition-colors"
          :class="
            isDirty
              ? 'border-amber-500 text-amber-700 dark:text-amber-300 bg-amber-50/70 dark:bg-amber-950/30 hover:bg-amber-100/70 dark:hover:bg-amber-950/50'
              : 'border-blue-600 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-950/40'
          "
          @click="runCloudflareDiagnostics()"
        >
          {{
            runningCFDiag
              ? '診斷中...'
              : isDirty
                ? '預覽診斷（未儲存草稿）'
                : '執行 CF 隧道診斷'
          }}
        </button>
      </div>
    </div>

    <!-- 真實 IP 受信任代理設定 -->
    <div class="space-y-3 pt-2 border-t border-slate-100 dark:border-slate-800">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-sm font-semibold">真實 IP 信任代理（防止限流誤封與 IP 偽造）</h3>
        <RouterLink
          to="/docs/cloudflare#trusted-proxy"
          class="text-xs text-blue-600 dark:text-blue-400 hover:underline"
        >
          不確定怎麼填？查看範例 →
        </RouterLink>
      </div>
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
          額外受信任代理 IP / CIDR（逗號或空白分隔，例如 Docker Bridge 網段 172.17.0.0/16 或單機 192.168.0.61/32）
        </label>
        <input
          v-model="extraProxiesText"
          type="text"
          placeholder="例如：172.17.0.0/16, 192.168.0.61/32"
          class="w-full px-3 py-2 text-sm rounded-lg border bg-transparent font-mono transition-colors"
          :class="
            invalidProxyEntries.length > 0
              ? 'border-rose-500 focus:outline-none focus:ring-2 focus:ring-rose-500/30'
              : 'border-slate-300 dark:border-slate-700'
          "
          @input="syncExtraProxies"
        />
        <p v-if="invalidProxyEntries.length > 0" class="text-xs text-rose-600 dark:text-rose-400 mt-1">
          偵測到無效的 IP / CIDR 格式：<code class="font-mono font-semibold">{{ invalidProxyEntries.join(', ') }}</code>。
          多筆位址請使用逗號或空白分隔（不可用斜線合併，例如本機迴路請改勾選上方選項）。
        </p>
      </div>
    </div>

    <!-- Cloudflare Turnstile 人機驗證 -->
    <div class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div class="flex items-center gap-2">
            <h3 class="text-sm font-semibold">Cloudflare Turnstile 人機驗證</h3>
            <RouterLink
              to="/docs/cloudflare#turnstile"
              class="text-xs text-blue-600 dark:text-blue-400 hover:underline"
            >
              申請與勾選指南 →
            </RouterLink>
          </div>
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
      <!-- 未儲存預覽測試提示橫幅（Dry-Run） -->
      <div
        v-if="cfReport.is_draft_preview || isDirty"
        class="p-3.5 rounded-xl border border-amber-300 dark:border-amber-700/70 bg-amber-50/90 dark:bg-amber-950/40 flex flex-wrap items-center justify-between gap-3"
      >
        <div class="space-y-0.5 text-xs text-amber-900 dark:text-amber-200">
          <p class="font-semibold text-sm flex items-center gap-1.5">
            <AlertTriangle class="size-4 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>
              {{
                cfReport.is_draft_preview
                  ? '目前為「未儲存預覽測試結果」，尚未套用至正式環境'
                  : '您已修改表單內容，下方報告為先前已儲存設定的診斷結果'
              }}
            </span>
          </p>
          <p class="text-amber-800/90 dark:text-amber-300/90">
            {{
              cfReport.is_draft_preview
                ? '系統已在記憶體中模擬套用您的草稿設定進行驗證，不影響線上服務。確認檢查結果無誤後，請立即儲存套用。'
                : '點擊「預覽診斷（未儲存草稿）」可先模擬新設定效果，或直接儲存套用。'
            }}
          </p>
        </div>
        <button
          v-if="props.saveHandler"
          type="button"
          :disabled="saving || runningCFDiag || invalidProxyEntries.length > 0"
          class="px-4 py-2 rounded-lg bg-amber-600 hover:bg-amber-700 disabled:opacity-50 text-white text-xs font-semibold shrink-0 shadow-sm transition-colors"
          @click="handleApplyAndSave"
        >
          {{ saving ? '儲存套用中...' : '立即儲存並套用' }}
        </button>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div class="flex flex-wrap items-center gap-3 text-slate-600 dark:text-slate-300">
          <span>來源連線：<strong class="font-mono">{{ cfReport.request.remote_ip }}</strong></span>
          <span>
            解析真實 IP：<strong class="font-mono text-blue-600 dark:text-blue-400">{{ cfReport.request.resolved_ip }}</strong>
            （{{ cfReport.request.source_header }}）
          </span>
          <span v-if="cfReport.request.cf_ray">CF-Ray：<strong class="font-mono">{{ cfReport.request.cf_ray }}</strong></span>
        </div>
        <div class="flex items-center gap-2">
          <span
            v-if="cfReport.is_draft_preview"
            class="px-2 py-0.5 rounded-full font-semibold bg-amber-100 text-amber-800 dark:bg-amber-950/70 dark:text-amber-300"
          >
            預覽模式
          </span>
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
      </div>

      <div class="space-y-2">
        <div
          v-for="chk in cfReport.checks"
          :key="chk.id"
          class="p-3 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40 space-y-1.5"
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

          <!-- 異常項一鍵修復按鈕（套用至草稿並即時執行 Dry-Run 預覽驗證） -->
          <div v-if="chk.action_hint" class="pt-1">
            <button
              type="button"
              :disabled="runningCFDiag || saving"
              class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-xs font-semibold shadow-sm transition-colors"
              @click="applyQuickFix(chk.action_hint)"
            >
              <Wrench class="size-3.5" />
              <span>{{ chk.action_hint.label }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { AlertTriangle, BookOpen, Wrench } from 'lucide-vue-next'
import { apiRequest } from '@/api/client'
import type {
  CloudflareDiagnosticActionHint,
  CloudflareDiagnosticReport,
  FeatureSettings,
} from '@/types/adminFeatures'
import { formatDelimitedList, parseDelimitedList } from '@/utils/adminFeatures'
import { findInvalidProxyEntries, mergeTrustedProxyEntry } from '@/utils/cloudflareProxy'

const model = defineModel<FeatureSettings>({ required: true })

const props = defineProps<{
  isDirty?: boolean
  saving?: boolean
  saveHandler?: () => Promise<boolean>
}>()

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const extraProxiesText = ref('')
const cfReport = ref<CloudflareDiagnosticReport | null>(null)
const runningCFDiag = ref(false)

const invalidProxyEntries = computed(() =>
  findInvalidProxyEntries(model.value.cloudflare.extra_trusted_proxies || []),
)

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

/**
 * 執行 Cloudflare 隧道診斷：
 * - 當表單有未儲存變更（或強制 previewMode）時，透過 POST 送出草稿做 Dry-Run 模擬預覽（不寫入資料庫）
 * - 當表單無未儲存變更時，透過 GET 直接檢查目前線上生效的設定
 */
async function runCloudflareDiagnostics(forceDraftPreview?: boolean) {
  const useDraftPreview = forceDraftPreview ?? props.isDirty

  if (useDraftPreview && invalidProxyEntries.value.length > 0) {
    emit(
      'error',
      `額外受信任代理包含無效格式（${invalidProxyEntries.value.join(', ')}），請修正後再執行預覽診斷`,
    )
    return
  }

  runningCFDiag.value = true
  try {
    const res = useDraftPreview
      ? await apiRequest<{ report: CloudflareDiagnosticReport }>('/api/v1/admin/diagnostics/cloudflare', {
          method: 'POST',
          body: JSON.stringify({ cloudflare: model.value.cloudflare }),
        })
      : await apiRequest<{ report: CloudflareDiagnosticReport }>('/api/v1/admin/diagnostics/cloudflare')

    cfReport.value = res.report
    emit(
      'notice',
      res.report.is_draft_preview
        ? '已完成「草稿預覽診斷」（尚未寫入正式設定，確認通過後請按立即儲存）'
        : 'Cloudflare 隧道診斷已完成',
    )
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '執行 Cloudflare 隧道診斷失敗')
  } finally {
    runningCFDiag.value = false
  }
}

/**
 * 套用異常卡片的一鍵修復建議至表單草稿，並立刻進行一次 Dry-Run 預覽診斷驗證效果。
 */
async function applyQuickFix(hint: CloudflareDiagnosticActionHint) {
  const currentList = model.value.cloudflare.extra_trusted_proxies || []
  let removedInvalid: string[] = []

  if (hint.type === 'trust_local_loopback') {
    model.value.cloudflare.trust_local_cloudflared = true
    const cleaned = mergeTrustedProxyEntry(currentList, '')
    removedInvalid = cleaned.removedInvalid
    if (removedInvalid.length > 0) {
      model.value.cloudflare.extra_trusted_proxies = cleaned.nextEntries
      extraProxiesText.value = formatDelimitedList(cleaned.nextEntries)
    }
  } else if (hint.type === 'add_trusted_proxy' && hint.value) {
    const merged = mergeTrustedProxyEntry(currentList, hint.value)
    removedInvalid = merged.removedInvalid
    model.value.cloudflare.extra_trusted_proxies = merged.nextEntries
    extraProxiesText.value = formatDelimitedList(merged.nextEntries)
  }

  await runCloudflareDiagnostics(true)

  if (removedInvalid.length > 0 && cfReport.value?.summary !== 'action_required') {
    emit(
      'notice',
      `已套用一鍵修復並自動移除無效項目（${removedInvalid.join(', ')}）；目前為預覽結果，請點擊「立即儲存並套用」正式生效`,
    )
  }
}

/**
 * 從預覽橫幅一鍵正式儲存設定，並在儲存成功後自動重跑正式環境診斷。
 */
async function handleApplyAndSave() {
  if (!props.saveHandler) return
  if (invalidProxyEntries.value.length > 0) {
    emit('error', `額外受信任代理包含無效格式（${invalidProxyEntries.value.join(', ')}），請先修正`)
    return
  }
  const saved = await props.saveHandler()
  if (saved) {
    await runCloudflareDiagnostics(false)
    emit('notice', 'Cloudflare 設定已正式儲存套用，並已完成線上環境複測')
  }
}
</script>
