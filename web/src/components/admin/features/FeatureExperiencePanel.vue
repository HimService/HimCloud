<template>
  <div class="space-y-6">
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
      <div>
        <h2 class="font-semibold text-base">搜尋、介面、分享與兌換碼</h2>
        <p class="text-xs text-slate-500 mt-0.5">控制檔案標籤、全文檢索、多語系切換、PWA 支援、分享浮水印與空間兌換碼系統</p>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-3 text-sm">
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.search.tags_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>檔案標籤系統（Tags）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.search.fts_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>SQLite FTS5 全文檢索</span>
        </label>
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.ui.i18n_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>多語系切換（繁中／英文）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.ui.pwa_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>PWA 漸進式網頁應用支援</span>
        </label>
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.shares.watermark_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>分享浮水印與僅檢視禁止下載</span>
        </label>
        <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="model.redeem.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>空間／方案兌換碼系統（Redeem Code）</span>
        </label>
      </div>

      <div
        v-if="model.shares.watermark_enabled"
        class="pt-4 border-t border-slate-100 dark:border-slate-800 space-y-2"
      >
        <label class="block text-xs text-slate-500">預設分享浮水印文字</label>
        <input
          v-model="model.shares.default_watermark_text"
          type="text"
          placeholder="例如：MyCloud 機密預覽"
          class="w-full max-w-md px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </section>

    <RedeemCodeManager
      :redeem-enabled="model.redeem.enabled"
      @notice="emit('notice', $event)"
      @error="emit('error', $event)"
    />
  </div>
</template>

<script setup lang="ts">
import RedeemCodeManager from '@/components/admin/features/RedeemCodeManager.vue'
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })

const emit = defineEmits<{
  notice: [message: string]
  error: [message: string]
}>()
</script>
