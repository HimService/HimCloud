<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  AlertCircle,
  ChevronLeft,
  ChevronRight,
  Download,
  ExternalLink,
  FileArchive,
  FileText,
  Maximize2,
  RotateCw,
  Save,
  Share2,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-vue-next'
import { nativeTransfer } from '@/platform/nativeTransfer'
import { useDialogStore } from '@/stores/dialogStore'
import { useDriveStore } from '@/stores/driveStore'
import { formatBytes } from '@/utils/format'

const dialog = useDialogStore()
const driveStore = useDriveStore()
const draftText = ref('')
const saving = ref(false)
const toast = ref('')

// 圖片縮放、旋轉與原生備援 Data URL
const imageSrc = ref('')
const imageFallbackTried = ref(false)
const imageZoom = ref(1)
const imageRotation = ref(0)

// 影片內建播放控制
const videoRef = ref<HTMLVideoElement | null>(null)
const playbackRate = ref(1)
const mediaError = ref('')
const mediaLoading = ref(false)

const previewableSiblings = computed(() => driveStore.sortedFiles.filter((f) => !f.is_dir))

const currentSiblingIndex = computed(() => {
  const activeId = driveStore.activePreview?.file.id
  if (!activeId) return -1
  return previewableSiblings.value.findIndex((f) => f.id === activeId)
})

const hasPrev = computed(() => currentSiblingIndex.value > 0)
const hasNext = computed(
  () => currentSiblingIndex.value >= 0 && currentSiblingIndex.value < previewableSiblings.value.length - 1,
)

watch(
  () => driveStore.activePreview,
  (payload) => {
    draftText.value = payload?.text ?? ''
    toast.value = ''
    mediaError.value = ''
    imageFallbackTried.value = false
    imageZoom.value = 1
    imageRotation.value = 0
    playbackRate.value = 1
    imageSrc.value = payload?.url ?? ''
    mediaLoading.value = Boolean(payload && (payload.kind === 'image' || payload.kind === 'video'))
  },
)

function showToast(msg: string) {
  toast.value = msg
  setTimeout(() => {
    if (toast.value === msg) toast.value = ''
  }, 3000)
}

async function openSibling(offset: -1 | 1) {
  const next = previewableSiblings.value[currentSiblingIndex.value + offset]
  if (!next) return
  await driveStore.openPreview(next)
}

function zoomIn() {
  imageZoom.value = Math.min(4, Number((imageZoom.value + 0.5).toFixed(1)))
}

function zoomOut() {
  imageZoom.value = Math.max(0.5, Number((imageZoom.value - 0.5).toFixed(1)))
}

function rotateImage() {
  imageRotation.value = (imageRotation.value + 90) % 360
}

function cyclePlaybackRate() {
  const rates = [0.75, 1, 1.25, 1.5, 2]
  const next = rates[(rates.indexOf(playbackRate.value) + 1) % rates.length]
  playbackRate.value = next
  if (videoRef.value) {
    videoRef.value.playbackRate = next
  }
}

async function handleImageError() {
  const payload = driveStore.activePreview
  if (!payload?.url) {
    mediaLoading.value = false
    mediaError.value = '無法取得圖片預覽網址'
    return
  }

  // 原生 Android 備援：透過 Java HttpURLConnection 直接下載原圖轉 Data URL，確保應用內直接看圖
  if (nativeTransfer.isAvailable() && !imageFallbackTried.value) {
    imageFallbackTried.value = true
    mediaLoading.value = true
    mediaError.value = ''
    try {
      const res = await nativeTransfer.fetchDataUrl(payload.url, payload.file.mime_type)
      imageSrc.value = res.dataUrl
      mediaLoading.value = false
      return
    } catch (err) {
      mediaLoading.value = false
      mediaError.value = err instanceof Error ? err.message : '圖片載入失敗'
      return
    }
  }

  mediaLoading.value = false
  mediaError.value = '圖片暫時無法載入，請確認網路連線或嘗試下載檢視。'
}

function handleImageLoad() {
  mediaLoading.value = false
  mediaError.value = ''
}

async function openInAppNativeVideo() {
  const payload = driveStore.activePreview
  if (!payload?.url) return
  try {
    const launched = await nativeTransfer.playVideoInApp(payload.url, payload.file.name)
    if (!launched) {
      showToast('Web 模式已直接使用瀏覽器內建播放器')
    }
  } catch (err) {
    showToast(err instanceof Error ? err.message : '無法開啟應用內原生播放器')
  }
}

async function handleVideoError() {
  mediaLoading.value = false
  mediaError.value = '網頁內嵌播放器無法解碼此影片格式，可立即切換「應用內原生播放器」直接觀看。'
}

