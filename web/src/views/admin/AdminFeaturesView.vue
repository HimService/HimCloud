<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <!-- 頁首 -->
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">功能開關與限制總覽</h1>
        <p class="text-sm text-slate-500 mt-1">
          快速檢視各項系統功能的啟用狀態與摘要資訊，點擊任一功能卡片即可進入獨立頁面進行設定與保存
        </p>
      </div>
      <button
        type="button"
        :disabled="loading"
        class="inline-flex items-center gap-2 px-4 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-sm font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60"
        @click="load"
      >
        <RefreshCw class="size-4" :class="{ 'animate-spin': loading }" />
        <span>{{ loading ? '重新整理中...' : '重新整理狀態' }}</span>
      </button>
    </div>

    <div v-if="errorMsg" class="p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 text-sm">
      {{ errorMsg }}
    </div>

    <!-- 狀態統計與篩選工具列 -->
    <div class="flex flex-wrap items-center justify-between gap-3 p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
      <div class="flex flex-wrap items-center gap-2">
        <button
          v-for="tab in statusTabs"
          :key="tab.value"
          type="button"
          class="px-3 py-1.5 rounded-lg text-xs font-medium transition-colors"
          :class="
            statusFilter === tab.value
              ? 'bg-blue-600 text-white'
              : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-700'
          "
          @click="statusFilter = tab.value"
        >
          {{ tab.label }}（{{ tab.count }}）
        </button>
      </div>

      <div class="relative w-full sm:w-64">
        <Search class="size-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="keyword"
          type="text"
          placeholder="搜尋功能名稱或關鍵字..."
          class="w-full pl-9 pr-3 py-1.5 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <!-- 載入中骨架 -->
    <div v-if="loading && !initialized" class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
      <div
        v-for="n in 6"
        :key="n"
        class="h-44 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 animate-pulse p-5"
      />
    </div>

    <!-- 依分類顯示功能摘要卡片 -->
    <template v-else>
      <div v-if="groupedItems.length === 0" class="p-10 text-center rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-500 text-sm">
        找不到符合篩選條件的功能模組
      </div>

      <section v-for="group in groupedItems" :key="group.category" class="space-y-3">
        <div class="flex items-center justify-between">
          <h2 class="text-sm font-semibold text-slate-500 dark:text-slate-400 uppercase tracking-wide">
            {{ group.label }}
          </h2>
          <span class="text-xs text-slate-400">{{ group.items.length }} 項功能</span>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4">
          <RouterLink
            v-for="item in group.items"
            :key="item.def.key"
            :to="`/admin/features/${item.def.key}`"
            class="group flex flex-col justify-between p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 hover:border-blue-500/60 dark:hover:border-blue-500/60 hover:shadow-sm transition-all"
          >
            <div class="space-y-3">
              <div class="flex items-start justify-between gap-2">
                <div class="flex items-center gap-2.5 min-w-0">
                  <div class="size-9 rounded-xl bg-slate-100 dark:bg-slate-800 flex items-center justify-center shrink-0 text-slate-700 dark:text-slate-200 group-hover:bg-blue-50 group-hover:text-blue-600 dark:group-hover:bg-blue-950/60 dark:group-hover:text-blue-400 transition-colors">
                    <component :is="iconFor(item.def.key)" class="size-4" />
                  </div>
                  <h3 class="font-semibold text-base truncate">{{ item.def.title }}</h3>
                </div>
                <span
                  class="px-2.5 py-0.5 rounded-full text-xs font-semibold shrink-0"
                  :class="statusBadgeClass(item.summary.status)"
                >
                  {{ item.summary.statusLabel }}
                </span>
              </div>

              <p class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                {{ item.def.description }}
              </p>

              <ul class="space-y-1 pt-2 border-t border-slate-100 dark:border-slate-800 text-xs text-slate-600 dark:text-slate-300">
                <li
                  v-for="(line, idx) in item.summary.highlights"
                  :key="idx"
                  class="flex items-start gap-1.5"
                >
                  <span class="mt-1.5 size-1.5 rounded-full bg-slate-300 dark:bg-slate-600 shrink-0" />
                  <span class="line-clamp-1">{{ line }}</span>
                </li>
              </ul>
            </div>

            <div class="mt-4 pt-3 border-t border-slate-100 dark:border-slate-800 flex items-center justify-between text-xs font-medium text-blue-600 dark:text-blue-400">
              <span>前往獨立設定</span>
              <ChevronRight class="size-4 transition-transform group-hover:translate-x-0.5" />
            </div>
          </RouterLink>
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, type Component } from 'vue'
import {
  Activity,
  Bell,
  ChevronRight,
  Cloud,
  DownloadCloud,
  HardDrive,
  KeyRound,
  Mail,
  Plug,
  RefreshCw,
  Search,
  ShieldCheck,
  Sparkles,
  UserPlus,
} from 'lucide-vue-next'
import { apiRequest } from '@/api/client'
import type {
  AdminFeatureDefinition,
  AdminFeatureKey,
  FeatureCategoryKey,
  FeatureModuleStatus,
  FeatureSettings,
  FeatureSummarySnapshot,
} from '@/types/adminFeatures'
import {
  ADMIN_FEATURE_DEFINITIONS,
  FEATURE_CATEGORY_LABELS,
  createDefaultFeatureSettings,
  normalizeFeatureSettings,
} from '@/utils/adminFeatures'

