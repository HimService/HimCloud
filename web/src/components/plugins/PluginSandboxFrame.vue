<script setup lang="ts">
import { ref } from 'vue'
import type { UIPreviewer } from '@/api/plugins'

const props = defineProps<{
  previewer: UIPreviewer
  file: { id: string; name: string; mime_type?: string }
  previewUrl: string
}>()

const frameRef = ref<HTMLIFrameElement | null>(null)

function handleFrameLoad() {
  // 透過受控 postMessage 將檔案資訊與短效唯讀預覽網址傳入 Sandboxed Iframe
  frameRef.value?.contentWindow?.postMessage(
    {
      type: 'mycloud:preview',
      file: {
        id: props.file.id,
        name: props.file.name,
        mime_type: props.file.mime_type || '',
      },
      url: props.previewUrl,
    },
    '*',
  )
}
</script>

<template>
  <div class="w-full space-y-2">
    <div class="flex items-center justify-between text-xs text-slate-500">
      <span>由插件「{{ previewer.plugin_name }}」提供預覽（{{ previewer.label }}）</span>
      <span class="rounded bg-slate-200/80 dark:bg-slate-800 px-2 py-0.5 text-[11px]">Sandboxed Iframe</span>
    </div>
    <iframe
      ref="frameRef"
      :src="previewer.entry_url"
      sandbox="allow-scripts"
      referrerpolicy="no-referrer"
      class="w-full h-[68vh] rounded-xl bg-white border border-slate-200 dark:border-slate-800"
      @load="handleFrameLoad"
    />
  </div>
</template>
