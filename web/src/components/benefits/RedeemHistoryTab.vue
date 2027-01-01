<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h3 class="font-semibold text-base">我的兌換明細</h3>
        <p class="text-xs text-slate-500 mt-0.5">完整記錄每一次空間加成與方案升級的兌換時間、套用對象與到期狀態</p>
      </div>
      <div class="flex flex-wrap items-center gap-1.5 text-xs">
        <button
          v-for="tab in filterTabs"
          :key="tab.value"
          type="button"
          class="px-3 py-1.5 rounded-lg font-medium transition-colors"
          :class="
            filter === tab.value
              ? 'bg-blue-600 text-white'
              : 'bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 hover:bg-slate-200 dark:hover:bg-slate-700'
          "
          @click="filter = tab.value"
        >
          {{ tab.label }}（{{ tab.count }}）
        </button>
      </div>
    </div>

    <div class="overflow-x-auto">
      <table class="w-full text-xs text-left">
        <thead class="text-slate-500 border-b border-slate-200 dark:border-slate-800">
          <tr>
            <th class="py-2 pr-3">兌換碼</th>
            <th class="py-2 pr-3">類型與內容</th>
            <th class="py-2 pr-3">套用對象</th>
            <th class="py-2 pr-3">時效</th>
            <th class="py-2 pr-3">兌換時間</th>
            <th class="py-2 pr-3">到期時間</th>
            <th class="py-2">狀態</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="filteredRecords.length === 0">
            <td colspan="7" class="py-8 text-center text-slate-400">
              {{ records.length === 0 ? '目前尚無任何兌換紀錄' : '沒有符合此狀態的兌換紀錄' }}
            </td>
          </tr>
          <tr v-for="rec in filteredRecords" :key="rec.id">
            <td class="py-2.5 pr-3 font-mono font-semibold whitespace-nowrap">{{ rec.code || '—' }}</td>
            <td class="py-2.5 pr-3 whitespace-nowrap">
              <span v-if="rec.kind === 'quota_bonus_gb'">空間加成 +{{ rec.bonus_gb }} GB</span>
              <span v-else-if="rec.kind === 'plan_upgrade'">方案升級：{{ rec.plan_name || rec.plan_id }}</span>
              <span v-else>{{ rec.detail }}</span>
            </td>
            <td class="py-2.5 pr-3 whitespace-nowrap text-slate-600 dark:text-slate-300">
              <span v-if="rec.kind === 'quota_bonus_gb'">硬碟「{{ rec.target_drive_name || '個人硬碟' }}」</span>
              <span v-else>整個帳號</span>
            </td>
            <td class="py-2.5 pr-3 whitespace-nowrap">
              {{ rec.benefit_days > 0 ? `限時 ${rec.benefit_days} 天` : '永久' }}
            </td>
            <td class="py-2.5 pr-3 whitespace-nowrap text-slate-500">{{ formatDateTime(rec.redeemed_at) }}</td>
            <td class="py-2.5 pr-3 whitespace-nowrap text-slate-500">
              <template v-if="rec.benefit_expires_at">
                <div>{{ formatDateTime(rec.benefit_expires_at) }}</div>
                <div v-if="getStatus(rec).status === 'active_temp'" class="text-[11px] text-amber-600 dark:text-amber-400">
                  {{ formatRemainingDuration(rec.benefit_expires_at) }}
                </div>
              </template>
              <template v-else>永久生效</template>
            </td>
            <td class="py-2.5 whitespace-nowrap">
              <span class="px-2 py-0.5 rounded-full font-medium" :class="badgeClass(rec)">
                {{ getStatus(rec).label }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  formatRemainingDuration,
  getRedeemRecordStatus,
  type RedeemRecordItem,
  type RedeemRecordStatus,
} from '@/utils/redeemCodes'

const props = defineProps<{
  records: RedeemRecordItem[]
}>()

const filter = ref<'all' | RedeemRecordStatus>('all')

function getStatus(rec: RedeemRecordItem) {
  return getRedeemRecordStatus(rec)
}

const filterTabs = computed(() => {
  const counts = { permanent: 0, active_temp: 0, reverted: 0 }
  for (const rec of props.records) {
    counts[getStatus(rec).status]++
  }
  return [
    { value: 'all' as const, label: '全部', count: props.records.length },
    { value: 'permanent' as const, label: '永久生效', count: counts.permanent },
    { value: 'active_temp' as const, label: '限時生效中', count: counts.active_temp },
    { value: 'reverted' as const, label: '已到期收回', count: counts.reverted },
  ]
})

const filteredRecords = computed(() => {
  if (filter.value === 'all') return props.records
  return props.records.filter((rec) => getStatus(rec).status === filter.value)
})

function badgeClass(rec: RedeemRecordItem): string {
  const { status } = getStatus(rec)
  if (status === 'permanent') return 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
  if (status === 'active_temp') return 'bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300'
  return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
}

function formatDateTime(iso: string): string {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('zh-TW')
}
</script>
