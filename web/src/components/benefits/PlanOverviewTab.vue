<template>
  <div class="space-y-5">
    <!-- 當前生效方案卡片 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div class="flex flex-wrap items-center gap-2">
            <Crown class="size-5 text-blue-600 dark:text-blue-400" />
            <h3 class="text-lg font-bold">
              {{ plan.current_plan?.name || '預設方案' }}
            </h3>
            <span
              class="px-2.5 py-0.5 rounded-full text-xs font-semibold"
              :class="
                plan.is_temporary
                  ? 'bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300'
                  : 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
              "
            >
              {{ plan.is_temporary ? '限時生效方案' : '永久方案' }}
            </span>
          </div>
          <p class="text-xs text-slate-500 mt-1">
            <template v-if="plan.is_temporary && plan.active_temporary_upgrade?.benefit_expires_at">
              此為透過兌換碼（<span class="font-mono">{{ plan.active_temporary_upgrade.code }}</span>）取得的限時方案，將於
              <b>{{ formatDateTime(plan.active_temporary_upgrade.benefit_expires_at) }}</b>
              到期（{{ formatRemainingDuration(plan.active_temporary_upgrade.benefit_expires_at) }}）
            </template>
            <template v-else>
              您目前使用帳號的永久儲存方案，無到期收回限制。
            </template>
          </p>
        </div>
      </div>

      <!-- 方案詳細規格 -->
      <div v-if="plan.current_plan" class="grid grid-cols-2 sm:grid-cols-4 gap-3 text-xs">
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">方案空間額度</div>
          <div class="text-sm font-bold mt-1">{{ plan.current_plan.storage_limit_gb }} GB</div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">單檔上傳上限</div>
          <div class="text-sm font-bold mt-1">
            {{ plan.current_plan.max_file_size_gb > 0 ? `${plan.current_plan.max_file_size_gb} GB` : '不限' }}
          </div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">上傳／下載限速</div>
          <div class="text-sm font-bold mt-1">
            {{ formatSpeed(plan.current_plan.max_upload_mbps) }} / {{ formatSpeed(plan.current_plan.max_download_mbps) }}
          </div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">同時傳輸併發數</div>
          <div class="text-sm font-bold mt-1">
            {{ plan.current_plan.max_concurrency > 0 ? `${plan.current_plan.max_concurrency} 連線` : '預設' }}
          </div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">垃圾桶保留天數</div>
          <div class="text-sm font-bold mt-1">{{ plan.current_plan.trash_retention_days }} 天</div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">歷史版本保留</div>
          <div class="text-sm font-bold mt-1">{{ plan.current_plan.version_retention }} 版</div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">公開分享連結</div>
          <div class="text-sm font-bold mt-1">{{ plan.current_plan.allow_public_share ? '允許' : '不支援' }}</div>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60">
          <div class="text-slate-500">共用硬碟協作</div>
          <div class="text-sm font-bold mt-1">{{ plan.current_plan.allow_shared_drive ? '允許' : '不支援' }}</div>
        </div>
      </div>
    </section>

    <!-- 基礎永久方案對照（限時方案生效時顯示） -->
    <section
      v-if="plan.is_temporary"
      class="p-5 rounded-2xl bg-amber-50/60 dark:bg-amber-950/25 border border-amber-200 dark:border-amber-800/70 space-y-2"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="text-sm font-semibold text-amber-900 dark:text-amber-200">
          到期後將自動恢復之永久方案：{{ plan.permanent_plan?.name || '原基礎方案' }}
        </div>
        <span class="px-2.5 py-0.5 rounded-full text-xs font-medium bg-white/80 dark:bg-slate-900 text-amber-800 dark:text-amber-300">
          永久基礎方案
        </span>
      </div>
      <p class="text-xs text-amber-800/90 dark:text-amber-300/90">
        當限時升級到期後，系統會自動將帳號方案恢復為「{{ plan.permanent_plan?.name || '原基礎方案' }}」
        <template v-if="plan.permanent_plan">（方案基準額度 {{ plan.permanent_plan.storage_limit_gb }} GB）</template>。
        既有檔案皆會安全保留；若屆時硬碟已用空間高於配額，僅會暫停新增上傳，仍可隨時下載與刪除釋放空間。
      </p>
    </section>
  </div>
</template>

<script setup lang="ts">
import { Crown } from 'lucide-vue-next'
import { formatRemainingDuration, type UserPlanOverview } from '@/utils/redeemCodes'

defineProps<{
  plan: UserPlanOverview
}>()

function formatSpeed(mbps: number): string {
  return mbps > 0 ? `${mbps} Mbps` : '不限速'
}

function formatDateTime(iso: string): string {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('zh-TW')
}
</script>
