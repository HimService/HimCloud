<template>
  <div class="min-h-screen bg-slate-50 dark:bg-slate-950 text-slate-900 dark:text-slate-100">
    <!-- 頂部導覽列 -->
    <header class="sticky top-0 z-30 border-b border-slate-200 dark:border-slate-800 bg-white/90 dark:bg-slate-900/90 backdrop-blur">
      <div class="max-w-6xl mx-auto px-4 sm:px-6 h-16 flex items-center justify-between gap-4">
        <div class="flex items-center gap-3 min-w-0">
          <div class="size-9 rounded-xl bg-blue-600 text-white flex items-center justify-center shrink-0">
            <Terminal class="size-5" />
          </div>
          <div class="min-w-0">
            <div class="font-bold text-sm sm:text-base truncate">
              {{ brand.name }} Developer Docs
            </div>
            <div class="text-xs text-slate-500 truncate">Application API v1 開發者文件中心</div>
          </div>
        </div>

        <div class="flex items-center gap-2 shrink-0">
          <span
            v-if="statusLoaded"
            class="hidden sm:inline-flex px-2.5 py-1 rounded-full text-xs font-semibold"
            :class="
              apiEnabled
                ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/70 dark:text-emerald-300'
                : 'bg-amber-100 text-amber-800 dark:bg-amber-950/70 dark:text-amber-300'
            "
          >
            {{ apiEnabled ? 'API 模式已啟用' : 'API 模式未啟用' }}
          </span>
          <RouterLink
            v-if="auth.isAdmin"
            to="/admin/application-api"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-blue-600 text-white hover:bg-blue-700 text-xs font-medium"
          >
            <KeyRound class="size-3.5" />
            <span>管理金鑰與開關</span>
          </RouterLink>
          <RouterLink
            v-if="auth.isAuthenticated"
            to="/docs/api"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
          >
            <span>用戶 API 文件</span>
          </RouterLink>
          <RouterLink
            v-else
            to="/login"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-xs font-medium"
          >
            <span>管理員登入</span>
          </RouterLink>
        </div>
      </div>
    </header>

    <!-- 尚未開放公開文件且非管理員時的鎖定畫面 -->
    <main v-if="statusLoaded && !canViewDocs" class="max-w-xl mx-auto px-4 py-20 text-center space-y-4">
      <div class="mx-auto size-14 rounded-2xl bg-slate-200 dark:bg-slate-800 flex items-center justify-center text-slate-600 dark:text-slate-300">
        <Lock class="size-7" />
      </div>
      <h1 class="text-xl font-bold">開發者文件目前僅限管理員檢視</h1>
      <p class="text-sm text-slate-500">
        此站台尚未開啟「公開網頁版開發者文件」。若您是系統管理員，請登入後前往「管理後台 → 開發者 API」開啟公開文件或直接檢視。
      </p>
      <div class="flex justify-center gap-3 pt-2">
        <RouterLink
          to="/login"
          class="px-4 py-2 rounded-xl bg-blue-600 text-white hover:bg-blue-700 text-sm font-medium"
        >
          前往登入
        </RouterLink>
        <RouterLink
          to="/"
          class="px-4 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-sm font-medium"
        >
          返回首頁
        </RouterLink>
      </div>
    </main>

    <!-- 正式文件內容 -->
    <main v-else class="max-w-6xl mx-auto px-4 sm:px-6 py-8 space-y-6">
      <!-- API 模式關閉提醒橫幅 -->
      <div
        v-if="statusLoaded && !apiEnabled"
        class="p-4 rounded-2xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 flex flex-wrap items-center justify-between gap-3 text-sm text-amber-900 dark:text-amber-200"
      >
        <div>
          <strong>提示：Application API 模式目前為關閉狀態。</strong>
          外部呼叫 <code>/api/application/v1/*</code> 將回傳 <code>503 Service Unavailable</code>。
        </div>
        <RouterLink
          v-if="auth.isAdmin"
          to="/admin/application-api"
          class="px-3 py-1.5 rounded-lg bg-amber-600 text-white hover:bg-amber-700 text-xs font-medium shrink-0"
        >
          前往後台開啟
        </RouterLink>
      </div>

      <!-- 互動式範例參數與線上連線測試列 -->
      <section class="p-5 rounded-2xl bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200 dark:border-blue-900/60 space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 text-sm font-semibold text-blue-900 dark:text-blue-200">
            <SlidersHorizontal class="size-4" />
            <span>互動範例參數與線上金鑰檢測</span>
          </div>
          <span class="text-xs text-blue-700/80 dark:text-blue-300/80">
            金鑰僅暫存於記憶體，不會寫入 localStorage 或 Cookie
          </span>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-12 gap-3 items-end">
          <label class="block md:col-span-5 space-y-1">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">伺服器位址（Origin）</span>
            <input
              v-model="originInput"
              type="text"
              placeholder="http://127.0.0.1:8080"
              class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
            />
          </label>

          <label class="block md:col-span-5 space-y-1">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">測試用 Application API Key（mca_...）</span>
            <input
              v-model="apiKeyInput"
              type="password"
              autocomplete="off"
              placeholder="mca_your_application_api_key_here"
              class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
            />
          </label>

          <div class="md:col-span-2">
            <button
              type="button"
              :disabled="testing || !apiKeyInput.trim()"
              class="w-full inline-flex items-center justify-center gap-1.5 px-3 py-2 rounded-lg bg-blue-600 text-white hover:bg-blue-700 text-xs font-medium disabled:opacity-50"
              @click="runLiveMetaTest"
            >
              <Play class="size-3.5" />
              <span>{{ testing ? '測試中...' : '測試連線' }}</span>
            </button>
          </div>
        </div>

        <div
          v-if="testResult"
          class="p-3.5 rounded-xl border text-xs font-mono overflow-x-auto"
          :class="
            testResult.ok
              ? 'bg-emerald-50 dark:bg-emerald-950/40 border-emerald-200 dark:border-emerald-900 text-emerald-900 dark:text-emerald-200'
              : 'bg-rose-50 dark:bg-rose-950/40 border-rose-200 dark:border-rose-900 text-rose-900 dark:text-rose-200'
          "
        >
          <div class="font-sans font-semibold mb-1.5">
            HTTP {{ testResult.status }} — {{ testResult.ok ? '金鑰驗證通過' : '連線失敗' }}
          </div>
          <pre class="whitespace-pre-wrap break-all">{{ JSON.stringify(testResult.body, null, 2) }}</pre>
        </div>
      </section>

      <!-- 雙欄版面：左側目錄 + 右側正文 -->
      <div class="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
        <aside class="lg:col-span-3 lg:sticky lg:top-20 self-start">
          <nav
            class="p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1 lg:max-h-[calc(100vh-6rem)] lg:overflow-y-auto"
            aria-label="開發者文件目錄"
          >
            <div class="px-3 py-1.5 text-xs font-semibold text-slate-400 uppercase tracking-wider">
              目錄導覽
            </div>
            <a
              v-for="section in APPLICATION_API_DOC_SECTIONS"
              :key="section.id"
              :href="`#${section.id}`"
              class="block px-3 py-2 rounded-lg text-sm transition-colors"
              :class="
                activeSection === section.id
                  ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300 font-medium'
                  : 'text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
              "
              @click.prevent="scrollToSection(section.id)"
            >
              <div>{{ section.title }}</div>
              <div class="text-xs text-slate-400 truncate mt-0.5">{{ section.subtitle }}</div>
            </a>
          </nav>
        </aside>

        <div class="lg:col-span-9 space-y-10">
          <!-- 1. 快速開始與認證 -->
          <section id="quickstart" class="scroll-mt-20 space-y-4">
            <div>
              <h2 class="text-xl font-bold flex items-center gap-2">
                <KeyRound class="size-5 text-blue-600" />
                <span>1. 快速開始與認證</span>
              </h2>
              <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
                Application API 使用由管理員於後台簽發的 <code>mca_</code> 應用程式金鑰進行 Bearer Token 驗證，無需 Session Cookie 或 CSRF Token，且所有路徑皆統一掛載於 <code>/api/application/v1</code>。
              </p>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                <div class="text-xs font-semibold text-blue-600">認證標頭</div>
                <div class="text-sm font-medium mt-1">Bearer Token</div>
                <code class="block text-xs text-slate-500 mt-1.5 break-all">Authorization: Bearer mca_...</code>
              </div>
              <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                <div class="text-xs font-semibold text-emerald-600">安全防護</div>
                <div class="text-sm font-medium mt-1">細粒度 Scope + IP 白名單</div>
                <div class="text-xs text-slate-500 mt-1.5">支援單一 IP 與 CIDR 網段限制</div>
              </div>
              <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
                <div class="text-xs font-semibold text-amber-600">限流標頭</div>
                <div class="text-sm font-medium mt-1">X-RateLimit-*</div>
                <div class="text-xs text-slate-500 mt-1.5">超限回傳 429 與 Retry-After</div>
              </div>
            </div>

            <div class="space-y-2">
              <div class="text-sm font-semibold">快速測試金鑰連線（GET /api/application/v1/meta）</div>
              <CodeSnippetBlock :tabs="quickStartTabs" />
            </div>
          </section>

          <!-- 2. Scopes 權限對照表 -->
          <section id="scopes" class="scroll-mt-20 space-y-4">
            <div>
              <h2 class="text-xl font-bold">2. 權限範圍（Scopes）對照表</h2>
              <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
                為遵循最小權限原則，應用程式金鑰必須明確勾選對應權限；空權限清單無法存取任何資源。
              </p>
            </div>
            <div class="overflow-x-auto rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
              <table class="w-full text-left text-xs">
                <thead class="bg-slate-50 dark:bg-slate-800/70 text-slate-500">
                  <tr>
                    <th class="px-4 py-3 font-semibold">Scope</th>
                    <th class="px-4 py-3 font-semibold">分類</th>
                    <th class="px-4 py-3 font-semibold">用途說明</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
                  <tr v-for="opt in APPLICATION_SCOPE_OPTIONS" :key="opt.scope">
                    <td class="px-4 py-2.5 font-mono text-blue-600 dark:text-blue-400">{{ opt.scope }}</td>
                    <td class="px-4 py-2.5 font-medium">{{ opt.group }}</td>
                    <td class="px-4 py-2.5 text-slate-600 dark:text-slate-300">{{ opt.description }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <!-- 3. 系統驗證與總覽 -->
          <section id="overview" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">3. 系統驗證與總覽</h2>
            <EndpointCard v-for="ep in overviewEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 4. 使用者管理 -->
          <section id="users" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">4. 使用者管理</h2>
            <EndpointCard v-for="ep in userEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 5. 硬碟與空間分配 -->
          <section id="drives" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">5. 硬碟與空間分配</h2>
            <EndpointCard v-for="ep in driveEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 6. 儲存方案管理 -->
          <section id="plans" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">6. 儲存方案管理</h2>
            <EndpointCard v-for="ep in planEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 7. 節點與監控 -->
          <section id="nodes" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">7. 節點與監控</h2>
            <EndpointCard v-for="ep in nodeEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 8. 兌換碼、邀請碼與稽核 -->
          <section id="codes" class="scroll-mt-20 space-y-4">
            <h2 class="text-xl font-bold">8. 兌換碼、邀請碼與稽核</h2>
            <EndpointCard v-for="ep in codeEndpoints" :key="ep.id" :endpoint="ep" />
          </section>

          <!-- 9. 錯誤碼與 FAQ -->
          <section id="errors-faq" class="scroll-mt-20 space-y-6">
            <h2 class="text-xl font-bold">9. 錯誤碼與整合 FAQ</h2>

            <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
              <div
                v-for="item in APPLICATION_API_ERRORS"
                :key="item.status"
                class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5"
              >
                <div class="flex items-center gap-2">
                  <span class="px-2 py-0.5 rounded bg-rose-100 dark:bg-rose-950/70 text-rose-700 dark:text-rose-300 font-mono text-xs font-bold">
                    {{ item.status }}
                  </span>
                  <span class="font-semibold text-sm">{{ item.title }}</span>
                </div>
                <p class="text-xs text-slate-600 dark:text-slate-400"><strong>原因：</strong>{{ item.cause }}</p>
                <p class="text-xs text-slate-600 dark:text-slate-400"><strong>排除：</strong>{{ item.solution }}</p>
              </div>
            </div>

            <div class="space-y-3">
              <div
                v-for="faq in APPLICATION_API_FAQ"
                :key="faq.question"
                class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5"
              >
                <div class="font-semibold text-sm">{{ faq.question }}</div>
                <p class="text-xs text-slate-600 dark:text-slate-400 leading-relaxed">{{ faq.answer }}</p>
              </div>
            </div>
          </section>
        </div>
      </div>
    </main>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { KeyRound, Lock, Play, SlidersHorizontal, Terminal } from 'lucide-vue-next'
import { brand } from '@/branding'
import { useAuthStore } from '@/stores/auth'
import { useScrollSpy } from '@/composables/useScrollSpy'
import CodeSnippetBlock from '@/components/docs/CodeSnippetBlock.vue'
import EndpointCard from '@/components/docs/EndpointCard.vue'
import {
  APPLICATION_SCOPE_OPTIONS,
  testApplicationAPIKey,
  type ApplicationAPIMetaResponse,
} from '@/api/applicationApi'
import {
  APPLICATION_API_DOC_SECTIONS,
  APPLICATION_API_ERRORS,
  APPLICATION_API_FAQ,
  buildAppCodeEndpoints,
  buildAppDriveEndpoints,
  buildAppNodeEndpoints,
  buildAppOverviewEndpoints,
  buildAppPlanEndpoints,
  buildAppQuickStartSnippets,
  buildAppUserEndpoints,
} from '@/data/applicationApiDocs'

const auth = useAuthStore()

const statusLoaded = ref(false)
const apiEnabled = ref(false)
const publicDocsEnabled = ref(false)

const originInput = ref(typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8080')
const apiKeyInput = ref('')
const testing = ref(false)
const testResult = ref<{
  status: number
  ok: boolean
  body: ApplicationAPIMetaResponse | { error?: string }
} | null>(null)

const canViewDocs = computed(() => publicDocsEnabled.value || auth.isAdmin)

const { activeSection, scrollToSection } = useScrollSpy(
  APPLICATION_API_DOC_SECTIONS.map((s) => s.id),
)

const docsCtx = computed(() => ({
  origin: originInput.value,
  apiKey: apiKeyInput.value,
}))

const quickStartTabs = computed(() => buildAppQuickStartSnippets(docsCtx.value))
const overviewEndpoints = computed(() => buildAppOverviewEndpoints(docsCtx.value))
const userEndpoints = computed(() => buildAppUserEndpoints(docsCtx.value))
const driveEndpoints = computed(() => buildAppDriveEndpoints(docsCtx.value))
const planEndpoints = computed(() => buildAppPlanEndpoints(docsCtx.value))
const nodeEndpoints = computed(() => buildAppNodeEndpoints(docsCtx.value))
const codeEndpoints = computed(() => buildAppCodeEndpoints(docsCtx.value))

async function loadPublicStatus() {
  try {
    const resp = await fetch('/api/v1/public/features', { headers: { Accept: 'application/json' } })
    if (resp.ok) {
      const data = await resp.json()
      const f = data?.features ?? data ?? {}
      apiEnabled.value = Boolean(f.application_api_enabled)
      publicDocsEnabled.value = Boolean(f.application_api_public_docs)
    }
  } catch {
    // 忽略網路異常，維持安全保守預設
  } finally {
    statusLoaded.value = true
  }
}

async function runLiveMetaTest() {
  if (!apiKeyInput.value.trim()) return
  testing.value = true
  testResult.value = null
  try {
    testResult.value = await testApplicationAPIKey(originInput.value, apiKeyInput.value)
  } catch (err) {
    testResult.value = {
      status: 0,
      ok: false,
      body: { error: err instanceof Error ? err.message : '網路連線失敗' },
    }
  } finally {
    testing.value = false
  }
}

onMounted(loadPublicStatus)
</script>
