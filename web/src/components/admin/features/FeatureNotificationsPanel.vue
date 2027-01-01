<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div>
      <h2 class="font-semibold text-base">通知與事件提醒設定</h2>
      <p class="text-xs text-slate-500 mt-0.5">控制配額使用率預警與 Telegram / Webhook 系統事件推播</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.notifications.quota_alert_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>配額預警通知（80% / 95%）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.notifications.event_webhook_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>事件驅動通知（Telegram / Webhook）</span>
      </label>
    </div>

    <div v-if="model.notifications.quota_alert_enabled" class="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-2 border-t border-slate-100 dark:border-slate-800">
      <div>
        <label class="block text-xs text-slate-500 mb-1">警告閾值（%）</label>
        <input
          v-model.number="model.notifications.quota_warn_percent"
          type="number"
          min="1"
          max="99"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">嚴重閾值（%）</label>
        <input
          v-model.number="model.notifications.quota_crit_percent"
          type="number"
          min="1"
          max="100"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <div v-if="model.notifications.event_webhook_enabled" class="space-y-4 pt-4 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">推播通道與觸發事件</h3>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <input
          v-model="model.notifications.telegram_bot_token"
          type="password"
          :placeholder="model.notifications.has_telegram_token ? 'Telegram Bot Token（已設定，留空不變）' : 'Telegram Bot Token'"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.notifications.telegram_chat_id"
          type="text"
          placeholder="Telegram Chat ID"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.notifications.generic_webhook_url"
          type="text"
          placeholder="通用 Webhook URL (POST JSON)"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>

      <div class="flex flex-wrap gap-5 text-sm">
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.notifications.notify_on_request_upload" type="checkbox" class="size-4 accent-blue-600" />
          <span>檔案收集箱有新上傳時通知</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.notifications.notify_on_node_offline" type="checkbox" class="size-4 accent-blue-600" />
          <span>儲存節點離線時通知</span>
        </label>
        <label class="inline-flex items-center gap-2 cursor-pointer">
          <input v-model="model.notifications.notify_on_integrity_error" type="checkbox" class="size-4 accent-blue-600" />
          <span>資料完整性巡檢異常時通知</span>
        </label>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
