<template>
  <!-- 開發者資訊區塊：僅在開發者模式開啟且有片段時顯示 -->
  <div
    v-if="enabled && snippets.length > 0"
    class="rounded-xl border border-dashed border-blue-300/80 bg-blue-50/40 p-2.5 dark:border-blue-800/80 dark:bg-blue-950/20"
  >
    <div class="mb-1.5 flex items-center gap-1.5 text-[11px] font-semibold text-blue-700 dark:text-blue-300">
      <Code2 class="size-3.5" />
      <span>{{ title }}</span>
      <RouterLink to="/docs/api" class="ml-auto font-normal underline-offset-2 hover:underline">API 文件</RouterLink>
    </div>
    <div class="flex flex-wrap gap-1.5">
      <DevCopyChip v-for="s in snippets" :key="s.key" :label="s.label" :value="s.value" :long="s.long" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { Code2 } from 'lucide-vue-next'
import { RouterLink } from 'vue-router'
import DevCopyChip from '@/components/dev/DevCopyChip.vue'
import { useDeveloperMode } from '@/composables/useDeveloperMode'
import type { DevSnippet } from '@/utils/developerSnippets'

withDefaults(defineProps<{ title?: string; snippets: DevSnippet[] }>(), { title: '開發者快速複製' })

const { enabled } = useDeveloperMode()
</script>
