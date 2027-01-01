<template>
  <div class="space-y-6">
    <!-- 自助註冊開關與規則 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="font-semibold text-base">自助註冊設定</h2>
          <p class="text-xs text-slate-500 mt-0.5">控制訪客是否可自行註冊帳號，以及是否強制使用邀請碼</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="model.registration.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>開放自助註冊</span>
        </label>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2">
        <label class="flex items-center gap-2 text-sm p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.registration.require_invite" type="checkbox" class="size-4 accent-blue-600" />
          <span>強制需填寫邀請碼</span>
        </label>
        <label class="flex items-center gap-2 text-sm p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.registration.auto_create_drive" type="checkbox" class="size-4 accent-blue-600" />
          <span>註冊後自動建立預設硬碟</span>
        </label>
        <div>
          <label class="block text-xs text-slate-500 mb-1">預設儲存方案</label>
          <select
            v-model="model.registration.default_plan_id"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option v-for="p in plans" :key="p.id" :value="p.id">{{ p.name }} ({{ p.storage_limit_gb }} GB)</option>
          </select>
        </div>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label class="block text-xs text-slate-500 mb-1">允許註冊的 Email 網域白名單（逗號分隔，留空不限）</label>
          <input
            v-model="allowedDomainsText"
            type="text"
            placeholder="例如：company.com, edu.tw"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
            @input="syncAllowedDomains"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">封鎖註冊的 Email 網域黑名單（逗號分隔）</label>
          <input
            v-model="blockedDomainsText"
            type="text"
            placeholder="例如：tempmail.com, mailinator.com"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
            @input="syncBlockedDomains"
          />
        </div>
      </div>
    </section>

    <!-- 邀請碼管理（獨立即時操作，不影響未儲存的表單草稿） -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div>
        <h2 class="font-semibold text-base">邀請碼管理</h2>
        <p class="text-xs text-slate-500 mt-0.5">簽發與撤銷操作會立即生效，無須再點擊上方儲存按鈕</p>
      </div>

      <form class="grid grid-cols-1 sm:grid-cols-5 gap-2" @submit.prevent="createInvite">
        <input
          v-model="newInvite.code"
          type="text"
          placeholder="自訂代碼（留空自動產生）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <select
          v-model="newInvite.plan_id"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
        >
          <option value="">套用預設方案</option>
          <option v-for="p in plans" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
        <input
          v-model.number="newInvite.max_uses"
          type="number"
          min="0"
          placeholder="可用次數（0不限）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model.number="newInvite.expires_in_days"
          type="number"
          min="0"
          placeholder="有效天數（0永久）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <button
          type="submit"
          :disabled="submittingInvite"
          class="px-4 py-2 rounded-lg bg-slate-900 dark:bg-blue-600 text-white text-sm font-medium disabled:opacity-60"
        >
          {{ submittingInvite ? '簽發中...' : '簽發邀請碼' }}
        </button>
      </form>

      <div class="overflow-x-auto">
        <table class="w-full text-xs text-left">
          <thead class="text-slate-500 border-b border-slate-200 dark:border-slate-800">
            <tr>
              <th class="py-2 pr-3">邀請碼</th>
              <th class="py-2 pr-3">已用 / 上限</th>
              <th class="py-2 pr-3">到期時間</th>
              <th class="py-2 pr-3">狀態</th>
              <th class="py-2 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
            <tr v-if="invites.length === 0">
              <td colspan="5" class="py-4 text-center text-slate-400">尚未建立任何邀請碼</td>
            </tr>
            <tr v-for="inv in invites" :key="inv.id">
              <td class="py-2.5 pr-3 font-mono font-semibold select-all">{{ inv.code }}</td>
              <td class="py-2.5 pr-3">{{ inv.used_count }} / {{ inv.max_uses === 0 ? '不限' : inv.max_uses }}</td>
              <td class="py-2.5 pr-3">{{ inv.expires_at ? new Date(inv.expires_at).toLocaleString('zh-TW') : '永久有效' }}</td>
              <td class="py-2.5 pr-3">
                <span
                  class="px-2 py-0.5 rounded-full"
                  :class="
                    inv.revoked
                      ? 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
                      : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
                  "
                >
                  {{ inv.revoked ? '已撤銷' : '有效' }}
                </span>
              </td>
              <td class="py-2.5 text-right space-x-2">
                <button type="button" class="text-blue-600 hover:underline" @click="copyText(inv.code)">複製</button>
                <button v-if="!inv.revoked" type="button" class="text-rose-600 hover:underline" @click="revokeInvite(inv.id)">撤銷</button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { apiRequest } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import type { FeatureSettings, InviteItem, PlanItem } from '@/types/adminFeatures'
