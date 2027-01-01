<template>
  <section class="panel space-y-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 id="pref-redeem"><Gift />空間／方案兌換碼</h2>
        <p class="text-xs text-slate-500 mt-1">
          輸入管理員提供的兌換碼，即可擴充指定個人硬碟空間或升級帳號方案（支援永久與限時權益）
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div
          v-if="auth.user"
          class="flex flex-wrap items-center gap-2 text-xs text-slate-600 dark:text-slate-300 bg-slate-50 dark:bg-slate-800/60 px-3 py-1.5 rounded-lg border border-slate-200/80 dark:border-slate-700/80"
        >
          <span>目前方案：<b>{{ auth.plan?.name || '預設方案' }}</b></span>
          <span class="text-slate-300 dark:text-slate-600">|</span>
          <span>
            空間上限：<b>{{ auth.user.storage_limit_gb > 0 ? `${auth.user.storage_limit_gb} GB` : '依方案／硬碟設定' }}</b>
          </span>
        </div>
        <RouterLink
          v-if="showManageLink"
          to="/benefits"
          class="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg border border-blue-200 dark:border-blue-800 bg-blue-50/70 dark:bg-blue-950/40 text-blue-700 dark:text-blue-300 hover:bg-blue-100 dark:hover:bg-blue-900/60 text-xs font-medium transition-colors"
        >
          查看額度、方案與明細 →
        </RouterLink>
      </div>
    </div>

    <form class="space-y-3" @submit.prevent="handleRedeem">
      <div class="grid grid-cols-1 md:grid-cols-12 gap-2.5">
        <div class="md:col-span-6">
          <label class="block text-xs text-slate-500 mb-1">兌換碼</label>
          <input
            v-model="codeInput"
            type="text"
            maxlength="48"
            autocomplete="off"
            spellcheck="false"
            placeholder="請輸入兌換碼（例如：RDM-XXXXXXXXXXXX）"
            class="w-full px-3.5 py-2 text-sm font-mono uppercase rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>

        <div class="md:col-span-4">
          <label class="block text-xs text-slate-500 mb-1">
            套用目標硬碟（空間加成專用）
          </label>
          <select
            v-model="selectedDriveId"
            :disabled="ownedDrives.length === 0"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 disabled:opacity-60"
          >
            <option v-if="ownedDrives.length === 0" value="">目前無個人硬碟</option>
            <option v-for="drive in ownedDrives" :key="drive.id" :value="drive.id">
              {{ drive.name }}（{{ formatBytes(drive.quota_bytes) }}）
            </option>
          </select>
        </div>

        <div class="md:col-span-2 flex items-end">
          <button
            type="submit"
            :disabled="submitting || !codeInput.trim()"
            class="w-full px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium disabled:opacity-50"
          >
            {{ submitting ? '兌換中...' : '立即兌換' }}
          </button>
        </div>
      </div>

      <p v-if="ownedDrives.length > 1" class="text-xs text-slate-500">
        您目前擁有 {{ ownedDrives.length }} 顆個人硬碟；若兌換「空間加成」序號，將套用至上方選取的硬碟；若為「方案升級」序號則自動套用於整個帳號。
      </p>
    </form>

    <div
      v-if="successMsg"
      role="status"
      class="p-3 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 text-sm text-emerald-700 dark:text-emerald-300"
    >
      {{ successMsg }}
    </div>
    <div
      v-if="errorMsg"
      role="alert"
      class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300"
    >
      {{ errorMsg }}
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { Gift } from 'lucide-vue-next'
import { formatBytes } from '@/api/client'
import { redeemCode } from '@/api/redeem'
import { useAuthStore } from '@/stores/auth'
import { normalizeRedeemCodeInput } from '@/utils/redeemCodes'

withDefaults(
  defineProps<{
    showManageLink?: boolean
  }>(),
  {
    showManageLink: true,
  },
)

const emit = defineEmits<{
  redeemed: [message: string]
}>()

const auth = useAuthStore()

const codeInput = ref('')
const selectedDriveId = ref('')
const submitting = ref(false)
const successMsg = ref('')
const errorMsg = ref('')

// 僅列出目前帳號自己擁有的硬碟，排除他人分享的共用硬碟
const ownedDrives = computed(() => {
  const uid = auth.user?.id
  if (!uid) return []
  return auth.drives.filter((d) => d.owner_user_id === uid)
})

watch(
  ownedDrives,
  (list) => {
    if (list.length === 0) {
      selectedDriveId.value = ''
      return
    }
    if (!list.some((d) => d.id === selectedDriveId.value)) {
      selectedDriveId.value = list[0].id
    }
  },
  { immediate: true },
)

async function handleRedeem() {
  const normalized = normalizeRedeemCodeInput(codeInput.value)
  if (!normalized || submitting.value) return

  submitting.value = true
  successMsg.value = ''
  errorMsg.value = ''
  try {
    const msg = await redeemCode(normalized, selectedDriveId.value || undefined)
    codeInput.value = ''
    successMsg.value = msg
    await auth.loadUserDrives().catch(() => {})
    emit('redeemed', msg)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '兌換失敗，請確認兌換碼是否正確'
  } finally {
    submitting.value = false
  }
}
</script>
