<template>
  <div class="space-y-5">
    <!-- 頂部總覽統計卡片 -->
    <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">個人硬碟總額度</div>
        <div class="text-xl font-bold mt-1">{{ formatBytes(totalQuota) }}</div>
      </div>
      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">永久額度（基礎＋永久兌換）</div>
        <div class="text-xl font-bold mt-1 text-blue-600 dark:text-blue-400">{{ formatBytes(totalPermanent) }}</div>
      </div>
      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">暫時加成空間（生效中）</div>
        <div class="text-xl font-bold mt-1 text-amber-600 dark:text-amber-400">
          {{ totalTemporaryGB > 0 ? `+${totalTemporaryGB} GB` : '0 GB' }}
        </div>
      </div>
      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800">
        <div class="text-xs text-slate-500">已使用總空間</div>
        <div class="text-xl font-bold mt-1">{{ formatBytes(totalUsed) }}</div>
      </div>
    </div>

    <!-- 空狀態 -->
    <div
      v-if="drives.length === 0"
      class="p-8 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-center text-sm text-slate-500"
    >
      目前尚未分配任何個人硬碟。
    </div>

    <!-- 逐顆硬碟額度拆解 -->
    <div
      v-for="drive in drives"
      :key="drive.drive_id"
      class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4"
    >
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div class="flex items-center gap-2">
            <HardDrive class="size-4 text-blue-600 dark:text-blue-400" />
            <h3 class="font-semibold text-base">{{ drive.drive_name }}</h3>
            <span
              v-if="drive.node_name"
              class="px-2 py-0.5 rounded-md bg-slate-100 dark:bg-slate-800 text-[11px] text-slate-500"
            >
              {{ drive.node_name }}
            </span>
          </div>
          <p class="text-xs text-slate-500 mt-1">
            已使用 {{ formatBytes(drive.used_total_bytes) }} / 總額度 {{ formatBytes(drive.total_quota_bytes) }}
          </p>
        </div>

        <span
          class="px-2.5 py-1 rounded-full text-xs font-semibold"
          :class="
            drive.is_over_quota
              ? 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
              : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
          "
        >
          {{ drive.is_over_quota ? '空間已超額（唯讀保護）' : '配額正常' }}
        </span>
      </div>

      <!-- 超額唯讀警示 -->
      <div
        v-if="drive.is_over_quota"
        class="p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-xs text-rose-700 dark:text-rose-300"
      >
        此硬碟已超出目前配額（{{ formatBytes(drive.used_total_bytes) }} / {{ formatBytes(drive.total_quota_bytes) }}），系統已暫停上傳、複製與離線下載寫入。您的既有檔案不會被刪除，請刪除不需要的檔案並清空垃圾桶以恢復上傳。
      </div>

      <!-- 永久 vs 暫時配額構成條 -->
      <div class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500">
          <span>額度組成：永久配額 vs 暫時加成</span>
          <span class="font-mono">
            基礎 {{ formatBytes(drive.base_quota_bytes) }}
            <template v-if="drive.permanent_bonus_gb > 0"> + 永久兌換 {{ drive.permanent_bonus_gb }} GB</template>
            <template v-if="drive.temporary_bonus_gb > 0"> + 暫時加成 {{ drive.temporary_bonus_gb }} GB</template>
          </span>
        </div>
        <div class="h-3 rounded-full overflow-hidden bg-slate-100 dark:bg-slate-800 flex">
          <div
            class="bg-blue-600 h-full transition-all"
            :style="{ width: percentOf(drive.base_quota_bytes, drive.total_quota_bytes) }"
            title="基礎配額"
          />
          <div
            v-if="drive.permanent_bonus_gb > 0"
            class="bg-emerald-500 h-full transition-all"
            :style="{ width: percentOf(drive.permanent_bonus_gb * GIB, drive.total_quota_bytes) }"
            title="永久兌換加成"
          />
          <div
            v-if="drive.temporary_bonus_gb > 0"
            class="bg-amber-500 h-full transition-all"
            :style="{ width: percentOf(drive.temporary_bonus_gb * GIB, drive.total_quota_bytes) }"
            title="暫時加成空間"
          />
        </div>
        <div class="flex flex-wrap items-center gap-4 text-[11px] text-slate-500">
          <span class="inline-flex items-center gap-1.5">
            <span class="size-2.5 rounded-full bg-blue-600" />基礎配額：{{ formatBytes(drive.base_quota_bytes) }}
          </span>
          <span class="inline-flex items-center gap-1.5">
            <span class="size-2.5 rounded-full bg-emerald-500" />永久兌換加成：+{{ drive.permanent_bonus_gb }} GB
          </span>
          <span class="inline-flex items-center gap-1.5">
            <span class="size-2.5 rounded-full bg-amber-500" />暫時加成：+{{ drive.temporary_bonus_gb }} GB
          </span>
        </div>
      </div>

      <!-- 生效中的暫時空間加成明細 -->
      <div
        v-if="drive.temporary_grants.length > 0"
        class="pt-3 border-t border-slate-100 dark:border-slate-800 space-y-2"
      >
        <div class="text-xs font-semibold text-amber-700 dark:text-amber-300">
          生效中的暫時空間加成（到期後將自動扣回）
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-2.5">
          <div
            v-for="grant in drive.temporary_grants"
            :key="grant.record_id"
            class="p-3 rounded-xl bg-amber-50/70 dark:bg-amber-950/30 border border-amber-200/80 dark:border-amber-800/70 flex items-center justify-between gap-2 text-xs"
          >
            <div>
              <div class="font-semibold text-amber-900 dark:text-amber-200">
                +{{ grant.bonus_gb }} GB <span class="font-mono text-[11px] opacity-80">({{ grant.code }})</span>
              </div>
              <div class="text-[11px] text-amber-800/80 dark:text-amber-300/80 mt-0.5">
                到期時間：{{ formatDateTime(grant.benefit_expires_at) }}
              </div>
            </div>
            <span class="px-2 py-0.5 rounded-full bg-amber-100 dark:bg-amber-900/70 text-amber-800 dark:text-amber-200 font-medium shrink-0">
              {{ formatRemainingDuration(grant.benefit_expires_at) }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { HardDrive } from 'lucide-vue-next'
import { formatBytes } from '@/api/client'
import { formatRemainingDuration, type DriveQuotaBreakdown } from '@/utils/redeemCodes'

const GIB = 1024 * 1024 * 1024

const props = defineProps<{
  drives: DriveQuotaBreakdown[]
}>()

const totalQuota = computed(() => props.drives.reduce((acc, d) => acc + d.total_quota_bytes, 0))
const totalPermanent = computed(() => props.drives.reduce((acc, d) => acc + d.permanent_quota_bytes, 0))
const totalTemporaryGB = computed(() => props.drives.reduce((acc, d) => acc + d.temporary_bonus_gb, 0))
const totalUsed = computed(() => props.drives.reduce((acc, d) => acc + d.used_total_bytes, 0))

function percentOf(part: number, total: number): string {
  if (total <= 0 || part <= 0) return '0%'
  return `${Math.min(100, (part / total) * 100).toFixed(2)}%`
}

function formatDateTime(iso: string): string {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('zh-TW')
}
</script>
