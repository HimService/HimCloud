<template>
  <!-- 空間／方案兌換碼管理（獨立即時操作，不影響上方未儲存的功能開關草稿） -->
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">空間／方案兌換碼管理</h2>
        <p class="text-xs text-slate-500 mt-0.5">
          簽發與撤銷操作會立即生效，無須再點擊上方儲存按鈕；單一帳號對同一組兌換碼僅限兌換一次
        </p>
      </div>
      <button
        type="button"
        :disabled="loading"
        class="px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 text-xs font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-50"
        @click="loadData"
      >
        {{ loading ? '載入中...' : '重新整理' }}
      </button>
    </div>

    <!-- 功能總開關尚未開啟時的友善提醒 -->
    <div
      v-if="!redeemEnabled"
      class="p-3.5 rounded-xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 text-xs text-amber-800 dark:text-amber-200"
    >
      目前上方的「空間／方案兌換碼系統」開關為關閉狀態，使用者端將隱藏兌換入口並拒絕兌換。您仍可先在此預先簽發與管理兌換碼，完成後請勾選上方開關並點擊「儲存此功能設定」。
    </div>

    <!-- 簽發新兌換碼表單 -->
    <form class="space-y-3 p-4 rounded-xl bg-slate-50 dark:bg-slate-800/40 border border-slate-200/80 dark:border-slate-800" @submit.prevent="handleCreate">
      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
        <div>
          <label class="block text-xs text-slate-500 mb-1">兌換碼類型</label>
          <select
            v-model="form.kind"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="quota_bonus_gb">空間加成（+GB）</option>
            <option value="plan_upgrade">方案升級（指定方案）</option>
          </select>
        </div>

        <div v-if="form.kind === 'quota_bonus_gb'">
          <label class="block text-xs text-slate-500 mb-1">加贈空間（GB）</label>
          <input
            v-model.number="form.bonus_gb"
            type="number"
            min="1"
            step="1"
            required
            placeholder="例如：50"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          />
        </div>

        <div v-else>
          <label class="block text-xs text-slate-500 mb-1">升級目標方案</label>
          <select
            v-model="form.plan_id"
            required
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="" disabled>請選擇目標方案</option>
            <option v-for="plan in plans" :key="plan.id" :value="plan.id">
              {{ plan.name }} ({{ plan.storage_limit_gb }} GB)
            </option>
          </select>
        </div>

        <div>
          <label class="block text-xs text-slate-500 mb-1">自訂代碼（選填，留空自動產生）</label>
          <input
            v-model="form.code"
            type="text"
            maxlength="48"
            placeholder="例如：VIP2027（4~48 字元）"
            class="w-full px-3 py-2 text-sm font-mono uppercase rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          />
        </div>

        <div class="grid grid-cols-2 gap-2">
          <div>
            <label class="block text-xs text-slate-500 mb-1">可用次數（0不限）</label>
            <input
              v-model.number="form.max_uses"
              type="number"
              min="0"
              step="1"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
            />
          </div>
          <div>
            <label class="block text-xs text-slate-500 mb-1">有效天數（0永久）</label>
            <input
              v-model.number="form.expires_in_days"
              type="number"
              min="0"
              step="1"
              class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
            />
          </div>
        </div>
      </div>

      <div class="flex flex-col sm:flex-row gap-3 items-stretch sm:items-end">
        <div class="flex-1">
          <label class="block text-xs text-slate-500 mb-1">備註（選填）</label>
          <input
            v-model="form.note"
            type="text"
            maxlength="120"
            placeholder="例如：週年活動贈送、VIP 專屬升級碼"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          />
        </div>
        <button
          type="submit"
          :disabled="submitting"
          class="px-5 py-2 rounded-lg bg-slate-900 dark:bg-blue-600 hover:opacity-90 text-white text-sm font-medium disabled:opacity-60 shrink-0"
        >
          {{ submitting ? '簽發中...' : '簽發兌換碼' }}
        </button>
      </div>
    </form>

    <!-- 篩選與搜尋工具列 -->
    <div class="flex flex-wrap items-center justify-between gap-3 text-xs">
      <div class="flex items-center gap-1.5">
        <button
          v-for="tab in filterTabs"
          :key="tab.value"
          type="button"
          class="px-3 py-1.5 rounded-lg font-medium transition-colors"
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
      <input
        v-model="searchQuery"
        type="text"
        placeholder="搜尋兌換碼或備註..."
        class="w-full sm:w-56 px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent text-xs"
      />
    </div>

    <!-- 兌換碼清單表格 -->
    <div class="overflow-x-auto">
      <table class="w-full text-xs text-left">
        <thead class="text-slate-500 border-b border-slate-200 dark:border-slate-800">
          <tr>
            <th class="py-2 pr-3">兌換碼</th>
            <th class="py-2 pr-3">獎勵內容</th>
            <th class="py-2 pr-3">已用 / 上限</th>
            <th class="py-2 pr-3">到期時間</th>
            <th class="py-2 pr-3">備註</th>
            <th class="py-2 pr-3">狀態</th>
            <th class="py-2 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-if="loading && redeemCodes.length === 0">
            <td colspan="7" class="py-6 text-center text-slate-400">載入兌換碼清單中...</td>
          </tr>
          <tr v-else-if="filteredCodes.length === 0">
            <td colspan="7" class="py-6 text-center text-slate-400">
              {{ redeemCodes.length === 0 ? '尚未建立任何兌換碼' : '沒有符合篩選條件的兌換碼' }}
            </td>
          </tr>
          <tr v-for="item in filteredCodes" :key="item.id">
            <td class="py-2.5 pr-3 font-mono font-semibold select-all whitespace-nowrap">{{ item.code }}</td>
            <td class="py-2.5 pr-3 whitespace-nowrap">{{ formatBenefit(item) }}</td>
            <td class="py-2.5 pr-3 whitespace-nowrap">
              {{ item.used_count }} / {{ item.max_uses === 0 ? '不限' : item.max_uses }}
            </td>
            <td class="py-2.5 pr-3 whitespace-nowrap">
              {{ item.expires_at ? formatDateTime(item.expires_at) : '永久有效' }}
            </td>
            <td class="py-2.5 pr-3 max-w-[180px] truncate text-slate-500" :title="item.note || ''">
              {{ item.note || '—' }}
            </td>
            <td class="py-2.5 pr-3 whitespace-nowrap">
              <span class="px-2 py-0.5 rounded-full font-medium" :class="statusBadgeClass(item)">
                {{ getStatus(item).label }}
              </span>
            </td>
            <td class="py-2.5 text-right whitespace-nowrap space-x-2">
              <button type="button" class="text-blue-600 hover:underline" @click="copyCode(item.code)">複製</button>
              <button
                v-if="!item.revoked"
                type="button"
                class="text-rose-600 hover:underline"
                @click="handleRevoke(item)"
              >
                撤銷
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { apiRequest } from '@/api/client'
import { createAdminRedeemCode, listAdminRedeemCodes, revokeAdminRedeemCode } from '@/api/redeem'
import { useConfirm } from '@/composables/useConfirm'
import type { PlanItem } from '@/types/adminFeatures'
import { copyToClipboard } from '@/utils/clipboard'
import {
  formatRedeemCodeBenefit,
  getRedeemCodeStatus,
  validateCreateRedeemCode,
  type CreateRedeemCodePayload,
  type RedeemCodeItem,
} from '@/utils/redeemCodes'

