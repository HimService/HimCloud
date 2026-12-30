<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import {
  Play,
  Pause,
  Volume2,
  Volume1,
  VolumeX,
  Maximize,
  Minimize,
  PictureInPicture2,
  RotateCcw,
  RotateCw,
  Loader2,
  Gauge,
} from 'lucide-vue-next'

const props = defineProps<{
  src: string
  title?: string
}>()

const containerRef = ref<HTMLElement | null>(null)
const videoRef = ref<HTMLVideoElement | null>(null)
const progressRef = ref<HTMLElement | null>(null)

const isPlaying = ref(false)
const isBuffering = ref(true)
const currentTime = ref(0)
const duration = ref(0)
const bufferedPercent = ref(0)
const volume = ref(0.85)
const muted = ref(false)
const playbackRate = ref(1)
const showSpeedMenu = ref(false)
const isFullscreen = ref(false)
const controlsVisible = ref(true)
const hoverPercent = ref<number | null>(null)

const speedOptions = [0.5, 0.75, 1, 1.25, 1.5, 2]
let hideTimer: number | null = null

const progressPercent = computed(() => {
  if (!duration.value || duration.value <= 0) return 0
  return Math.min(100, Math.max(0, (currentTime.value / duration.value) * 100))
})

const hoverTimeLabel = computed(() => {
  if (hoverPercent.value === null || !duration.value) return ''
  return formatTime((hoverPercent.value / 100) * duration.value)
})

