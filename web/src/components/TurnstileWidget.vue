<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{
  siteKey: string
  modelValue: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', token: string): void
  (e: 'error', message: string): void
}>()

const containerRef = ref<HTMLElement | null>(null)
let widgetId: string | null = null

interface TurnstileAPI {
  render: (el: HTMLElement, options: Record<string, unknown>) => string
  reset: (id?: string) => void
  remove: (id: string) => void
}

function getTurnstile(): TurnstileAPI | undefined {
  return (window as unknown as { turnstile?: TurnstileAPI }).turnstile
}

function loadTurnstileScript(): Promise<void> {
  if (getTurnstile()) return Promise.resolve()
  const existing = document.querySelector<HTMLScriptElement>('script[data-mycloud-turnstile="1"]')
  if (existing) {
    return new Promise((resolve, reject) => {
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener('error', () => reject(new Error('無法載入 Cloudflare Turnstile 腳本')), { once: true })
    })
  }
  return new Promise((resolve, reject) => {
    const script = document.createElement('script')
    script.src = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
    script.async = true
    script.defer = true
    script.dataset.mycloudTurnstile = '1'
    script.onload = () => resolve()
    script.onerror = () => reject(new Error('無法載入 Cloudflare Turnstile 腳本'))
    document.head.appendChild(script)
  })
}

async function mountWidget() {
  if (!props.siteKey || !containerRef.value) return
  try {
    await loadTurnstileScript()
    const api = getTurnstile()
    if (!api || !containerRef.value) return
    if (widgetId) {
      api.remove(widgetId)
      widgetId = null
    }
    widgetId = api.render(containerRef.value, {
      sitekey: props.siteKey,
      theme: 'auto',
      callback: (token: string) => emit('update:modelValue', token),
      'expired-callback': () => emit('update:modelValue', ''),
      'error-callback': () => {
        emit('update:modelValue', '')
        emit('error', 'Cloudflare Turnstile 驗證載入異常，請重新整理後再試')
      },
    })
  } catch (err) {
    emit('error', err instanceof Error ? err.message : '無法初始化人機驗證')
  }
}

function reset() {
  emit('update:modelValue', '')
  const api = getTurnstile()
  if (api && widgetId) {
    api.reset(widgetId)
  }
}

defineExpose({ reset })

onMounted(() => {
  void mountWidget()
})

watch(() => props.siteKey, () => {
  void mountWidget()
})

onBeforeUnmount(() => {
  const api = getTurnstile()
  if (api && widgetId) {
    api.remove(widgetId)
    widgetId = null
  }
})
</script>

<template>
  <div v-if="siteKey" class="flex justify-center py-1">
    <div ref="containerRef" />
  </div>
</template>
