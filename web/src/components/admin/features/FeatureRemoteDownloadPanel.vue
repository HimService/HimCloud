<template>
  <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="font-semibold text-base">離線下載（Remote Download）限制</h2>
        <p class="text-xs text-slate-500 mt-0.5">允許使用者貼上 HTTP/HTTPS 連結由伺服器背景代抓至硬碟，並內建 SSRF 防護</p>
      </div>
      <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
        <input v-model="model.remote_download.enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用離線下載</span>
      </label>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-3 gap-4">
      <div>
        <label class="block text-xs text-slate-500 mb-1">單檔大小上限（MiB，0 依方案上限）</label>
        <input
          v-model.number="model.remote_download.max_file_size_mb"
          type="number"
          min="0"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">每人同時下載任務上限（1～20）</label>
        <input
          v-model.number="model.remote_download.max_concurrent_per_user"
          type="number"
          min="1"
          max="20"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">單次任務逾時秒數（30～7200）</label>
        <input
          v-model.number="model.remote_download.timeout_seconds"
          type="number"
          min="30"
          max="7200"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm pt-2 border-t border-slate-100 dark:border-slate-800">
      <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.remote_download.batch_enabled" type="checkbox" class="size-4 accent-blue-600" />
        <span>允許批次貼上多個連結</span>
      </label>
      <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
        <input v-model="model.remote_download.allow_custom_headers" type="checkbox" class="size-4 accent-blue-600" />
        <span>允許自訂 HTTP Header</span>
      </label>
    </div>

    <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
      <input v-model="model.remote_download.block_private_ip" type="checkbox" class="size-4 accent-blue-600" />
      <span>啟用 SSRF 防護：封鎖存取內網與本機 IP（127.0.0.1 / 10.x / 192.168.x / 169.254.x）</span>
    </label>

    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label class="block text-xs text-slate-500 mb-1">允許下載網域白名單（逗號分隔，留空不限）</label>
        <input
          v-model="allowedDomainsText"
          type="text"
          placeholder="例如：github.com, releases.ubuntu.com"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          @input="syncAllowedDomains"
        />
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">封鎖下載網域黑名單（逗號分隔）</label>
        <input
          v-model="blockedDomainsText"
          type="text"
          placeholder="例如：malicious.example"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          @input="syncBlockedDomains"
        />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import type { FeatureSettings } from '@/types/adminFeatures'
import { formatDelimitedList, parseDelimitedList } from '@/utils/adminFeatures'

const model = defineModel<FeatureSettings>({ required: true })

const allowedDomainsText = ref('')
const blockedDomainsText = ref('')

watch(
  () => model.value.remote_download.allowed_domains,
  (list) => {
    if (JSON.stringify(parseDelimitedList(allowedDomainsText.value)) !== JSON.stringify(list || [])) {
      allowedDomainsText.value = formatDelimitedList(list)
    }
  },
  { immediate: true, deep: true },
)

watch(
  () => model.value.remote_download.blocked_domains,
  (list) => {
    if (JSON.stringify(parseDelimitedList(blockedDomainsText.value)) !== JSON.stringify(list || [])) {
      blockedDomainsText.value = formatDelimitedList(list)
    }
  },
  { immediate: true, deep: true },
)

function syncAllowedDomains() {
  model.value.remote_download.allowed_domains = parseDelimitedList(allowedDomainsText.value)
}

function syncBlockedDomains() {
  model.value.remote_download.blocked_domains = parseDelimitedList(blockedDomainsText.value)
}
</script>