function formatTime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) return '00:00'
  const total = Math.floor(sec)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`
}

function wakeControls() {
  controlsVisible.value = true
  if (hideTimer !== null) window.clearTimeout(hideTimer)
  if (isPlaying.value) {
    hideTimer = window.setTimeout(() => {
      if (isPlaying.value && !showSpeedMenu.value) {
        controlsVisible.value = false
      }
    }, 2600)
  }
}

function togglePlay() {
  const v = videoRef.value
  if (!v) return
  if (v.paused) {
    void v.play()
  } else {
    v.pause()
  }
  wakeControls()
}

function seekBy(deltaSec: number) {
  const v = videoRef.value
  if (!v || !duration.value) return
  v.currentTime = Math.min(duration.value, Math.max(0, v.currentTime + deltaSec))
  wakeControls()
}

function seekToEvent(e: MouseEvent) {
  const bar = progressRef.value
  const v = videoRef.value
  if (!bar || !v || !duration.value) return
  const rect = bar.getBoundingClientRect()
  const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width))
  v.currentTime = ratio * duration.value
  wakeControls()
}

function onProgressHover(e: MouseEvent) {
  const bar = progressRef.value
  if (!bar) return
  const rect = bar.getBoundingClientRect()
  hoverPercent.value = Math.min(100, Math.max(0, ((e.clientX - rect.left) / rect.width) * 100))
}

function onVolumeChange(e: Event) {
  const v = videoRef.value
  const val = Number((e.target as HTMLInputElement).value)
  volume.value = val
  if (v) {
    v.volume = val
    v.muted = val === 0
    muted.value = v.muted
  }
}

function toggleMute() {
  const v = videoRef.value
  if (!v) return
  v.muted = !v.muted
  muted.value = v.muted
}

function setSpeed(rate: number) {
  const v = videoRef.value
  playbackRate.value = rate
  if (v) v.playbackRate = rate
  showSpeedMenu.value = false
}

async function togglePiP() {
  const v = videoRef.value
  if (!v || !document.pictureInPictureEnabled) return
  try {
    if (document.pictureInPictureElement) {
      await document.exitPictureInPicture()
    } else {
      await v.requestPictureInPicture()
    }
  } catch {
    // 略過不支援環境的例外
  }
}

async function toggleFullscreen() {
  const el = containerRef.value
  if (!el) return
  try {
    if (!document.fullscreenElement) {
      await el.requestFullscreen()
    } else {
      await document.exitFullscreen()
    }
  } catch {
    // 略過全螢幕切換例外
  }
}

function onTimeUpdate() {
  const v = videoRef.value
  if (!v) return
  currentTime.value = v.currentTime
  if (v.buffered.length > 0 && duration.value > 0) {
    bufferedPercent.value = Math.min(100, (v.buffered.end(v.buffered.length - 1) / duration.value) * 100)
  }
}

function onLoadedMetadata() {
  const v = videoRef.value
  if (!v) return
  duration.value = v.duration || 0
  v.volume = volume.value
  v.playbackRate = playbackRate.value
  isBuffering.value = false
}

function onFullscreenChange() {
  isFullscreen.value = !!document.fullscreenElement
}

function onKeyDown(e: KeyboardEvent) {
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return

  switch (e.code) {
    case 'Space':
    case 'KeyK':
      e.preventDefault()
      e.stopPropagation()
      togglePlay()
      break
    case 'KeyJ':
      e.preventDefault()
      seekBy(-10)
      break
    case 'KeyL':
      e.preventDefault()
      seekBy(10)
      break
    case 'KeyM':
      e.preventDefault()
      toggleMute()
      break
    case 'KeyF':
      e.preventDefault()
      void toggleFullscreen()
      break
  }
}

onMounted(() => {
  document.addEventListener('fullscreenchange', onFullscreenChange)
  window.addEventListener('keydown', onKeyDown)
  wakeControls()
})

onUnmounted(() => {
  if (hideTimer !== null) window.clearTimeout(hideTimer)
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  window.removeEventListener('keydown', onKeyDown)
})
</script>

<template>
  <div
    ref="containerRef"
    @mousemove="wakeControls"
    @mouseleave="isPlaying && (controlsVisible = false)"
    class="relative w-full h-full max-w-6xl max-h-full rounded-2xl overflow-hidden bg-black shadow-2xl border border-slate-800/80 flex items-center justify-center group"
  >
    <video
      ref="videoRef"
      :src="props.src"
      autoplay
      playsinline
      @click="togglePlay"
      @dblclick="toggleFullscreen"
      @play="isPlaying = true; isBuffering = false; wakeControls()"
      @pause="isPlaying = false; controlsVisible = true"
      @waiting="isBuffering = true"
      @playing="isBuffering = false"
      @canplay="isBuffering = false"
      @timeupdate="onTimeUpdate"
      @loadedmetadata="onLoadedMetadata"
      class="w-full h-full object-contain cursor-pointer"
    />

    <!-- 中央緩衝指示器 -->
    <div
      v-if="isBuffering"
      class="absolute inset-0 flex items-center justify-center pointer-events-none bg-black/25"
    >
      <div class="p-4 rounded-2xl bg-slate-900/80 backdrop-blur-md border border-white/10">
        <Loader2 class="w-8 h-8 text-blue-400 animate-spin" />
      </div>
    </div>

    <!-- 暫停時中央大播放按鈕 -->
    <button
      v-else-if="!isPlaying"
      @click="togglePlay"
      class="absolute z-10 w-16 h-16 rounded-full bg-blue-600/90 hover:bg-blue-500 text-white shadow-2xl flex items-center justify-center transition transform hover:scale-105"
      title="播放 (Space)"
    >
      <Play class="w-7 h-7 ml-1 fill-white" />
    </button>

    <!-- 頂部漸層標題列（僅全螢幕或滑鼠移入時顯示） -->
    <div
      :class="[
        'absolute top-0 inset-x-0 px-5 pt-3 pb-8 bg-gradient-to-b from-black/75 to-transparent pointer-events-none transition-opacity duration-200',
        controlsVisible ? 'opacity-100' : 'opacity-0',
      ]"
    >
      <div class="text-xs font-medium text-white/90 truncate">{{ props.title }}</div>
    </div>

    <!-- 底部應用程式專屬毛玻璃控制列 -->
    <div
      :class="[
        'absolute bottom-0 inset-x-0 px-4 pt-10 pb-3.5 bg-gradient-to-t from-black/90 via-black/55 to-transparent transition-opacity duration-200',
        controlsVisible ? 'opacity-100' : 'opacity-0 pointer-events-none',
      ]"
      @click.stop
    >
      <!-- 自訂互動進度條 -->
      <div
        ref="progressRef"
        @click="seekToEvent"
        @mousemove="onProgressHover"
        @mouseleave="hoverPercent = null"
        class="relative h-4 flex items-center cursor-pointer group/bar mb-1.5"
      >
        <!-- 懸停時間氣泡 -->
        <div
          v-if="hoverPercent !== null"
          :style="{ left: hoverPercent + '%' }"
          class="absolute -top-7 -translate-x-1/2 px-2 py-0.5 rounded bg-slate-900/95 border border-white/15 text-[10px] font-mono text-white pointer-events-none shadow"
        >
          {{ hoverTimeLabel }}
        </div>

        <div class="w-full h-1.5 group-hover/bar:h-2 rounded-full bg-white/20 overflow-hidden transition-all relative">
          <!-- 緩衝進度 -->
          <div
            class="absolute inset-y-0 left-0 bg-white/35 rounded-full"
            :style="{ width: bufferedPercent + '%' }"
          />
          <!-- 播放進度 -->
          <div
            class="absolute inset-y-0 left-0 bg-gradient-to-r from-blue-500 to-sky-400 rounded-full"
            :style="{ width: progressPercent + '%' }"
          />
        </div>
        <!-- 進度圓點 -->
        <div
          class="w-3.5 h-3.5 rounded-full bg-white shadow-md absolute -translate-x-1/2 scale-0 group-hover/bar:scale-100 transition-transform"
          :style="{ left: progressPercent + '%' }"
        />
      </div>

      <!-- 下方操作按鈕區 -->
      <div class="flex items-center justify-between gap-3 text-white">
        <div class="flex items-center gap-1.5">
          <button
            @click="togglePlay"
            class="p-2 rounded-lg hover:bg-white/15 transition"
            :title="isPlaying ? '暫停 (Space)' : '播放 (Space)'"
          >
            <Pause v-if="isPlaying" class="w-4 h-4 fill-white" />
            <Play v-else class="w-4 h-4 fill-white" />
          </button>

          <button
            @click="seekBy(-10)"
            class="p-1.5 rounded-lg hover:bg-white/15 transition text-white/85 hover:text-white"
            title="倒轉 10 秒 (J)"
          >
            <RotateCcw class="w-4 h-4" />
          </button>
          <button
            @click="seekBy(10)"
            class="p-1.5 rounded-lg hover:bg-white/15 transition text-white/85 hover:text-white"
            title="快轉 10 秒 (L)"
          >
            <RotateCw class="w-4 h-4" />
          </button>

          <!-- 音量控制 -->
          <div class="flex items-center gap-1.5 ml-1">
            <button
              @click="toggleMute"
              class="p-1.5 rounded-lg hover:bg-white/15 transition"
              title="靜音切換 (M)"
            >
              <VolumeX v-if="muted || volume === 0" class="w-4 h-4 text-slate-300" />
              <Volume1 v-else-if="volume < 0.5" class="w-4 h-4" />
              <Volume2 v-else class="w-4 h-4" />
            </button>
            <input
              type="range"
              min="0"
              max="1"
              step="0.05"
              :value="muted ? 0 : volume"
              @input="onVolumeChange"
              class="w-20 h-1 accent-blue-500 cursor-pointer"
            />
          </div>

          <!-- 時間顯示 -->
          <span class="ml-2 text-xs font-mono text-white/85">
            {{ formatTime(currentTime) }} <span class="text-white/45">/</span> {{ formatTime(duration) }}
          </span>
        </div>

        <!-- 右側倍速、畫中畫、全螢幕 -->
        <div class="flex items-center gap-1.5 relative">
          <div class="relative">
            <button
              @click="showSpeedMenu = !showSpeedMenu"
              class="px-2 py-1 rounded-lg hover:bg-white/15 text-xs font-medium flex items-center gap-1 transition"
              title="播放倍速"
            >
              <Gauge class="w-3.5 h-3.5" />
              {{ playbackRate }}x
            </button>
            <div
              v-if="showSpeedMenu"
              class="absolute right-0 bottom-9 w-24 rounded-xl bg-slate-900/95 backdrop-blur-md border border-white/15 shadow-2xl py-1 text-xs z-30"
            >
              <button
                v-for="r in speedOptions"
                :key="r"
                @click="setSpeed(r)"
                :class="[
                  'w-full px-3 py-1.5 text-left hover:bg-white/10 transition flex items-center justify-between',
                  playbackRate === r ? 'text-blue-400 font-semibold' : 'text-white/85',
                ]"
              >
                <span>{{ r }}x</span>
                <span v-if="playbackRate === r">✓</span>
              </button>
            </div>
          </div>

          <button
            @click="togglePiP"
            class="p-1.5 rounded-lg hover:bg-white/15 transition"
            title="畫中畫模式"
          >
            <PictureInPicture2 class="w-4 h-4" />
          </button>

          <button
            @click="toggleFullscreen"
            class="p-1.5 rounded-lg hover:bg-white/15 transition"
            title="全螢幕切換 (F)"
          >
            <Minimize v-if="isFullscreen" class="w-4 h-4" />
            <Maximize v-else class="w-4 h-4" />
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
