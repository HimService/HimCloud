<template>
  <div class="max-w-5xl mx-auto space-y-6">
    <!-- 麵包屑與返回導覽 -->
    <div class="flex flex-wrap items-center justify-between gap-2 text-sm">
      <div class="flex items-center gap-2 text-slate-500">
        <RouterLink
          to="/admin/features"
          class="inline-flex items-center gap-1.5 text-slate-600 dark:text-slate-300 hover:text-blue-600 dark:hover:text-blue-400 font-medium"
        >
          <ArrowLeft class="size-4" />
          <span>返回功能總覽</span>
        </RouterLink>
        <span v-if="definition">/</span>
        <span v-if="definition" class="text-slate-900 dark:text-slate-100 font-medium">
          {{ definition.title }}
        </span>
      </div>
    </div>

    <!-- 無效功能識別碼的錯誤保護 -->
    <div
      v-if="!definition"
      class="p-8 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-center space-y-4"
    >
      <h1 class="text-xl font-bold">找不到此功能設定頁面</h1>
      <p class="text-sm text-slate-500">
        路由參數 <code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800">{{ rawKey }}</code> 未對應到任何已知的功能模組。
      </p>
      <RouterLink
        to="/admin/features"
        class="inline-flex items-center gap-2 px-4 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium"
      >
        <ArrowLeft class="size-4" />
        <span>回到功能總覽</span>
      </RouterLink>
    </div>

    <!-- 合法功能頁面 -->
    <template v-else>
      <div class="flex flex-wrap items-start justify-between gap-4">
        <div class="space-y-1">
          <div class="flex flex-wrap items-center gap-2.5">
            <h1 class="text-2xl font-bold">{{ definition.title }}</h1>
            <span
              v-if="liveSummary"
              class="px-2.5 py-0.5 rounded-full text-xs font-semibold"
              :class="statusBadgeClass(liveSummary.status)"
            >
              {{ liveSummary.statusLabel }}
            </span>
            <span
              v-if="isDirty"
              class="px-2.5 py-0.5 rounded-full text-xs font-semibold bg-blue-100 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300"
            >
              有未儲存變更
            </span>
          </div>
          <p class="text-sm text-slate-500">{{ definition.description }}</p>
        </div>

        <!-- 獨立保存操作區 -->
        <div class="flex items-center gap-2 shrink-0">
          <button
            v-if="isDirty"
            type="button"
            :disabled="saving"
            class="px-4 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 text-sm font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-60"
            @click="resetDraft"
          >
            還原變更
          </button>
          <button
            type="button"
            :disabled="saving || loading"
            class="px-5 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white text-sm font-semibold shadow-sm"
            @click="handleSave"
          >
            {{ saving ? '儲存中...' : '儲存此功能設定' }}
          </button>
        </div>
      </div>

      <div v-if="notice" class="p-3.5 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 text-sm">
        {{ notice }}
      </div>
      <div v-if="errorMsg" class="p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 text-sm">
        {{ errorMsg }}
      </div>

      <!-- 載入中狀態 -->
      <div
        v-if="loading"
        class="h-64 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 animate-pulse p-6"
      />

      <!-- 動態載入對應的功能設定元件 -->
      <component
        :is="activePanel"
        v-else-if="activePanel"
        v-model="form"
        :is-dirty="isDirty"
        :saving="saving"
        :save-handler="handleSave"
        @notice="onPanelNotice"
        @error="onPanelError"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, watch, type Component } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft } from 'lucide-vue-next'
import { useAdminFeatureSettings } from '@/composables/useAdminFeatureSettings'
import type { AdminFeatureKey, FeatureModuleStatus } from '@/types/adminFeatures'
import { getAdminFeatureDefinition } from '@/utils/adminFeatures'

/**
 * 每個功能子頁對應的延遲載入元件映射表，避免單次載入過多未使用的管理表單程式碼。
 */
const FEATURE_PANELS: Record<AdminFeatureKey, Component> = {
  registration: defineAsyncComponent(() => import('@/components/admin/features/FeatureRegistrationPanel.vue')),
  'remote-download': defineAsyncComponent(() => import('@/components/admin/features/FeatureRemoteDownloadPanel.vue')),
  security: defineAsyncComponent(() => import('@/components/admin/features/FeatureSecurityPanel.vue')),
  storage: defineAsyncComponent(() => import('@/components/admin/features/FeatureStoragePanel.vue')),
  notifications: defineAsyncComponent(() => import('@/components/admin/features/FeatureNotificationsPanel.vue')),
  auth: defineAsyncComponent(() => import('@/components/admin/features/FeatureAuthPanel.vue')),
  experience: defineAsyncComponent(() => import('@/components/admin/features/FeatureExperiencePanel.vue')),
  integrations: defineAsyncComponent(() => import('@/components/admin/features/FeatureIntegrationsPanel.vue')),
  smtp: defineAsyncComponent(() => import('@/components/admin/features/FeatureSmtpPanel.vue')),
  metrics: defineAsyncComponent(() => import('@/components/admin/features/FeatureMetricsPanel.vue')),
  cloudflare: defineAsyncComponent(() => import('@/components/admin/features/FeatureCloudflarePanel.vue')),
}

const route = useRoute()

const rawKey = computed(() => String(route.params.featureKey || ''))
const definition = computed(() => getAdminFeatureDefinition(rawKey.value))
const activePanel = computed(() => (definition.value ? FEATURE_PANELS[definition.value.key] : null))

const {
  form,
  loading,
  saving,
  notice,
  errorMsg,
  isDirty,
  load,
  saveSlice,
  resetDraft,
  clearFeedback,
} = useAdminFeatureSettings(() => definition.value?.sectionKeys ?? [])

const liveSummary = computed(() => (definition.value ? definition.value.summarize(form.value) : null))

function statusBadgeClass(status: FeatureModuleStatus): string {
  if (status === 'enabled') {
    return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300'
  }
  if (status === 'partial') {
    return 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'
  }
  return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-400'
}

async function handleSave(): Promise<boolean> {
  if (!definition.value) return false
  return await saveSlice()
}

function onPanelNotice(message: string) {
  errorMsg.value = ''
  notice.value = message
}

function onPanelError(message: string) {
  notice.value = ''
  errorMsg.value = message
}

watch(
  rawKey,
  () => {
    clearFeedback()
    if (definition.value) {
      void load()
    }
  },
  { immediate: true },
)
</script>
