<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <!-- 頁首與返回設定按鈕 -->
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <div class="flex items-center gap-2 text-xs text-slate-500 mb-1">
          <RouterLink to="/settings" class="hover:text-blue-600 transition-colors">安全性設定</RouterLink>
          <span>/</span>
          <span>API 使用文件</span>
        </div>
        <h1 class="text-2xl font-bold flex items-center gap-2.5">
          <BookOpen class="w-6 h-6 text-blue-600" />
          <span>MyCloud API 使用手冊（Docs）</span>
        </h1>
        <p class="text-sm text-slate-500 mt-1">
          查閱 REST API、分塊上傳、WebDAV、S3 和同步工具。節點備援及私人歷史版本需使用登入工作階段。
        </p>
      </div>

      <RouterLink
        to="/settings"
        class="inline-flex items-center gap-2 px-4 py-2 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-sm font-medium transition-colors"
      >
        <ArrowLeft class="w-4 h-4" />
        <span>返回 API 金鑰設定</span>
      </RouterLink>
    </div>

    <!-- 互動式範例參數設定列：修改後所有程式碼範例即時套用 -->
    <section
      class="p-5 rounded-2xl bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200 dark:border-blue-900/60 space-y-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-sm font-semibold text-blue-900 dark:text-blue-200">
          <SlidersHorizontal class="w-4 h-4" />
          <span>互動範例參數（下方所有程式碼會即時套用）</span>
        </div>
        <span class="text-xs text-blue-700/80 dark:text-blue-300/80">
          參數僅暫存於目前頁面記憶體，不會儲存至瀏覽器
        </span>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-3">
        <label class="block space-y-1">
          <span class="text-xs font-medium text-slate-600 dark:text-slate-300">伺服器位址（Origin）</span>
          <input
            v-model="originInput"
            type="text"
            placeholder="http://127.0.0.1:8080"
            class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          />
        </label>

        <label class="block space-y-1">
          <span class="text-xs font-medium text-slate-600 dark:text-slate-300">目標硬碟（Drive ID）</span>
          <select
            v-if="auth.drives.length > 0"
            v-model="selectedDriveId"
            class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          >
            <option v-for="drive in auth.drives" :key="drive.id" :value="drive.id">
              {{ drive.name }} ({{ drive.id }})
            </option>
          </select>
          <input
            v-else
            v-model="selectedDriveId"
            type="text"
            placeholder="{硬碟ID}"
            class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          />
        </label>

        <label class="block space-y-1">
          <span class="text-xs font-medium text-slate-600 dark:text-slate-300">測試用 API Key（選填）</span>
          <input
            v-model="apiKeyInput"
            type="password"
            autocomplete="off"
            placeholder="mc_your_api_key_here"
            class="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900"
          />
        </label>
      </div>
    </section>

    <!-- 雙欄版面：左側章節目錄 + 右側文件主體 -->
    <div class="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
      <!-- 左側快速導覽（固定於視窗並隨捲動自動高亮目前章節） -->
      <aside class="lg:col-span-3 lg:sticky lg:top-6 self-start">
        <nav
          class="p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1 lg:max-h-[calc(100vh-3rem)] lg:overflow-y-auto"
          aria-label="API 文件目錄"
        >
          <div class="px-3 py-1.5 text-xs font-semibold text-slate-400 uppercase tracking-wider">
            目錄導覽
          </div>
          <a
            v-for="section in API_DOC_SECTIONS"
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

      <!-- 右側文件正文 -->
      <div class="lg:col-span-9 space-y-10">
        <!-- 1. 快速開始與認證 -->
        <section id="quickstart" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <KeyRound class="w-5 h-5 text-blue-600" />
              <span>1. 快速開始與認證</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              請先於「安全性設定」建立一把個人 API Key（格式固定以 <code>mc_</code> 開頭）。所有受保護的 REST API 端點都支援以 Bearer Token 方式驗證，且無需額外處理 CSRF Token。
            </p>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
              <div class="text-xs font-semibold text-blue-600">REST API v1</div>
              <div class="text-sm font-medium mt-1">Bearer Token 認證</div>
              <code class="block text-xs text-slate-500 mt-1.5 break-all">Authorization: Bearer mc_...</code>
            </div>
            <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
              <div class="text-xs font-semibold text-emerald-600">WebDAV 掛載</div>
              <div class="text-sm font-medium mt-1">HTTP Basic Auth</div>
              <code class="block text-xs text-slate-500 mt-1.5 break-all">帳號任填，密碼填 API Key</code>
            </div>
            <div class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
              <div class="text-xs font-semibold text-amber-600">S3 相容介面</div>
              <div class="text-sm font-medium mt-1">Bearer 或 Query 參數</div>
              <code class="block text-xs text-slate-500 mt-1.5 break-all">Bearer mc_... 或 ?api_key=</code>
            </div>
          </div>

          <div class="p-4 rounded-xl bg-amber-50 dark:bg-amber-950/30 border border-amber-200 dark:border-amber-900/60 text-xs text-amber-900 dark:text-amber-200 space-y-1">
            <div class="font-semibold">安全提示</div>
            <p>
              API Key 擁有與您帳號相同的檔案存取權限，請勿提交至公開 Git 儲存庫或寫死在前端網頁程式碼中。建議為不同裝置或備份腳本分別建立獨立金鑰，以便日後單獨撤銷。
            </p>
          </div>

          <div class="space-y-2">
            <div class="text-sm font-semibold">測試您的第一筆 API 請求（驗證金鑰是否有效）</div>
            <CodeSnippetBlock :tabs="quickStartSnippets" />
          </div>
        </section>

        <!-- 2. REST API：硬碟與檔案管理 -->
        <section id="rest-files" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <FolderTree class="w-5 h-5 text-blue-600" />
              <span>2. REST API：硬碟與檔案管理</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              管理雲端硬碟、瀏覽資料夾、建立目錄、搜尋與刪除檔案的常用端點。
            </p>
          </div>
          <div class="space-y-4">
            <EndpointCard v-for="ep in restFileEndpoints" :key="ep.id" :endpoint="ep" />
          </div>
        </section>

        <!-- 3. REST API：分片上傳與下載 -->
        <section id="rest-transfer" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <ArrowUpDown class="w-5 h-5 text-blue-600" />
              <span>3. REST API：分片上傳與下載</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              MyCloud 採用「Panel 授權 + Node 直傳」架構，適合大檔案傳輸與斷點續傳。上傳與下載都會先由 Panel 簽發短效憑證，再與目標儲存節點傳輸資料。
            </p>
          </div>
          <div class="space-y-4">
            <EndpointCard v-for="ep in restTransferEndpoints" :key="ep.id" :endpoint="ep" />
          </div>
        </section>

        <!-- 4. WebDAV 掛載指南 -->
        <section id="webdav" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <HardDrive class="w-5 h-5 text-blue-600" />
              <span>4. WebDAV 掛載指南</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              透過標準 WebDAV 協定將雲端硬碟掛載至 Windows 檔案總管、macOS Finder 或 rclone。
            </p>
          </div>

          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
            <div class="text-xs text-slate-600 dark:text-slate-400 space-y-1">
              <div>
                端點位址：<code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 font-mono">{{ normalizedCtx.origin }}/webdav/{{ normalizedCtx.driveId }}/</code>
              </div>
              <div>
                支援方法：<code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 font-mono">OPTIONS / PROPFIND / GET / HEAD / MKCOL / DELETE</code>
              </div>
            </div>
            <CodeSnippetBlock :tabs="webdavSnippets" />
          </div>
        </section>

        <!-- 5. S3 相容物件介面 -->
        <section id="s3" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <Database class="w-5 h-5 text-blue-600" />
              <span>5. S3 相容物件介面</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              提供輕量級 S3 物件介面（<code>/s3/{硬碟ID}/{檔名}</code>），支援 <code>PUT</code>、<code>GET</code>、<code>HEAD</code>、<code>DELETE</code>，適合遊戲伺服器備份（如 Pterodactyl）或 Cron 腳本快速上傳。
            </p>
          </div>

          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
            <div class="text-xs text-slate-600 dark:text-slate-400 space-y-1">
              <div>
                端點位址：<code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 font-mono">{{ normalizedCtx.origin }}/s3/{{ normalizedCtx.driveId }}/{檔名}</code>
              </div>
              <div>
                限制說明：單次 <code>PUT</code> 上限為 <strong>64 MiB</strong>（僅支援本機節點硬碟）；超過 64 MiB 或遠端節點請改用分片上傳 API。
              </div>
            </div>
            <CodeSnippetBlock :tabs="s3Snippets" />
          </div>
        </section>

        <!-- 6. 桌面同步工具 -->
        <section id="sync-cli" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <Terminal class="w-5 h-5 text-blue-600" />
              <span>6. 桌面同步工具（mycloud-sync）</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              使用內建跨平台雙向同步 CLI（支援 Windows / Linux / macOS），自動比對 SHA-256 並以分片方式同步本機資料夾與雲端硬碟。
            </p>
          </div>

          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
            <CodeSnippetBlock :tabs="syncCliSnippets" />
          </div>
        </section>

        <section id="protection" class="scroll-mt-6 space-y-4">
          <h2 class="text-xl font-bold">7. 節點備援與歷史版本</h2>
          <p class="text-sm text-slate-600 dark:text-slate-400">請先登入。這組端點不接受個人 API Key，範例不會帶入上方金鑰。POST 需附同一工作階段的 X-CSRF-Token。</p>
          <div class="rounded-xl bg-blue-50 p-4 text-sm dark:bg-blue-950/30 space-y-2">
            <p><strong>管理員</strong>　到「節點管理 → 節點備援」新增配對。一般備援可多對多，專屬熱備為一對一。同步後先執行完整性驗證，再進行隔離演練。演練不會切換正式服務。</p>
            <p><strong>使用者</strong>　方案開放後，到「個人設定 → 私人硬碟歷史版本」搜尋檔案。復原會在原硬碟根目錄新增副本。若請求逾時，先檢查目錄再重試。</p>
          </div>
          <EndpointCard v-for="ep in protectionEndpoints" :key="ep.id" :endpoint="ep" />
        </section>

        <!-- 8. 錯誤碼與 FAQ -->
        <section id="errors-faq" class="scroll-mt-6 space-y-4">
          <div>
            <h2 class="text-xl font-bold flex items-center gap-2">
              <CircleHelp class="w-5 h-5 text-blue-600" />
              <span>8. 常見錯誤碼與 FAQ</span>
            </h2>
            <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">
              開發整合或腳本排錯時的常見 HTTP 狀態碼與問題解答。
            </p>
          </div>

          <!-- 錯誤碼對照表 -->
          <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 overflow-x-auto">
            <table class="w-full text-left text-xs border-collapse">
              <thead>
                <tr class="border-b border-slate-200 dark:border-slate-800 text-slate-500">
                  <th class="py-2 pr-3 font-semibold">狀態碼</th>
                  <th class="py-2 pr-3 font-semibold">說明</th>
                  <th class="py-2 pr-3 font-semibold">常見原因</th>
                  <th class="py-2 font-semibold">建議處理方式</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-100 dark:divide-slate-800/70">
                <tr v-for="item in API_ERROR_CODES" :key="item.status">
                  <td class="py-2.5 pr-3 font-mono font-bold text-rose-600 dark:text-rose-400">{{ item.status }}</td>
                  <td class="py-2.5 pr-3 font-medium whitespace-nowrap">{{ item.title }}</td>
                  <td class="py-2.5 pr-3 text-slate-600 dark:text-slate-400">{{ item.cause }}</td>
                  <td class="py-2.5 text-slate-600 dark:text-slate-400">{{ item.solution }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- FAQ 列表 -->
          <div class="space-y-3">
            <div
              v-for="faq in API_FAQ_ITEMS"
              :key="faq.question"
              class="p-4 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5"
            >
              <div class="text-sm font-semibold text-slate-900 dark:text-slate-100">Q：{{ faq.question }}</div>
              <div class="text-sm text-slate-600 dark:text-slate-400 leading-relaxed">{{ faq.answer }}</div>
            </div>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import {
  ArrowLeft,
  ArrowUpDown,
  BookOpen,
  CircleHelp,
  Database,
  FolderTree,
  HardDrive,
  KeyRound,
  SlidersHorizontal,
  Terminal,
} from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'
import { useScrollSpy } from '@/composables/useScrollSpy'
import CodeSnippetBlock from '@/components/docs/CodeSnippetBlock.vue'
import EndpointCard from '@/components/docs/EndpointCard.vue'
import {
  API_DOC_SECTIONS,
  protectionEndpoints,
  API_ERROR_CODES,
  API_FAQ_ITEMS,
  buildQuickStartSnippets,
  buildRestFileEndpoints,
  buildRestTransferEndpoints,
  buildS3Snippets,
  buildSyncCliSnippets,
  buildWebDAVSnippets,
  normalizeDocsContext,
} from '@/data/apiDocs'

const auth = useAuthStore()

const originInput = ref(window.location.origin)
const selectedDriveId = ref(auth.drives[0]?.id || '')
const apiKeyInput = ref('')
const { activeSection, scrollToSection } = useScrollSpy(
  API_DOC_SECTIONS.map((section) => section.id),
  { offset: 120 }
)

// 若硬碟清單稍後載入完成且尚未選擇硬碟，自動預設選中第一顆硬碟
watch(
  () => auth.drives,
  (drives) => {
    if (!selectedDriveId.value && drives.length > 0) {
      selectedDriveId.value = drives[0].id
    }
  },
  { immediate: true }
)

const normalizedCtx = computed(() =>
  normalizeDocsContext({
    origin: originInput.value,
    driveId: selectedDriveId.value,
    apiKey: apiKeyInput.value,
    username: auth.user?.username || '',
  })
)

const quickStartSnippets = computed(() => buildQuickStartSnippets(normalizedCtx.value))
const restFileEndpoints = computed(() => buildRestFileEndpoints(normalizedCtx.value))
const restTransferEndpoints = computed(() => buildRestTransferEndpoints(normalizedCtx.value))
const webdavSnippets = computed(() => buildWebDAVSnippets(normalizedCtx.value))
const s3Snippets = computed(() => buildS3Snippets(normalizedCtx.value))
const syncCliSnippets = computed(() => buildSyncCliSnippets(normalizedCtx.value))
</script>