import { copyToClipboard } from '@/utils/clipboard'
import { formatDelimitedList, parseDelimitedList } from '@/utils/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const { confirmDelete } = useConfirm()

const allowedDomainsText = ref('')
const blockedDomainsText = ref('')
const plans = ref<PlanItem[]>([])
const invites = ref<InviteItem[]>([])
const submittingInvite = ref(false)
const newInvite = ref({ code: '', plan_id: '', max_uses: 1, expires_in_days: 7 })

watch(
  () => model.value.registration.allowed_email_domains,
  (list) => {
    // 僅在外部資料與輸入框解析結果不同時回寫，避免打字輸入逗號時覆寫游標位置
    if (JSON.stringify(parseDelimitedList(allowedDomainsText.value)) !== JSON.stringify(list || [])) {
      allowedDomainsText.value = formatDelimitedList(list)
    }
  },
  { immediate: true, deep: true },
)

watch(
  () => model.value.registration.blocked_email_domains,
  (list) => {
    if (JSON.stringify(parseDelimitedList(blockedDomainsText.value)) !== JSON.stringify(list || [])) {
      blockedDomainsText.value = formatDelimitedList(list)
    }
  },
  { immediate: true, deep: true },
)

function syncAllowedDomains() {
  model.value.registration.allowed_email_domains = parseDelimitedList(allowedDomainsText.value)
}

function syncBlockedDomains() {
  model.value.registration.blocked_email_domains = parseDelimitedList(blockedDomainsText.value)
}

async function loadMeta() {
  try {
    const [planRes, invRes] = await Promise.all([
      apiRequest<{ plans: PlanItem[] }>('/api/v1/admin/plans'),
      apiRequest<{ invites: InviteItem[] }>('/api/v1/admin/invites'),
    ])
    plans.value = planRes.plans || []
    invites.value = invRes.invites || []
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '載入方案或邀請碼清單失敗')
  }
}

async function reloadInvites() {
  const invRes = await apiRequest<{ invites: InviteItem[] }>('/api/v1/admin/invites')
  invites.value = invRes.invites || []
}

async function createInvite() {
  submittingInvite.value = true
  try {
    await apiRequest('/api/v1/admin/invites', {
      method: 'POST',
      body: JSON.stringify(newInvite.value),
    })
    newInvite.value.code = ''
    await reloadInvites()
    emit('notice', '已簽發新邀請碼')
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '簽發邀請碼失敗')
  } finally {
    submittingInvite.value = false
  }
}

async function revokeInvite(id: string) {
  const target = invites.value.find((item) => item.id === id)
  const confirmed = await confirmDelete({
    title: '撤銷邀請碼',
    message: `確定要永久撤銷邀請碼「${target?.code || id}」嗎？`,
    detail: '撤銷後此邀請碼將立即失效，且無法重新啟用。',
    confirmText: '確認撤銷',
  })
  if (!confirmed) return
  try {
    await apiRequest(`/api/v1/admin/invites/${id}`, { method: 'DELETE' })
    await reloadInvites()
    emit('notice', '已撤銷邀請碼')
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '撤銷邀請碼失敗')
  }
}

async function copyText(code: string) {
  const ok = await copyToClipboard(code)
  if (!ok) {
    emit('error', '無法存取剪貼簿，請手動選取複製邀請碼')
    return
  }
  emit('notice', `已複製邀請碼：${code}`)
}

onMounted(() => {
  void loadMeta()
})
</script>