function handleAudioError() {
  mediaLoading.value = false
  mediaError.value = '此音訊格式暫時無法直接串流播放，建議下載後播放。'
}

async function handleSaveText() {
  if (!driveStore.activePreview?.editable) return
  saving.value = true
  try {
    await driveStore.savePreviewText(draftText.value)
    showToast('已儲存為新版本')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '儲存失敗')
  } finally {
    saving.value = false
  }
}

async function handleDownload() {
  if (!driveStore.activePreview) return
  try {
    const file = driveStore.activePreview.file
    const url = await driveStore.getDownloadUrl(file)
    const mode = await nativeTransfer.downloadFile(url, file.name, file.mime_type)
    showToast(mode === 'native' ? '已加入系統下載（請查看通知列）' : '已開始下載檔案')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '下載失敗')
  }
}

async function handleOpenExternal() {
  if (!driveStore.activePreview) return
  try {
    const file = driveStore.activePreview.file
    const url = driveStore.activePreview.url || (await driveStore.getDownloadUrl(file))
    await nativeTransfer.openExternalUrl(url, file.mime_type)
  } catch (err) {
    showToast(err instanceof Error ? err.message : '無法呼叫外部應用程式')
  }
}

let swipeStartX = 0
let swipeStartY = 0

function onPreviewTouchStart(e: TouchEvent) {
  if (e.touches.length !== 1) return
  swipeStartX = e.touches[0].clientX
  swipeStartY = e.touches[0].clientY
}

function onPreviewTouchEnd(e: TouchEvent) {
  if (e.changedTouches.length !== 1 || imageZoom.value > 1) return
  const kind = driveStore.activePreview?.kind
  if (kind !== 'image' && kind !== 'video') return
  const dx = e.changedTouches[0].clientX - swipeStartX
  const dy = e.changedTouches[0].clientY - swipeStartY
  if (Math.abs(dx) > 64 && Math.abs(dx) > Math.abs(dy) * 1.5) {
    if (dx < 0 && hasNext.value) void openSibling(1)
    else if (dx > 0 && hasPrev.value) void openSibling(-1)
  }
}

async function requestClosePreview() {
  if (saving.value) return
  const payload = driveStore.activePreview
  if (payload?.kind === 'text' && payload.editable && draftText.value !== (payload.text ?? '')) {
    const ok = await dialog.confirm({
      title: '放棄尚未儲存的變更？',
      message: '您對此文字檔案所做的修改尚未儲存，關閉將會遺失變更。',
      confirmText: '放棄並關閉',
      cancelText: '繼續編輯',
    })
    if (!ok) return
  }
  driveStore.closePreview()
}

async function handleShare() {
  if (!driveStore.activePreview) return
  try {
    const res = await driveStore.shareItem(driveStore.activePreview.file)
    showToast(res.mode === 'clipboard' ? '分享連結已複製到剪貼簿' : '已開啟系統分享')
  } catch (err) {
    showToast(err instanceof Error ? err.message : '建立分享失敗')
  }
}
</script>

