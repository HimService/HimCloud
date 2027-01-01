<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div>
      <h2 class="font-semibold text-base">媒體處理與外部外掛整合</h2>
      <p class="text-xs text-slate-500 mt-0.5">所有外部整合皆為選配外掛，未啟用時不佔用任何外部依賴</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-3 text-sm">
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.media.webp_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>WebP 現代圖片縮圖</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.media.ffmpeg_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>FFmpeg 影片縮圖／轉碼（選配）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.integrations.wopi_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>WOPI Office 線上協作（選配）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.integrations.clamav_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>ClamAV 上傳掃毒（選配）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.integrations.aria2_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>aria2 RPC 離線下載（選配）</span>
      </label>
    </div>

    <div
      v-if="
        model.media.ffmpeg_enabled ||
        model.integrations.wopi_enabled ||
        model.integrations.clamav_enabled ||
        model.integrations.aria2_enabled
      "
      class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800"
    >
      <h3 class="text-sm font-semibold">外部服務位址與執行路徑</h3>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <input
          v-if="model.media.ffmpeg_enabled"
          v-model="model.media.ffmpeg_path"
          type="text"
          placeholder="FFmpeg 執行檔路徑（預設 ffmpeg）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-if="model.integrations.wopi_enabled"
          v-model="model.integrations.wopi_server_url"
          type="text"
          placeholder="OnlyOffice / Collabora WOPI URL"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-if="model.integrations.clamav_enabled"
          v-model="model.integrations.clamav_addr"
          type="text"
          placeholder="ClamAV clamd TCP 位址（預設 127.0.0.1:3310）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-if="model.integrations.aria2_enabled"
          v-model="model.integrations.aria2_rpc_url"
          type="text"
          placeholder="aria2 JSON-RPC URL（例：http://127.0.0.1:6800/jsonrpc）"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-if="model.integrations.aria2_enabled"
          v-model="model.integrations.aria2_secret"
          type="password"
          :placeholder="model.integrations.has_aria2_secret ? 'aria2 RPC Secret（已設定，留空不變）' : 'aria2 RPC Secret（選填）'"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
