<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { FileText, Folder, Film, Music, Play } from 'lucide-vue-next'
import { apiRequest } from '@/api/client'
import {
  captureVideoThumbnail,
  getCachedVideoThumbnail,
  isImageThumbFile,
  isVideoFile,
} from '@/utils/videoThumbnail'

interface ThumbFile {
  id: string
  name: string
  is_dir: boolean
  size_bytes: number
  mime_type?: string
}

const props = defineProps<{ file: ThumbFile }>()
const el = ref<HTMLElement>()
const src = ref('')

let observer: IntersectionObserver | undefined
let abortController: AbortController | undefined
let fallbackPreviewUrl = ''
let triedClientCapture = false

const isVideo = computed(() => !props.file.is_dir && isVideoFile(props.file.name, props.file.mime_type))
const isImageThumb = computed(() => !props.file.is_dir && isImageThumbFile(props.file.name, props.file.mime_type))
const cacheKey = computed(() => `${props.file.id}:${props.file.size_bytes}`)

function cleanup() {
  observer?.disconnect()
  observer = undefined
  abortController?.abort()
  abortController = undefined
}

async function runClientVideoFallback(currentId: string, currentKey: string) {
  if (triedClientCapture || !fallbackPreviewUrl) {
    src.value = ''
    return
  }
  triedClientCapture = true
  const controller = new AbortController()
  abortController = controller
  const captured = await captureVideoThumbnail(fallbackPreviewUrl, currentKey, controller.signal)
  if (!controller.signal.aborted && props.file.id === currentId) {
    src.value = captured
  }
}

async function handleImageError() {
  if (isVideo.value && !triedClientCapture && fallbackPreviewUrl) {
    const currentId = props.file.id
    const currentKey = cacheKey.value
    src.value = ''
    await runClientVideoFallback(currentId, currentKey)
    return
  }
  src.value = ''
}

function setupObserver() {
  cleanup()
  src.value = ''
  fallbackPreviewUrl = ''
  triedClientCapture = false

  const f = props.file
  if (f.is_dir || !el.value) return
  if (!isImageThumb.value && !isVideo.value) return

  // 影片縮圖若已存在前端記憶體快取，立即顯示無須重新請求
  if (isVideo.value) {
    const cached = getCachedVideoThumbnail(cacheKey.value)
    if (cached) {
      src.value = cached
      return
    }
  }

  const targetId = f.id
  const targetKey = cacheKey.value
  const targetIsVideo = isVideo.value

  observer = new IntersectionObserver(([entry]) => {
    if (!entry.isIntersecting) return
    observer?.disconnect()
    observer = undefined

    apiRequest<{ thumbnail_url: string; preview_url?: string }>(
      `/api/v1/files/${targetId}/aux-tickets`,
      { method: 'POST' },
    )
      .then((res) => {
        if (props.file.id !== targetId) return
        fallbackPreviewUrl = res.preview_url || ''
        if (res.thumbnail_url) {
          src.value = res.thumbnail_url
        } else if (targetIsVideo && fallbackPreviewUrl) {
          void runClientVideoFallback(targetId, targetKey)
        }
      })
      .catch(() => {})
  })
  observer.observe(el.value)
}

onMounted(setupObserver)
watch(() => [props.file.id, props.file.size_bytes, props.file.name], setupObserver)
onUnmounted(cleanup)
</script>

<template>
  <div
    ref="el"
    class="relative grid place-items-center bg-slate-100 dark:bg-slate-800 rounded-xl overflow-hidden text-blue-500"
  >
    <img
      v-if="src"
      loading="lazy"
      :src="src"
      alt=""
      class="w-full h-full object-cover min-h-0"
      @error="handleImageError"
    />
    <Folder v-else-if="file.is_dir" class="text-amber-500 size-9" />
    <Film v-else-if="isVideo" class="size-9" />
    <Music v-else-if="file.mime_type?.startsWith('audio')" class="size-9" />
    <FileText v-else class="size-9" />

    <!-- 影片已載入預覽圖時顯示半透明播放徽章，方便與靜態照片區分 -->
    <span
      v-if="isVideo && src"
      aria-hidden="true"
      class="pointer-events-none absolute right-2 bottom-2 grid place-items-center size-7 rounded-full bg-slate-950/65 text-white shadow-sm backdrop-blur-[2px]"
    >
      <Play class="size-3.5 fill-current translate-x-[0.5px]" />
    </span>
  </div>
</template>