<template>
  <!-- 預覽票券載入中遮罩 -->
  <div
    v-if="driveStore.previewLoading"
    class="fixed inset-0 z-50 flex flex-col items-center justify-center gap-3 bg-slate-950/85 text-white"
  >
    <RotateCw class="w-7 h-7 animate-spin text-blue-400" />
    <p class="text-sm text-slate-200">正在準備檔案預覽...</p>
  </div>

  <div
    v-else-if="driveStore.activePreview"
    class="fixed inset-0 z-50 flex flex-col bg-slate-950 text-white"
  >
    <!-- 頂部工具列 -->
    <header class="safe-top flex items-center justify-between gap-2 px-4 py-3 border-b border-white/10">
      <button
        type="button"
        class="p-2 -ml-2 rounded-full hover:bg-white/10"
        aria-label="關閉預覽"
        @click="requestClosePreview"
      >
        <X class="w-5 h-5" />
      </button>
      <div class="min-w-0 flex-1">
        <p class="text-sm font-semibold truncate">{{ driveStore.activePreview.file.name }}</p>
        <p class="text-xs text-slate-400">{{ formatBytes(driveStore.activePreview.file.size_bytes) }}</p>
      </div>
      <div class="flex items-center gap-1">
        <button
          v-if="driveStore.activePreview.kind === 'text' && driveStore.activePreview.editable"
          type="button"
          class="inline-flex items-center gap-1 px-3 py-1.5 rounded-lg bg-blue-600 text-xs font-medium disabled:opacity-50"
          :disabled="saving"
          @click="handleSaveText"
        >
          <Save class="w-3.5 h-3.5" />
          {{ saving ? '儲存中' : '儲存' }}
        </button>
        <button type="button" class="p-2 rounded-full hover:bg-white/10" aria-label="分享" @click="handleShare">
          <Share2 class="w-5 h-5" />
        </button>
        <button type="button" class="p-2 rounded-full hover:bg-white/10" aria-label="下載" @click="handleDownload">
          <Download class="w-5 h-5" />
        </button>
      </div>
    </header>

    <div v-if="toast" class="bg-blue-600/90 text-xs text-center py-1.5 px-3">{{ toast }}</div>

    <!-- 主預覽區 -->
    <div
      class="relative flex-1 overflow-auto flex items-center justify-center p-4"
      @touchstart.passive="onPreviewTouchStart"
      @touchend.passive="onPreviewTouchEnd"
    >
      <!-- 左右切換同目錄上下檔 -->
      <button
        v-if="hasPrev && (driveStore.activePreview.kind === 'image' || driveStore.activePreview.kind === 'video')"
        type="button"
        class="fixed left-2 top-1/2 -translate-y-1/2 z-10 p-2 rounded-full bg-black/50 text-white/90"
        aria-label="上一個檔案"
        @click="openSibling(-1)"
      >
        <ChevronLeft class="w-5 h-5" />
      </button>
      <button
        v-if="hasNext && (driveStore.activePreview.kind === 'image' || driveStore.activePreview.kind === 'video')"
        type="button"
        class="fixed right-2 top-1/2 -translate-y-1/2 z-10 p-2 rounded-full bg-black/50 text-white/90"
        aria-label="下一個檔案"
        @click="openSibling(1)"
      >
        <ChevronRight class="w-5 h-5" />
      </button>

      <!-- 圖片預覽（支援縮放、旋轉與原生原圖備援） -->
      <div v-if="driveStore.activePreview.kind === 'image'" class="w-full h-full flex flex-col items-center justify-center gap-3">
        <div v-if="mediaLoading && !mediaError" class="flex items-center gap-2 text-xs text-slate-400">
          <RotateCw class="w-4 h-4 animate-spin" /> 圖片載入中...
        </div>
        <div v-if="imageSrc && !mediaError" class="flex-1 w-full overflow-auto flex items-center justify-center">
          <img
            :src="imageSrc"
            :alt="driveStore.activePreview.file.name"
            class="max-h-full max-w-full object-contain transition-transform duration-150"
            :style="{ transform: `scale(${imageZoom}) rotate(${imageRotation}deg)` }"
            @load="handleImageLoad"
            @error="handleImageError"
          />
        </div>
        <div v-if="!mediaError" class="safe-bottom flex items-center gap-2 bg-slate-900/90 rounded-full px-3 py-1.5 border border-white/10">
          <button type="button" class="p-1.5 rounded-full hover:bg-white/10" aria-label="縮小" @click="zoomOut">
            <ZoomOut class="w-4 h-4" />
          </button>
          <span class="text-xs font-mono min-w-10 text-center">{{ Math.round(imageZoom * 100) }}%</span>
          <button type="button" class="p-1.5 rounded-full hover:bg-white/10" aria-label="放大" @click="zoomIn">
            <ZoomIn class="w-4 h-4" />
          </button>
          <button type="button" class="p-1.5 rounded-full hover:bg-white/10" aria-label="旋轉 90 度" @click="rotateImage">
            <RotateCw class="w-4 h-4" />
          </button>
        </div>
        <div v-if="mediaError" class="max-w-sm text-center space-y-3 bg-slate-900 rounded-2xl p-5">
          <AlertCircle class="w-8 h-8 text-amber-400 mx-auto" />
          <p class="text-xs text-slate-300 leading-relaxed">{{ mediaError }}</p>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 text-xs font-medium"
            @click="handleDownload"
          >
            <Download class="w-3.5 h-3.5" /> 下載圖片
          </button>
        </div>
      </div>

      <!-- 影片應用內直接串流播放（含倍速 + 應用內原生全螢幕播放器） -->
      <div v-else-if="driveStore.activePreview.kind === 'video' && driveStore.activePreview.url" class="w-full flex flex-col items-center gap-3">
        <video
          v-if="!mediaError"
          ref="videoRef"
          :src="driveStore.activePreview.url"
          controls
          playsinline
          autoplay
          preload="auto"
          class="max-h-[68vh] w-full rounded-xl bg-black"
          @loadeddata="mediaLoading = false"
          @error="handleVideoError"
        />
        <div v-if="mediaError" class="max-w-sm text-center space-y-3 bg-slate-900 rounded-2xl p-5">
          <AlertCircle class="w-8 h-8 text-amber-400 mx-auto" />
          <p class="text-xs text-slate-300 leading-relaxed">{{ mediaError }}</p>
        </div>
        <div class="flex flex-wrap items-center justify-center gap-2">
          <button
            v-if="!mediaError"
            type="button"
            class="px-3 py-2 rounded-xl bg-slate-800 text-xs font-mono text-slate-200"
            @click="cyclePlaybackRate"
          >
            倍速 {{ playbackRate }}x
          </button>
          <button
            v-if="nativeTransfer.isAvailable()"
            type="button"
            class="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-blue-600 text-xs font-semibold text-white"
            @click="openInAppNativeVideo"
          >
            <Maximize2 class="w-3.5 h-3.5" /> 應用內原生全螢幕播放
          </button>
        </div>
      </div>

      <!-- 音訊應用內播放 -->
      <div
        v-else-if="driveStore.activePreview.kind === 'audio' && driveStore.activePreview.url"
        class="w-full max-w-md bg-slate-900 rounded-2xl p-6 space-y-4 text-center"
      >
        <p class="font-medium truncate">{{ driveStore.activePreview.file.name }}</p>
        <audio :src="driveStore.activePreview.url" controls autoplay class="w-full" @error="handleAudioError" />
        <p v-if="mediaError" class="text-xs text-amber-400">{{ mediaError }}</p>
      </div>

      <!-- PDF 卡片 -->
      <div
        v-else-if="driveStore.activePreview.kind === 'pdf'"
        class="w-full max-w-sm bg-slate-900 rounded-2xl p-6 text-center space-y-4"
      >
        <div class="w-14 h-14 rounded-2xl bg-rose-500/20 text-rose-400 mx-auto flex items-center justify-center">
          <FileText class="w-7 h-7" />
        </div>
        <div>
          <p class="text-sm font-semibold break-all">{{ driveStore.activePreview.file.name }}</p>
          <p class="text-xs text-slate-400 mt-1">
            點擊下方按鈕開啟或下載 PDF 檔案。
          </p>
        </div>
        <div class="flex flex-col gap-2">
          <button
            type="button"
            class="w-full inline-flex items-center justify-center gap-1.5 py-2.5 rounded-xl bg-blue-600 text-sm font-semibold"
            @click="handleOpenExternal"
          >
            <ExternalLink class="w-4 h-4" /> 以系統 PDF 檢視器開啟
          </button>
          <button
            type="button"
            class="w-full inline-flex items-center justify-center gap-1.5 py-2.5 rounded-xl bg-slate-800 text-sm font-medium"
            @click="handleDownload"
          >
            <Download class="w-4 h-4" /> 下載至手機
          </button>
        </div>
      </div>

      <!-- 純文字／程式碼檢視與線上編輯 -->
      <div
        v-else-if="driveStore.activePreview.kind === 'text'"
        class="w-full h-full max-w-3xl flex flex-col gap-2"
      >
        <p v-if="driveStore.activePreview.truncated" class="text-xs text-amber-300">
          檔案超過 1 MiB，僅顯示前段唯讀預覽。
        </p>
        <textarea
          v-model="draftText"
          :readonly="!driveStore.activePreview.editable"
          class="flex-1 w-full rounded-xl bg-slate-900 border border-slate-700 p-3 font-mono text-xs leading-relaxed text-slate-100 focus:outline-none focus:border-blue-500"
        />
      </div>

      <!-- ZIP 免下載壓縮目錄檢視 -->
      <div
        v-else-if="driveStore.activePreview.kind === 'zip'"
        class="w-full max-w-lg self-start bg-slate-900 rounded-2xl p-4 space-y-3"
      >
        <div class="flex items-center gap-2 text-sm font-semibold text-slate-200">
          <FileArchive class="w-4 h-4 text-blue-400" />
          壓縮檔內容（共 {{ driveStore.activePreview.zipEntries?.length ?? 0 }} 項）
        </div>
        <ul class="divide-y divide-slate-800 text-xs">
          <li
            v-for="entry in driveStore.activePreview.zipEntries ?? []"
            :key="entry.name"
            class="py-2 flex items-center justify-between gap-2"
          >
            <span class="truncate text-slate-200">{{ entry.name }}</span>
            <span class="shrink-0 text-slate-400">
              {{ entry.is_dir ? '資料夾' : formatBytes(entry.uncompressed_size) }}
            </span>
          </li>
        </ul>
      </div>

      <!-- 其他不支援格式 -->
      <div v-else class="text-center space-y-3">
        <p class="text-sm text-slate-300">此檔案格式暫不支援直接預覽</p>
        <button
          type="button"
          class="px-4 py-2 rounded-xl bg-blue-600 text-sm font-medium"
          @click="handleDownload"
        >
          下載檔案
        </button>
      </div>
    </div>
  </div>
</template>
