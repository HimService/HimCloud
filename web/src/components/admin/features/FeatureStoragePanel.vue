<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div>
      <h2 class="font-semibold text-base">進階儲存、資料可靠性與高可用</h2>
      <p class="text-xs text-slate-500 mt-0.5">單獨控制 Node 靜態加密、多節點副本同步、Bit-Rot 巡檢、孤兒物件 GC 與外部 S3/R2 後端</p>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.storage.at_rest_encryption_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 Node 端 AES-256-GCM 靜態加密</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.storage.replication_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用多節點副本同步（Replication）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.integrity.scrub_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用定期 Bit-Rot SHA-256 物件巡檢</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.integrity.orphan_gc_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用孤兒實體物件自動清理（Orphan GC）</span>
      </label>
      <label class="flex items-center gap-2.5 p-3.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer sm:col-span-2">
        <input v-model="model.storage.external_s3_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用外部 S3 / R2 / B2 物件儲存後端</span>
      </label>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 pt-2 border-t border-slate-100 dark:border-slate-800">
      <div>
        <label class="block text-xs text-slate-500 mb-1">Bit-Rot 巡檢間隔（小時）</label>
        <input
          v-model.number="model.integrity.scrub_interval_hours"
          type="number"
          min="1"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">孤兒物件保護期（小時）</label>
        <input
          v-model.number="model.integrity.orphan_gc_grace_hours"
          type="number"
          min="0"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">副本目標數量（2～5）</label>
        <input
          v-model.number="model.storage.replication_factor"
          type="number"
          min="2"
          max="5"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <div v-if="model.storage.external_s3_enabled" class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
      <h3 class="text-sm font-semibold">外部 S3 / R2 / B2 連線設定</h3>
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <input
          v-model="model.storage.external_s3_endpoint"
          type="text"
          placeholder="S3 Endpoint URL (例: https://xxx.r2.cloudflarestorage.com)"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.storage.external_s3_bucket"
          type="text"
          placeholder="Bucket 名稱"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.storage.external_s3_region"
          type="text"
          placeholder="Region (例: auto)"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.storage.external_s3_access_key"
          type="text"
          placeholder="Access Key ID"
          class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
        <input
          v-model="model.storage.external_s3_secret_key"
          type="password"
          :placeholder="model.storage.has_external_s3_secret ? 'Secret Key（已設定，留空不變）' : 'Secret Access Key'"
          class="sm:col-span-2 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import type { FeatureSettings } from '@/types/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })
</script>
