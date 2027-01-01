<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
    <div>
      <h2 class="font-semibold text-base">系統安全與協議全域開關</h2>
      <p class="text-xs text-slate-500 mt-0.5">控制秒傳去重、郵件密碼重設，以及 WebDAV 與 S3 相容介面等協議功能</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.security.instant_upload_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用同節點 SHA-256 秒傳與去重</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.security.password_reset_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用忘記密碼郵件重設（需同步啟用 SMTP）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.security.webdav_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 WebDAV 掛載介面（支援 PUT/MOVE/COPY）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.security.s3_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 S3 相容物件介面</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.security.s3_sigv4_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用標準 AWS S3 SigV4（ListObjectsV2 / Multipart）</span>
      </label>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