defineProps<{
  redeemEnabled: boolean
}>()

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const { confirmDelete } = useConfirm()

const plans = ref<PlanItem[]>([])
const redeemCodes = ref<RedeemCodeItem[]>([])
const loading = ref(false)
const submitting = ref(false)
const statusFilter = ref<'all' | 'active' | 'inactive'>('all')
const searchQuery = ref('')

const form = ref<CreateRedeemCodePayload>({
  code: '',
  kind: 'quota_bonus_gb',
  bonus_gb: 10,
  plan_id: '',
  max_uses: 1,
  expires_in_days: 30,
  note: '',
})

const planNameMap = computed<Record<string, string>>(() => {
  const map: Record<string, string> = {}
  for (const plan of plans.value) {
    map[plan.id] = `${plan.name} (${plan.storage_limit_gb} GB)`
  }
  return map
})

const activeCount = computed(() => redeemCodes.value.filter((item) => getStatus(item).status === 'active').length)

const filterTabs = computed(() => [
  { value: 'all' as const, label: '全部', count: redeemCodes.value.length },
  { value: 'active' as const, label: '有效', count: activeCount.value },
  { value: 'inactive' as const, label: '已失效', count: redeemCodes.value.length - activeCount.value },
])

const filteredCodes = computed(() => {
  const keyword = searchQuery.value.trim().toLowerCase()
  return redeemCodes.value.filter((item) => {
    const isActive = getStatus(item).status === 'active'
    if (statusFilter.value === 'active' && !isActive) return false
    if (statusFilter.value === 'inactive' && isActive) return false
    if (!keyword) return true
    return (
      item.code.toLowerCase().includes(keyword) ||
      (item.note || '').toLowerCase().includes(keyword) ||
      formatBenefit(item).toLowerCase().includes(keyword)
    )
  })
})

