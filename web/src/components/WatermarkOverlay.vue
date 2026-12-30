<template>
  <div
    v-if="enabled"
    class="pointer-events-none select-none absolute inset-0 z-20 overflow-hidden opacity-30"
    :style="{ backgroundImage: bgSvg, backgroundRepeat: 'repeat' }"
    aria-hidden="true"
  />
</template>

<script setup lang="ts">
import { computed } from 'vue'

const props = withDefaults(
  defineProps<{
    enabled: boolean
    text?: string
  }>(),
  {
    text: 'MyCloud 機密預覽',
  },
)

const bgSvg = computed(() => {
  const safe = (props.text || 'MyCloud').replace(/[<>&"']/g, '')
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="260" height="160"><text x="20" y="90" fill="#64748b" font-family="sans-serif" font-size="14" transform="rotate(-24 130 80)">${safe}</text></svg>`
  return `url("data:image/svg+xml;utf8,${encodeURIComponent(svg)}")`
})
</script>
