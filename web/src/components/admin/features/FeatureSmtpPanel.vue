<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">SMTP 外寄郵件設定</h2>
        <p class="text-xs text-slate-500 mt-0.5">用於發送忘記密碼重設連結與系統通知</p>
      </div>
      <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
        <input v-model="model.smtp.enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 SMTP</span>
      </label>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-4">
      <div class="sm:col-span-2">
        <label class="block text-xs text-slate-500 mb-1">SMTP 主機</label>
        <input
          v-model="model.smtp.host"
          type="text"
          placeholder="smtp.gmail.com"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">連接埠</label>
        <input
          v-model.number="model.smtp.port"
          type="number"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">SMTP 帳號</label>
        <input
          v-model="model.smtp.username"
          type="text"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">
          SMTP 密碼 {{ model.smtp.has_password ? '（已設定，留空不變）' : '' }}
        </label>
        <input
          v-model="model.smtp.password"
          type="password"
          placeholder="留空保留原密碼"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">寄件者位址（From）</label>
        <input
          v-model="model.smtp.from"
          type="text"
          placeholder="MyCloud <noreply@example.com>"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 items-center">
      <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
        <input
          v-model="model.smtp.use_starttls"
          type="checkbox"
          class="size-4 accent-blue-600"
          @change="onToggleStarttls"
        />
        <span>使用 STARTTLS（587）</span>
      </label>
      <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
        <input
          v-model="model.smtp.use_tls"
          type="checkbox"
          class="size-4 accent-blue-600"
          @change="onToggleTls"
        />
        <span>使用直連 TLS/SMTPS（465）</span>
      </label>
      <div>
        <input
          v-model="model.smtp.public_base_url"
          type="text"
          placeholder="網站對外網址（選填，供郵件連結用）"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <div class="space-y-1.5 pt-4 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">連線測試</h3>
      <div class="flex flex-wrap gap-2">
        <input
          v-model="smtpTestTo"
          type="email"
          placeholder="輸入收件人信箱以測試寄信"
          class="flex-1 min-w-[220px] px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <button
          type="button"
          :disabled="testingSMTP || !smtpTestTo.trim()"
          class="px-4 py-2 rounded-lg border border-slate-300 dark:border-slate-700 text-sm font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-50"
          @click="sendTestSMTP"
        >
          {{ testingSMTP ? '寄送中...' : '發送測試郵件' }}
        </button>
      </div>
      <p class="text-xs text-slate-400">提示：測試郵件將使用「已儲存」的 SMTP 設定寄出，修改參數後請先點擊上方「儲存此功能設定」。</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { apiRequest } from '@/api/client'
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()

const smtpTestTo = ref('')
const testingSMTP = ref(false)

function onToggleStarttls() {
  if (model.value.smtp.use_starttls) {
    model.value.smtp.use_tls = false
  }
}

function onToggleTls() {
  if (model.value.smtp.use_tls) {
    model.value.smtp.use_starttls = false
  }
}

async function sendTestSMTP() {
  if (!smtpTestTo.value.trim()) return
  testingSMTP.value = true
  try {
    const res = await apiRequest<{ message: string }>('/api/v1/admin/smtp/test', {
      method: 'POST',
      body: JSON.stringify({ to: smtpTestTo.value.trim() }),
    })
    emit('notice', res.message)
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '測試寄信失敗')
  } finally {
    testingSMTP.value = false
  }
}
</script>