function getStatus(item: RedeemCodeItem) {
  return getRedeemCodeStatus(item)
}

function formatBenefit(item: RedeemCodeItem): string {
  return formatRedeemCodeBenefit(item, planNameMap.value)
}

function formatDateTime(iso: string): string {
  const date = new Date(iso)
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString('zh-TW')
}

function statusBadgeClass(item: RedeemCodeItem): string {
  const { status } = getStatus(item)
  if (status === 'active') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
  if (status === 'exhausted') return 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300'
  if (status === 'expired') return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300'
  return 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
}

async function loadData() {
  loading.value = true
  try {
    const [planRes, codeList] = await Promise.all([
      apiRequest<{ plans?: PlanItem[] }>('/api/v1/admin/plans'),
      listAdminRedeemCodes(),
    ])
    plans.value = planRes.plans || []
    redeemCodes.value = codeList
    // 若尚未選擇目標方案且系統已有方案，預選第一個方便操作
    if (!form.value.plan_id && plans.value.length > 0) {
      form.value.plan_id = plans.value[0].id
    }
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '載入方案或兌換碼清單失敗')
  } finally {
    loading.value = false
  }
}

async function handleCreate() {
  const validationError = validateCreateRedeemCode(form.value)
  if (validationError) {
    emit('error', validationError)
    return
  }

  submitting.value = true
  try {
    const created = await createAdminRedeemCode(form.value)
    form.value.code = ''
    form.value.note = ''
    redeemCodes.value = await listAdminRedeemCodes()
    emit('notice', `已簽發新兌換碼：${created.code}`)
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '簽發兌換碼失敗')
  } finally {
    submitting.value = false
  }
}

async function handleRevoke(item: RedeemCodeItem) {
  const confirmed = await confirmDelete({
    title: '撤銷兌換碼',
    message: `確定要永久撤銷兌換碼「${item.code}」嗎？`,
    detail: '撤銷後此兌換碼將立即失效且無法重新啟用；先前已成功兌換的使用者權益不受影響。',
    confirmText: '確認撤銷',
  })
  if (!confirmed) return

  try {
    await revokeAdminRedeemCode(item.id)
    redeemCodes.value = await listAdminRedeemCodes()
    emit('notice', `已撤銷兌換碼：${item.code}`)
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '撤銷兌換碼失敗')
  }
}

async function copyCode(code: string) {
  const ok = await copyToClipboard(code)
  if (!ok) {
    emit('error', '無法存取剪貼簿，請手動選取複製兌換碼')
    return
  }
  emit('notice', `已複製兌換碼：${code}`)
}

onMounted(loadData)
</script>
