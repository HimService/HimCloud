<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted } from 'vue'
import {
  X,
  Download,
  ChevronLeft,
  ChevronRight,
  ZoomIn,
  ZoomOut,
  RotateCw,
  Pencil,
  Save,
  Loader2,
  FileArchive,
  Folder,
  FileText,
  Music,
  FileQuestion,
} from 'lucide-vue-next'
import { desktopAPI, formatBytes, type FileItem, type PreviewPayload } from '../api/bridge'
import { useDesktopStore } from '../stores/desktop'
import VideoPlayer from './VideoPlayer.vue'

const props = defineProps<{
  file: FileItem
  hasPrev: boolean
  hasNext: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'prev'): void
  (e: 'next'): void
  (e: 'saved'): void
}>()

const store = useDesktopStore()
const loading = ref(false)
const errorMsg = ref('')
const preview = ref<PreviewPayload | null>(null)

// 圖片控制狀態
const zoom = ref(1)
const rotation = ref(0)

// 純文字編輯狀態
const editing = ref(false)
const editText = ref('')
const saving = ref(false)

async function loadPreview(item: FileItem) {
  loading.value = true
  errorMsg.value = ''
  preview.value = null
  zoom.value = 1
  rotation.value = 0
  editing.value = false
  try {
    const data = await desktopAPI.getFilePreview(item)
    preview.value = data
    editText.value = data.text ?? ''
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.file.id,
  () => loadPreview(props.file),
  { immediate: true },
)

async function saveText() {
  if (!preview.value || saving.value) return
  saving.value = true
  try {
    const updated = await desktopAPI.saveTextFileContent(props.file.id, editText.value)
    preview.value.text = editText.value
    if (updated?.version_count) {
      preview.value.file.version_count = updated.version_count
    }
    editing.value = false
    store.notify('已儲存文字變更並建立新歷史版本', 'success')
    emit('saved')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  } finally {
    saving.value = false
  }
}

async function triggerDownload() {
  try {
    await desktopAPI.enqueueDownloadFile(props.file.drive_id, props.file.id, props.file.name, props.file.size_bytes)
    store.notify(`已加入背景下載佇列：${props.file.name}`, 'success')
  } catch (err: any) {
    store.notify(err?.message || String(err), 'error')
  }
}

function requestClose() {
  if (saving.value) return
  if (editing.value && preview.value && editText.value !== (preview.value.text ?? '')) {
    if (!window.confirm('您有尚未儲存的文字變更，確定要放棄並關閉預覽嗎？')) {
      return
    }
  }
  emit('close')
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.preventDefault()
    requestClose()
    return
  }
  if (editing.value && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    saveText()
    return
  }
  if (editing.value) return
  if (e.key === 'ArrowLeft' && props.hasPrev) {
    e.preventDefault()
    emit('prev')
  } else if (e.key === 'ArrowRight' && props.hasNext) {
    e.preventDefault()
    emit('next')
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown))
</script>

