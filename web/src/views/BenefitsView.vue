<template>
  <div class="max-w-5xl mx-auto space-y-6">
    <!-- 頁面標題與重新整理 -->
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold tracking-tight">空間額度、方案與兌換明細</h1>
        <p class="text-sm text-slate-500 mt-1">
          查看各硬碟的永久與暫時空間組成、目前生效方案狀態，以及所有兌換碼領取明細
        </p>
      </div>
      <button
        type="button"
        :disabled="loading"
        class="px-3.5 py-2 rounded-xl border border-slate-300 dark:border-slate-700 text-xs font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-50"
        @click="loadSummary"
      >
        {{ loading ? '同步中...' : '重新整理' }}
      </button>
    </div>

    <!-- 兌換碼輸入區塊（依後台開關自動顯示） -->
    <div v-if="redeemEnabled" class="settings-shell">
      <div class="pref-content">
        <RedeemCodePanel :show-manage-link="false" @redeemed="loadSummary" />
      </div>
    </div>

    <!-- 三大分頁切換列 -->
    <div class="flex flex-wrap gap-2 border-b border-slate-200 dark:border-slate-800 pb-3">
      <button
        v-for="tab in tabs"
        :key="tab.key"
        type="button"
        class="inline-flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-medium transition-colors"
        :class="
          activeTab === tab.key
            ? 'bg-blue-600 text-white shadow-xs'
            : 'bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-700 dark:text-slate-300 hover:bg-slate-50 dark:hover:bg-slate-800'
        "
        @click="switchTab(tab.key)"
      >
        <component :is="tab.icon" class="size-4" />
        <span>{{ tab.label }}</span>
      </button>
    </div>

    <div
      v-if="errorMsg"
      class="p-4 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300"
    >
      {{ errorMsg }}
    </div>

    <div
      v-if="loading && !summary"
      class="h-48 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 animate-pulse"
    />

    <template v-else-if="summary">
      <QuotaBreakdownTab v-if="activeTab === 'quota'" :drives="summary.drives" />
      <PlanOverviewTab v-else-if="activeTab === 'plan'" :plan="summary.plan" />
      <RedeemHistoryTab v-else :records="summary.records" />
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Crown, HardDrive, ReceiptText } from 'lucide-vue-next'
import { fetchRedeemFeatureEnabled, getMyRedeemSummary } from '@/api/redeem'
import PlanOverviewTab from '@/components/benefits/PlanOverviewTab.vue'
import QuotaBreakdownTab from '@/components/benefits/QuotaBreakdownTab.vue'
import RedeemHistoryTab from '@/components/benefits/RedeemHistoryTab.vue'
import RedeemCodePanel from '@/components/RedeemCodePanel.vue'
import type { UserRedeemSummary } from '@/utils/redeemCodes'

type TabKey = 'quota' | 'plan' | 'history'

const route = useRoute()
const router = useRouter()

const tabs = [
  { key: 'quota' as const, label: '空間額度', icon: HardDrive },
  { key: 'plan' as const, label: '我的方案', icon: Crown },
  { key: 'history' as const, label: '兌換明細', icon: ReceiptText },
]

const activeTab = ref<TabKey>('quota')
const summary = ref<UserRedeemSummary | null>(null)
const redeemEnabled = ref(false)
const loading = ref(false)
const errorMsg = ref('')

function resolveTabFromQuery(): TabKey {
  const q = String(route.query.tab || '').toLowerCase()
  if (q === 'plan' || q === 'history' || q === 'quota') return q
  return 'quota'
}

function switchTab(tab: TabKey) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
}

watch(
  () => route.query.tab,
  () => {
    activeTab.value = resolveTabFromQuery()
  },
  { immediate: true },
)

async function loadSummary() {
  loading.value = true
  errorMsg.value = ''
  try {
    const [sumRes, enabled] = await Promise.all([
      getMyRedeemSummary(),
      fetchRedeemFeatureEnabled().catch(() => false),
    ])
    summary.value = sumRes
    redeemEnabled.value = enabled
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '載入額度與方案資訊失敗'
  } finally {
    loading.value = false
  }
}

onMounted(loadSummary)
</script>

<style src="../styles/settings.css"></style>