const FEATURE_ICONS: Record<AdminFeatureKey, Component> = {
  registration: UserPlus,
  'remote-download': DownloadCloud,
  security: ShieldCheck,
  storage: HardDrive,
  notifications: Bell,
  auth: KeyRound,
  experience: Sparkles,
  integrations: Plug,
  smtp: Mail,
  metrics: Activity,
  cloudflare: Cloud,
}

const CATEGORY_ORDER: FeatureCategoryKey[] = ['access', 'storage', 'integrations', 'operations']

const settings = ref<FeatureSettings>(createDefaultFeatureSettings())
const loading = ref(false)
const initialized = ref(false)
const errorMsg = ref('')
const statusFilter = ref<'all' | FeatureModuleStatus>('all')
const keyword = ref('')

const evaluatedItems = computed<Array<{ def: AdminFeatureDefinition; summary: FeatureSummarySnapshot }>>(() =>
  ADMIN_FEATURE_DEFINITIONS.map((def) => ({
    def,
    summary: def.summarize(settings.value),
  })),
)

const statusTabs = computed(() => {
  const all = evaluatedItems.value
  return [
    { value: 'all' as const, label: '全部', count: all.length },
    { value: 'enabled' as const, label: '已啟用', count: all.filter((i) => i.summary.status === 'enabled').length },
    { value: 'partial' as const, label: '部分啟用', count: all.filter((i) => i.summary.status === 'partial').length },
    { value: 'disabled' as const, label: '未啟用', count: all.filter((i) => i.summary.status === 'disabled').length },
  ]
})

const groupedItems = computed(() => {
  const q = keyword.value.trim().toLowerCase()
  const filtered = evaluatedItems.value.filter((item) => {
    if (statusFilter.value !== 'all' && item.summary.status !== statusFilter.value) {
      return false
    }
    if (!q) return true
    const haystack = [
      item.def.key,
      item.def.title,
      item.def.description,
      ...item.summary.highlights,
    ]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  })

  return CATEGORY_ORDER.map((category) => ({
    category,
    label: FEATURE_CATEGORY_LABELS[category],
    items: filtered.filter((item) => item.def.category === category),
  })).filter((group) => group.items.length > 0)
})

function iconFor(key: AdminFeatureKey): Component {
  return FEATURE_ICONS[key]
}

function statusBadgeClass(status: FeatureModuleStatus): string {
  if (status === 'enabled') {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
  }
  if (status === 'partial') {
    return 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'
  }
  return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-400'
}

async function load() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ features: FeatureSettings }>('/api/v1/admin/features')
    settings.value = normalizeFeatureSettings(res.features)
    initialized.value = true
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '讀取功能狀態失敗'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void load()
})
</script>
