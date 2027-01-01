<template>
  <section class="panel space-y-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h2 id="pref-redeem"><Gift />空間／方案兌換碼</h2>
        <p class="text-xs text-slate-500 mt-1">
          輸入管理員提供的兌換碼，即可立即擴充個人硬碟儲存空間或升級帳號儲存方案
        </p>
      </div>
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
    </div>

    <form class="flex flex-col sm:flex-row gap-2.5" @submit.prevent="handleRedeem">
      <input
        v-model="codeInput"
        type="text"
        maxlength="48"
        autocomplete="off"
        spellcheck="false"
        placeholder="請輸入兌換碼（例如：RDM-XXXXXXXXXXXX）"
        class="flex-1 px-3.5 py-2 text-sm font-mono uppercase rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
      />
      <button
        type="submit"
        :disabled="submitting || !codeInput.trim()"
        class="px-5 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium disabled:opacity-50 shrink-0"
      >
        {{ submitting ? '兌換中...' : '立即兌換' }}
      </button>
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
import { ref } from 'vue'
import { Gift } from 'lucide-vue-next'
import { redeemCode } from '@/api/redeem'
import { useAuthStore } from '@/stores/auth'
import { normalizeRedeemCodeInput } from '@/utils/redeemCodes'

const auth = useAuthStore()

const codeInput = ref('')
const submitting = ref(false)
const successMsg = ref('')
const errorMsg = ref('')

async function handleRedeem() {
  const normalized = normalizeRedeemCodeInput(codeInput.value)
  if (!normalized || submitting.value) return

  submitting.value = true
  successMsg.value = ''
  errorMsg.value = ''
  try {
    const msg = await redeemCode(normalized)
    codeInput.value = ''
    successMsg.value = msg
    // 兌換成功後立即同步最新的使用者方案、帳號配額與硬碟容量
    await auth.loadUserDrives().catch(() => {})
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '兌換失敗，請確認兌換碼是否正確'
  } finally {
    submitting.value = false
  }
}
</script>
