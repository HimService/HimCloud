<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <!-- 頁首 -->
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold flex items-center gap-2.5">
          <Terminal class="size-6 text-blue-600" />
          <span>開發者 Application API</span>
        </h1>
        <p class="text-sm text-slate-500 mt-1">
          開放給外部系統、計費平台（WHMCS／商城）或自動化腳本串接的管理級 REST API，與個人用戶金鑰（<code>mc_</code>）完全隔離。
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <RouterLink
          to="/docs/developer"
          class="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 text-white hover:bg-blue-700 text-sm font-medium transition-colors"
        >
          <BookOpen class="size-4" />
          <span>開啟網頁版開發文件</span>
        </RouterLink>
        <button
          type="button"
          :disabled="loading"
          class="inline-flex items-center gap-2 px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-sm font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60"
          @click="loadAll"
        >
          <RefreshCw class="size-4" :class="{ 'animate-spin': loading }" />
          <span>重新整理</span>
        </button>
      </div>
    </div>

    <div
      v-if="notice"
      class="p-3.5 rounded-xl bg-emerald-50 dark:bg-emerald-950/40 border border-emerald-200 dark:border-emerald-900 text-emerald-800 dark:text-emerald-200 text-sm"
    >
      {{ notice }}
    </div>
    <div
      v-if="errorMsg"
      class="p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900 text-rose-800 dark:text-rose-200 text-sm"
    >
      {{ errorMsg }}
    </div>

    <!-- 1. API 模式開關與安全策略 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="text-lg font-semibold flex items-center gap-2">
            <ShieldCheck class="size-5 text-blue-600" />
            <span>API 模式開關與安全政策</span>
          </h2>
          <p class="text-xs text-slate-500 mt-0.5">
            修改後立即生效，無須重啟面板。停用時所有 <code>/api/application/v1/*</code> 請求皆會直接回傳 503。
          </p>
        </div>
        <span
          class="px-3 py-1 rounded-full text-xs font-semibold"
          :class="
            settings.enabled
              ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-950/70 dark:text-emerald-300'
              : 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
          "
        >
          {{ settings.enabled ? 'API 模式：已啟用' : 'API 模式：已關閉' }}
        </span>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <label class="flex items-start justify-between gap-4 p-4 rounded-xl border border-slate-200 dark:border-slate-800 cursor-pointer hover:border-blue-400 transition-colors">
          <div>
            <div class="font-medium text-sm">啟用 Application API 模式</div>
            <div class="text-xs text-slate-500 mt-0.5">
              允許外部系統使用 <code>Authorization: Bearer mca_...</code> 呼叫 <code>/api/application/v1/*</code>。
            </div>
          </div>
          <input v-model="settings.enabled" type="checkbox" class="mt-1 size-4 accent-blue-600" />
        </label>

        <label class="flex items-start justify-between gap-4 p-4 rounded-xl border border-slate-200 dark:border-slate-800 cursor-pointer hover:border-blue-400 transition-colors">
          <div>
            <div class="font-medium text-sm">公開網頁版開發者文件（/docs/developer）</div>
            <div class="text-xs text-slate-500 mt-0.5">
              開啟後外部開發者無須登入即可瀏覽開發文件；關閉時僅限管理員登入檢視。
            </div>
          </div>
          <input v-model="settings.public_docs_enabled" type="checkbox" class="mt-1 size-4 accent-blue-600" />
        </label>

        <label class="flex items-start justify-between gap-4 p-4 rounded-xl border border-slate-200 dark:border-slate-800 cursor-pointer hover:border-blue-400 transition-colors">
          <div>
            <div class="font-medium text-sm">強制要求 IP / CIDR 白名單</div>
            <div class="text-xs text-slate-500 mt-0.5">
              啟用後，未設定 IP 白名單的金鑰將無法建立或呼叫 API，大幅降低金鑰外洩風險。
            </div>
          </div>
          <input v-model="settings.require_ip_whitelist" type="checkbox" class="mt-1 size-4 accent-blue-600" />
        </label>

        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-2">
          <div class="flex items-center justify-between">
            <span class="font-medium text-sm">單一金鑰每分鐘限流（req/min）</span>
            <span class="text-xs text-slate-500">0 = 不限流，上限 6000</span>
          </div>
          <input
            v-model.number="settings.rate_limit_per_minute"
            type="number"
            min="0"
            max="6000"
            class="w-full px-3 py-1.5 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <div class="text-xs text-slate-500">
          API 端點基礎網址：<code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800">{{ apiBaseUrl }}</code>
        </div>
        <button
          type="button"
          :disabled="savingSettings"
          class="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 text-white hover:bg-blue-700 text-sm font-medium disabled:opacity-60"
          @click="handleSaveSettings"
        >
          <Save class="size-4" />
          <span>{{ savingSettings ? '儲存中...' : '儲存 API 模式設定' }}</span>
        </button>
      </div>
    </section>

    <!-- 一次性明文金鑰顯示橫幅 -->
    <section
      v-if="newlyCreatedKey"
      class="p-5 rounded-2xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 space-y-3"
    >
      <div class="flex items-start justify-between gap-3">
        <div>
          <div class="font-semibold text-amber-900 dark:text-amber-200 text-sm">
            應用程式金鑰已建立！明文金鑰僅顯示這一次，請立即妥善保存：
          </div>
          <p class="text-xs text-amber-800/80 dark:text-amber-300/80 mt-0.5">
            離開或重新整理頁面後系統無法再還原明文金鑰；若遺失請直接撤銷並重新建立。
          </p>
        </div>
        <button
          type="button"
          class="text-xs text-amber-700 dark:text-amber-300 hover:underline"
          @click="newlyCreatedKey = ''"
        >
          我已保存，關閉提示
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <code class="flex-1 min-w-0 px-3 py-2 rounded-xl bg-white dark:bg-slate-950 border border-amber-200 dark:border-amber-800 font-mono text-xs break-all select-all">
          {{ newlyCreatedKey }}
        </code>
        <button
          type="button"
          class="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-amber-600 text-white hover:bg-amber-700 text-xs font-medium"
          @click="copyText(newlyCreatedKey)"
        >
          <Copy class="size-3.5" />
          <span>{{ copied ? '已複製' : '複製金鑰' }}</span>
        </button>
      </div>
    </section>

    <!-- 2. 建立新應用程式金鑰 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
      <div>
        <h2 class="text-lg font-semibold flex items-center gap-2">
          <KeyRound class="size-5 text-blue-600" />
          <span>簽發新的 Application API 金鑰</span>
        </h2>
        <p class="text-xs text-slate-500 mt-0.5">
          建議為每個外部系統分別建立專屬金鑰，僅勾選必要權限並搭配 IP 白名單。
        </p>
      </div>

      <form class="space-y-4" @submit.prevent="handleCreateKey">
        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <label class="block space-y-1">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">金鑰名稱 *</span>
            <input
              v-model="createForm.name"
              type="text"
              required
              placeholder="例如：WHMCS 計費系統"
              class="w-full px-3 py-2 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent"
            />
          </label>

          <label class="block space-y-1">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">用途備註（選填）</span>
            <input
              v-model="createForm.description"
              type="text"
              placeholder="例如：自動開通會員與硬碟配額"
              class="w-full px-3 py-2 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent"
            />
          </label>

          <label class="block space-y-1">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">有效天數（0 = 永不過期）</span>
            <input
              v-model.number="createForm.expires_in_days"
              type="number"
              min="0"
              max="3650"
              class="w-full px-3 py-2 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent"
            />
          </label>
        </div>

        <!-- 權限範圍勾選 -->
        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-medium text-slate-600 dark:text-slate-300">權限範圍（Scopes）*</span>
            <div class="flex flex-wrap items-center gap-1.5 text-xs">
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700"
                @click="applyPreset('readonly')"
              >
                唯讀監控組
              </button>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700"
                @click="applyPreset('billing')"
              >
                計費開通常用組
              </button>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg bg-slate-100 dark:bg-slate-800 hover:bg-slate-200 dark:hover:bg-slate-700"
                @click="applyPreset('all')"
              >
                完整權限 (*)
              </button>
              <button
                type="button"
                class="px-2.5 py-1 rounded-lg text-slate-500 hover:bg-slate-100 dark:hover:bg-slate-800"
                @click="createForm.scopes = []"
              >
                清除
              </button>
            </div>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
            <label
              v-for="opt in APPLICATION_SCOPE_OPTIONS"
              :key="opt.scope"
              class="flex items-start gap-2.5 p-2.5 rounded-xl border border-slate-200 dark:border-slate-800 cursor-pointer hover:border-blue-400 text-xs"
              :class="createForm.scopes.includes(opt.scope) ? 'bg-blue-50/60 dark:bg-blue-950/30 border-blue-400 dark:border-blue-700' : ''"
            >
              <input
                v-model="createForm.scopes"
                type="checkbox"
                :value="opt.scope"
                class="mt-0.5 size-3.5 accent-blue-600"
              />
              <div class="min-w-0">
                <div class="font-medium text-slate-800 dark:text-slate-100 flex items-center gap-1.5">
                  <code class="text-[11px] text-blue-600 dark:text-blue-400">{{ opt.scope }}</code>
                  <span>{{ opt.label }}</span>
                </div>
                <div class="text-slate-500 mt-0.5">{{ opt.description }}</div>
              </div>
            </label>
          </div>
        </div>

        <!-- IP 白名單 -->
        <label class="block space-y-1">
          <span class="text-xs font-medium text-slate-600 dark:text-slate-300">
            IP / CIDR 白名單（每行一筆，留空代表不限來源 IP{{ settings.require_ip_whitelist ? '；目前已強制要求填寫' : '' }}）
          </span>
          <textarea
            v-model="createForm.allowedIpsText"
            rows="2"
            placeholder="例如：&#10;203.0.113.10&#10;10.0.0.0/8"
            class="w-full px-3 py-2 text-xs font-mono rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </label>

        <div class="flex justify-end">
          <button
            type="submit"
            :disabled="creatingKey"
            class="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 text-white hover:bg-blue-700 text-sm font-medium disabled:opacity-60"
          >
            <Plus class="size-4" />
            <span>{{ creatingKey ? '簽發中...' : '建立應用程式金鑰' }}</span>
          </button>
        </div>
      </form>
    </section>

    <!-- 3. 已簽發金鑰清單 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex items-center justify-between">
        <h2 class="text-lg font-semibold">已簽發的應用程式金鑰（{{ keys.length }}）</h2>
      </div>

      <div v-if="keys.length === 0" class="p-8 text-center text-sm text-slate-500 border border-dashed border-slate-200 dark:border-slate-800 rounded-xl">
        尚未建立任何 Application API 金鑰。
      </div>

      <div v-else class="space-y-3">
        <div
          v-for="item in keys"
          :key="item.id"
          class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 flex flex-wrap items-start justify-between gap-4"
        >
          <div class="space-y-2 min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-semibold text-sm">{{ item.name }}</span>
              <code class="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-xs font-mono">{{ item.prefix }}...</code>
              <span
                class="px-2 py-0.5 rounded-full text-[11px] font-semibold"
                :class="
                  item.is_active
                    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/70 dark:text-emerald-300'
                    : 'bg-slate-200 text-slate-600 dark:bg-slate-800 dark:text-slate-400'
                "
              >
                {{ item.is_active ? '啟用中' : '已暫停' }}
              </span>
            </div>

            <p v-if="item.description" class="text-xs text-slate-500">{{ item.description }}</p>

            <div class="flex flex-wrap gap-1.5">
              <span
                v-for="sc in item.scopes"
                :key="sc"
                class="px-2 py-0.5 rounded-md bg-blue-50 dark:bg-blue-950/50 text-blue-700 dark:text-blue-300 text-[11px] font-mono"
              >
                {{ sc }}
              </span>
            </div>

            <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-500">
              <span>IP 白名單：{{ item.allowed_ips && item.allowed_ips.length > 0 ? item.allowed_ips.join(', ') : '不限' }}</span>
              <span>到期日：{{ item.expires_at ? formatTime(item.expires_at) : '永不過期' }}</span>
              <span>
                最後使用：{{ item.last_used_at ? `${formatTime(item.last_used_at)}${item.last_used_ip ? ` (${item.last_used_ip})` : ''}` : '尚未使用' }}
              </span>
            </div>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <button
              type="button"
              class="px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 text-xs font-medium hover:bg-slate-50 dark:hover:bg-slate-800"
              @click="handleToggleKeyActive(item)"
            >
              {{ item.is_active ? '暫停' : '恢復啟用' }}
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 hover:bg-rose-100 dark:hover:bg-rose-950 text-xs font-medium"
              @click="handleDeleteKey(item)"
            >
              <Trash2 class="size-3.5" />
              <span>撤銷</span>
            </button>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import {
  BookOpen,
  Copy,
  KeyRound,
  Plus,
  RefreshCw,
  Save,
  ShieldCheck,
  Terminal,
  Trash2,
} from 'lucide-vue-next'
import {
  APPLICATION_SCOPE_OPTIONS,
  createApplicationAPIKey,
  deleteApplicationAPIKey,
  getApplicationAPISettings,
  listApplicationAPIKeys,
  saveApplicationAPISettings,
  updateApplicationAPIKey,
  type ApplicationAPIKeyItem,
  type ApplicationAPISettings,
} from '@/api/applicationApi'
import { useConfirm } from '@/composables/useConfirm'

const { confirmDelete } = useConfirm()

const loading = ref(false)
const savingSettings = ref(false)
const creatingKey = ref(false)
const notice = ref('')
const errorMsg = ref('')
const newlyCreatedKey = ref('')
const copied = ref(false)

const settings = reactive<ApplicationAPISettings>({
  enabled: false,
  public_docs_enabled: false,
  rate_limit_per_minute: 120,
  require_ip_whitelist: false,
})

const keys = ref<ApplicationAPIKeyItem[]>([])

const createForm = reactive({
  name: '',
  description: '',
  expires_in_days: 0,
  scopes: ['users:read', 'drives:read', 'plans:read'] as string[],
  allowedIpsText: '',
})

const apiBaseUrl = computed(() => `${window.location.origin}/api/application/v1`)

function clearFeedback() {
  notice.value = ''
  errorMsg.value = ''
}

function applyPreset(preset: 'readonly' | 'billing' | 'all') {
  if (preset === 'readonly') {
    createForm.scopes = ['overview:read', 'users:read', 'drives:read', 'plans:read', 'nodes:read', 'audit:read']
    return
  }
  if (preset === 'billing') {
    createForm.scopes = ['users:read', 'users:write', 'drives:read', 'drives:write', 'plans:read', 'redeem:read', 'redeem:write']
    return
  }
  createForm.scopes = ['*']
}

async function loadAll() {
  loading.value = true
  clearFeedback()
  try {
    const [cfgRes, keysRes] = await Promise.all([
      getApplicationAPISettings(),
      listApplicationAPIKeys(),
    ])
    Object.assign(settings, cfgRes.settings)
    keys.value = keysRes.keys || []
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '載入 Application API 設定失敗'
  } finally {
    loading.value = false
  }
}

async function handleSaveSettings() {
  savingSettings.value = true
  clearFeedback()
  try {
    const res = await saveApplicationAPISettings({
      enabled: settings.enabled,
      public_docs_enabled: settings.public_docs_enabled,
      rate_limit_per_minute: Number(settings.rate_limit_per_minute) || 0,
      require_ip_whitelist: settings.require_ip_whitelist,
    })
    Object.assign(settings, res.settings)
    notice.value = res.message || '設定已儲存並即時生效'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '儲存設定失敗'
  } finally {
    savingSettings.value = false
  }
}

async function handleCreateKey() {
  clearFeedback()
  if (createForm.scopes.length === 0) {
    errorMsg.value = '請至少勾選一項 API 權限範圍'
    return
  }
  creatingKey.value = true
  try {
    const allowedIps = createForm.allowedIpsText
      .split(/[\r\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean)

    const res = await createApplicationAPIKey({
      name: createForm.name.trim(),
      description: createForm.description.trim(),
      scopes: [...createForm.scopes],
      allowed_ips: allowedIps,
      expires_in_days: Number(createForm.expires_in_days) || 0,
    })
    newlyCreatedKey.value = res.raw_key
    copied.value = false
    keys.value.unshift(res.key)
    createForm.name = ''
    createForm.description = ''
    createForm.allowedIpsText = ''
    notice.value = `已成功簽發應用程式金鑰「${res.key.name}」`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立應用程式金鑰失敗'
  } finally {
    creatingKey.value = false
  }
}

async function handleToggleKeyActive(item: ApplicationAPIKeyItem) {
  clearFeedback()
  try {
    const res = await updateApplicationAPIKey(item.id, { is_active: !item.is_active })
    const idx = keys.value.findIndex((k) => k.id === item.id)
    if (idx >= 0) keys.value[idx] = res.key
    notice.value = res.key.is_active ? `已恢復啟用金鑰「${res.key.name}」` : `已暫停金鑰「${res.key.name}」`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '更新金鑰狀態失敗'
  }
}

async function handleDeleteKey(item: ApplicationAPIKeyItem) {
  const ok = await confirmDelete({
    title: '撤銷應用程式金鑰',
    message: `確定要永久撤銷金鑰「${item.name}」（${item.prefix}...）嗎？撤銷後所有使用此金鑰的外部系統將立即無法連線。`,
    confirmText: '確認撤銷',
  })
  if (!ok) return
  clearFeedback()
  try {
    await deleteApplicationAPIKey(item.id)
    keys.value = keys.value.filter((k) => k.id !== item.id)
    notice.value = `已撤銷應用程式金鑰「${item.name}」`
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '撤銷金鑰失敗'
  }
}

async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = true
    setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    errorMsg.value = '無法自動複製，請手動選取上方金鑰字串'
  }
}

function formatTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-TW', { hour12: false })
}

onMounted(loadAll)
</script>
