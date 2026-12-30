<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, Copy, Link2, Lock, RefreshCw, Share2, Trash2 } from 'lucide-vue-next'
import type { ShareRecord } from '@/domain/models'
import { useDialogStore } from '@/stores/dialogStore'
import { useSessionStore } from '@/stores/sessionStore'
import { formatDateTime } from '@/utils/format'

const router = useRouter()
const session = useSessionStore()
const dialog = useDialogStore()

const shares = ref<ShareRecord[]>([])
const loading = ref(false)
const errorMsg = ref('')
const toastMsg = ref('')

function showToast(msg: string) {
  toastMsg.value = msg
  setTimeout(() => {
    if (toastMsg.value === msg) toastMsg.value = ''
  }, 2600)
}

function buildShareUrl(token: string): string {
  const base = session.activeServer?.baseUrl ?? ''
  return `${base}/s/${token}`
}

async function loadShares() {
  loading.value = true
  errorMsg.value = ''
  try {
    shares.value = await session.getClient().listMyShares()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '無法讀取分享清單'
  } finally {
    loading.value = false
  }
}

async function handleShare(item: ShareRecord) {
  const url = buildShareUrl(item.token)
  const mode = await session.bridge.share.shareLink(item.file_name || 'MyCloud 分享', url)
  showToast(mode === 'clipboard' ? '連結已複製到剪貼簿' : '已開啟系統分享')
}

async function handleCopy(item: ShareRecord) {
  const url = buildShareUrl(item.token)
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(url)
    showToast('分享連結已複製')
  } else {
    await handleShare(item)
  }
}

async function handleRevoke(item: ShareRecord) {
  const ok = await dialog.confirm({
    title: '撤銷公開分享',
    message: `確定要撤銷「${item.file_name || item.token}」的公開分享連結嗎？撤銷後原連結將立即失效。`,
    confirmText: '確認撤銷',
    danger: true,
  })
  if (!ok) return
  try {
    await session.getClient().revokeShare(item.id)
    showToast('已撤銷公開分享連結')
    await loadShares()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '撤銷失敗'
  }
}

onMounted(() => {
  void loadShares()
})
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-4">
    <header class="flex items-center justify-between gap-2 pt-2">
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="p-2 -ml-2 rounded-xl hover:bg-slate-200/70 dark:hover:bg-slate-800"
          aria-label="返回"
          @click="router.back()"
        >
          <ArrowLeft class="w-5 h-5" />
        </button>
        <h1 class="text-lg font-bold">我的分享管理</h1>
      </div>
      <button
        type="button"
        class="p-2 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800"
        aria-label="重新整理"
        @click="loadShares"
      >
        <RefreshCw class="w-4 h-4" :class="loading ? 'animate-spin' : ''" />
      </button>
    </header>

    <div v-if="toastMsg" class="rounded-xl bg-slate-900 dark:bg-blue-600 text-white text-xs py-2 px-3 text-center">
      {{ toastMsg }}
    </div>
    <div v-if="errorMsg" class="rounded-xl bg-red-50 dark:bg-red-950/40 text-red-600 dark:text-red-400 text-xs p-3">
      {{ errorMsg }}
    </div>

    <div v-if="loading && shares.length === 0" class="py-12 text-center text-xs text-slate-400">載入中...</div>
    <div v-else-if="shares.length === 0" class="py-12 text-center text-xs text-slate-400">
      目前沒有任何有效公開分享連結，可至「檔案」頁對檔案建立分享。
    </div>

    <ul v-else class="space-y-2.5">
      <li
        v-for="item in shares"
        :key="item.id"
        class="rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 p-4 space-y-2.5"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="flex items-center gap-1.5">
              <Link2 class="w-4 h-4 text-blue-500 shrink-0" />
              <p class="text-sm font-semibold truncate">{{ item.file_name || item.file_id }}</p>
              <Lock v-if="item.has_password" class="w-3.5 h-3.5 text-amber-500 shrink-0" />
            </div>
            <p class="text-[11px] text-slate-400 truncate mt-1 font-mono">{{ buildShareUrl(item.token) }}</p>
          </div>
        </div>

        <div class="flex flex-wrap gap-2 text-[11px] text-slate-500">
          <span>建立：{{ formatDateTime(item.created_at) }}</span>
          <span v-if="item.expires_at">· 到期：{{ formatDateTime(item.expires_at) }}</span>
          <span v-if="item.max_downloads">
            · 下載：{{ item.download_count ?? 0 }} / {{ item.max_downloads }}
          </span>
        </div>

        <div class="flex items-center gap-2 pt-1">
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-2 rounded-xl bg-blue-50 dark:bg-blue-950/50 text-blue-600 dark:text-blue-300 text-xs font-semibold"
            @click="handleShare(item)"
          >
            <Share2 class="w-3.5 h-3.5" /> 分享
          </button>
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-2 rounded-xl bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 text-xs font-medium"
            @click="handleCopy(item)"
          >
            <Copy class="w-3.5 h-3.5" /> 複製
          </button>
          <button
            type="button"
            class="px-3 py-2 rounded-xl bg-red-50 dark:bg-red-950/40 text-red-600 dark:text-red-400 text-xs font-medium inline-flex items-center gap-1"
            @click="handleRevoke(item)"
          >
            <Trash2 class="w-3.5 h-3.5" /> 撤銷
          </button>
        </div>
      </li>
    </ul>
  </div>
</template>