<template>
  <div
    class="fixed inset-x-0 top-11 bottom-0 z-40 flex flex-col bg-slate-950/92 backdrop-blur-sm text-slate-100"
    @click.self="requestClose"
  >
    <!-- 頂部預覽工具列 -->
    <header class="h-12 shrink-0 px-4 border-b border-slate-800 bg-slate-900/95 flex items-center justify-between gap-4">
      <div class="min-w-0 flex items-center gap-3">
        <span class="text-sm font-semibold truncate">{{ props.file.name }}</span>
        <span class="text-[11px] text-slate-400 shrink-0">
          {{ formatBytes(props.file.size_bytes) }}
          <template v-if="preview?.file.version_count"> · v{{ preview.file.version_count }}</template>
        </span>
      </div>

      <div class="flex items-center gap-1.5 shrink-0">
        <!-- 圖片縮放與旋轉控制 -->
        <template v-if="preview?.kind === 'image'">
          <button
            @click="zoom = Math.max(0.25, +(zoom - 0.25).toFixed(2))"
            class="p-1.5 rounded-lg hover:bg-slate-800 text-slate-300"
            title="縮小"
          >
            <ZoomOut class="w-4 h-4" />
          </button>
          <button
            @click="zoom = 1; rotation = 0"
            class="px-2 py-1 rounded-lg hover:bg-slate-800 text-xs text-slate-300"
            title="重設大小"
          >
            {{ Math.round(zoom * 100) }}%
          </button>
          <button
            @click="zoom = Math.min(4, +(zoom + 0.25).toFixed(2))"
            class="p-1.5 rounded-lg hover:bg-slate-800 text-slate-300"
            title="放大"
          >
            <ZoomIn class="w-4 h-4" />
          </button>
          <button
            @click="rotation = (rotation + 90) % 360"
            class="p-1.5 rounded-lg hover:bg-slate-800 text-slate-300"
            title="旋轉 90°"
          >
            <RotateCw class="w-4 h-4" />
          </button>
          <span class="mx-1 h-4 w-px bg-slate-700" />
        </template>

        <!-- 純文字線上編輯切換 -->
        <template v-if="preview?.kind === 'text' && preview.editable">
          <button
            v-if="!editing"
            @click="editing = true"
            class="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium flex items-center gap-1.5"
          >
            <Pencil class="w-3.5 h-3.5" /> 線上編輯
          </button>
          <template v-else>
            <button
              @click="editing = false; editText = preview.text || ''"
              class="px-2.5 py-1.5 rounded-lg hover:bg-slate-800 text-xs text-slate-300"
            >
              取消
            </button>
            <button
              @click="saveText"
              :disabled="saving"
              class="px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-60 text-xs font-semibold flex items-center gap-1.5"
            >
              <Loader2 v-if="saving" class="w-3.5 h-3.5 animate-spin" />
              <Save v-else class="w-3.5 h-3.5" /> 儲存新版本 (Ctrl+S)
            </button>
          </template>
          <span class="mx-1 h-4 w-px bg-slate-700" />
        </template>

        <button
          @click="triggerDownload"
          class="px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium flex items-center gap-1.5"
        >
          <Download class="w-3.5 h-3.5" /> 下載
        </button>

        <button
          @click="emit('close')"
          class="p-1.5 rounded-lg hover:bg-slate-800 text-slate-300 ml-1"
          title="關閉預覽 (Esc)"
        >
          <X class="w-4 h-4" />
        </button>
      </div>
    </header>

    <!-- 中央預覽主區 -->
    <div class="flex-1 min-h-0 relative flex items-center justify-center overflow-hidden p-4">
      <!-- 左右切換按鈕 -->
      <button
        v-if="props.hasPrev && !editing"
        @click="emit('prev')"
        class="absolute left-4 z-20 p-2.5 rounded-full bg-slate-900/80 hover:bg-slate-800 border border-slate-700 text-white shadow-lg transition"
        title="上一個檔案 (←)"
      >
        <ChevronLeft class="w-5 h-5" />
      </button>
      <button
        v-if="props.hasNext && !editing"
        @click="emit('next')"
        class="absolute right-4 z-20 p-2.5 rounded-full bg-slate-900/80 hover:bg-slate-800 border border-slate-700 text-white shadow-lg transition"
        title="下一個檔案 (→)"
      >
        <ChevronRight class="w-5 h-5" />
      </button>

      <!-- 載入中 -->
      <div v-if="loading" class="flex flex-col items-center gap-3 text-slate-300">
        <Loader2 class="w-8 h-8 animate-spin text-blue-400" />
        <span class="text-xs">正在載入預覽內容...</span>
      </div>

      <!-- 錯誤訊息 -->
      <div v-else-if="errorMsg" class="max-w-md p-6 rounded-2xl bg-slate-900 border border-red-900/70 text-center space-y-3">
        <div class="text-sm font-semibold text-red-400">無法載入預覽</div>
        <div class="text-xs text-slate-300">{{ errorMsg }}</div>
        <button
          @click="triggerDownload"
          class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-xs font-semibold"
        >
          改為直接下載
        </button>
      </div>

      <!-- 1. 圖片預覽 -->
      <div
        v-else-if="preview?.kind === 'image' && preview.url"
        class="w-full h-full flex items-center justify-center overflow-auto"
      >
        <img
          :src="preview.url"
          :alt="props.file.name"
          class="max-w-full max-h-full object-contain transition-transform duration-150 rounded shadow-2xl"
          :style="{ transform: `scale(${zoom}) rotate(${rotation}deg)` }"
        />
      </div>

      <!-- 2. 應用程式專屬影片播放器（支援 Range 206 串流、倍速、畫中畫、全螢幕） -->
      <VideoPlayer
        v-else-if="preview?.kind === 'video' && preview.url"
        :src="preview.url"
        :title="props.file.name"
      />

      <!-- 3. 音訊播放預覽 -->
      <div
        v-else-if="preview?.kind === 'audio' && preview.url"
        class="w-full max-w-md p-8 rounded-2xl bg-slate-900 border border-slate-800 shadow-2xl flex flex-col items-center gap-5"
      >
        <div class="w-20 h-20 rounded-2xl bg-blue-600/20 text-blue-400 flex items-center justify-center">
          <Music class="w-10 h-10" />
        </div>
        <div class="text-sm font-semibold text-center break-all">{{ props.file.name }}</div>
        <audio :src="preview.url" controls autoplay class="w-full" />
      </div>

      <!-- 4. PDF 內嵌預覽 -->
      <iframe
        v-else-if="preview?.kind === 'pdf' && preview.url"
        :src="preview.url"
        class="w-full h-full max-w-5xl rounded-xl bg-white shadow-2xl border border-slate-700"
      />

      <!-- 5. 純文字／程式碼預覽與線上編輯 -->
      <div
        v-else-if="preview?.kind === 'text'"
        class="w-full h-full max-w-5xl rounded-xl bg-slate-900 border border-slate-800 flex flex-col overflow-hidden shadow-2xl"
      >
        <div
          v-if="preview.truncated"
          class="px-4 py-2 text-[11px] bg-amber-950/60 text-amber-300 border-b border-amber-900/60"
        >
          檔案超過 2 MiB，僅顯示前段預覽內容（完整內容請下載檢視）。
        </div>
        <textarea
          v-if="editing"
          v-model="editText"
          class="flex-1 w-full p-4 bg-slate-950 text-slate-100 font-mono text-xs leading-relaxed outline-none resize-none select-text"
          spellcheck="false"
        />
        <pre
          v-else
          class="flex-1 overflow-auto p-4 font-mono text-xs leading-relaxed text-slate-200 whitespace-pre-wrap break-words select-text"
        >{{ preview.text }}</pre>
      </div>

      <!-- 6. ZIP 壓縮檔免下載目錄預覽 -->
      <div
        v-else-if="preview?.kind === 'zip'"
        class="w-full h-full max-w-4xl rounded-xl bg-slate-900 border border-slate-800 flex flex-col overflow-hidden shadow-2xl"
      >
        <div class="px-4 py-3 border-b border-slate-800 flex items-center justify-between text-xs">
          <span class="font-semibold flex items-center gap-2">
            <FileArchive class="w-4 h-4 text-amber-400" /> 壓縮檔內容清單（共 {{ preview.zip_entries?.length || 0 }} 項）
          </span>
          <span class="text-slate-400">免下載即可檢視內部結構</span>
        </div>
        <div class="flex-1 overflow-y-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead class="sticky top-0 bg-slate-900 text-[11px] text-slate-400 border-b border-slate-800">
              <tr>
                <th class="py-2 px-4">路徑名稱</th>
                <th class="py-2 px-4 w-28">原始大小</th>
                <th class="py-2 px-4 w-28">壓縮後</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="(entry, idx) in preview.zip_entries" :key="idx" class="hover:bg-slate-800/50">
                <td class="py-2 px-4 flex items-center gap-2">
                  <Folder v-if="entry.is_dir" class="w-3.5 h-3.5 text-amber-400 shrink-0" />
                  <FileText v-else class="w-3.5 h-3.5 text-blue-400 shrink-0" />
                  <span class="font-mono truncate">{{ entry.name }}</span>
                </td>
                <td class="py-2 px-4 text-slate-400">{{ entry.is_dir ? '—' : formatBytes(entry.uncompressed_size) }}</td>
                <td class="py-2 px-4 text-slate-400">{{ entry.is_dir ? '—' : formatBytes(entry.compressed_size) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 7. 不支援直接預覽的檔案類型 -->
      <div
        v-else-if="preview"
        class="max-w-md p-8 rounded-2xl bg-slate-900 border border-slate-800 text-center space-y-4 shadow-2xl"
      >
        <FileQuestion class="w-12 h-12 mx-auto text-slate-500" />
        <div>
          <div class="text-sm font-semibold">此檔案格式暫不支援直接預覽</div>
          <div class="text-xs text-slate-400 mt-1">
            {{ props.file.mime_type || '二進位檔案' }} · {{ formatBytes(props.file.size_bytes) }}
          </div>
        </div>
        <button
          @click="triggerDownload"
          class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-xs font-semibold inline-flex items-center gap-1.5"
        >
          <Download class="w-3.5 h-3.5" /> 下載至本機檢視
        </button>
      </div>
    </div>
  </div>
</template>
