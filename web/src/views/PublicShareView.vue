<template>
  <div class="min-h-screen flex items-center justify-center p-4 bg-slate-100 dark:bg-slate-950">
    <!-- 尚未解鎖（密碼保護牆）：先顯示密碼輸入 UI，不洩漏任何檔案名稱與內容 -->
    <div
      v-if="locked"
      class="w-full max-w-md bg-white dark:bg-slate-900 rounded-2xl shadow-lg border border-slate-200 dark:border-slate-800 p-8 space-y-5"
    >
      <div class="flex items-center gap-3">
        <div class="w-11 h-11 rounded-xl bg-blue-600 text-white flex items-center justify-center">
          <Lock class="w-5 h-5" />
        </div>
        <div>
          <h1 class="text-lg font-bold">{{ brand.name }} · 受密碼保護的分享</h1>
          <p class="text-xs text-slate-500">請輸入分享密碼以檢視檔案內容</p>
        </div>
      </div>

      <form class="space-y-4" @submit.prevent="unlockShare">
        <div>
          <label class="block text-sm font-medium mb-1">分享密碼</label>
          <input
            v-model="password"
            type="password"
            required
            autofocus
            placeholder="請輸入密碼"
            class="w-full px-3.5 py-2.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>
        <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>
        <TurnstileWidget
          v-if="turnstileEnabled && turnstileSiteKey"
          ref="turnstileRef"
          v-model="turnstileToken"
          :site-key="turnstileSiteKey"
          @error="(m) => (errorMsg = m)"
        />
        <button
          type="submit"
          :disabled="unlocking"
          class="w-full py-2.5 px-4 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
        >
          {{ unlocking ? '驗證中...' : '解鎖並檢視檔案' }}
        </button>
      </form>
    </div>

    <!-- 已解鎖或無密碼分享：顯示檔案資訊、線上預覽與下載 -->
    <div
      v-else
      class="w-full max-w-3xl bg-white dark:bg-slate-900 rounded-2xl shadow-lg border border-slate-200 dark:border-slate-800 p-8 space-y-5"
    >
      <div class="flex items-center gap-3">
        <img v-if="brand.logo" :src="brand.logo" alt="" class="object-contain shrink-0 size-10" />
        <div v-else class="grid place-items-center bg-blue-600 text-white rounded-xl shrink-0 size-10">
          <Cloud class="w-5 h-5" />
        </div>
        <div>
          <h1 class="text-lg font-bold">{{ brand.name }} 檔案分享</h1>
          <p class="text-xs text-slate-500">透過短效簽名憑證安全線上預覽與下載</p>
        </div>
      </div>

      <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>

      <div v-if="share" class="space-y-4">
        <div class="p-4 rounded-xl bg-slate-50 dark:bg-slate-800/60 flex flex-wrap items-center justify-between gap-3">
          <div>
            <div class="font-semibold">{{ share.file_name || '分享檔案' }}</div>
            <div class="text-xs text-slate-500 mt-1">
              已下載 {{ share.download_count }} 次
              <span v-if="share.expires_at"> · 到期：{{ new Date(share.expires_at).toLocaleString('zh-TW') }}</span>
            </div>
          </div>
          <div class="flex items-center gap-2">
            <button
              v-if="share.allow_preview"
              type="button"
              class="px-4 py-2 rounded-lg border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30 text-sm font-medium"
              @click="openPreview"
            >
              線上預覽
            </button>
            <button
              v-if="share.allow_download"
              type="button"
              class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium"
              @click="download"
            >
              下載檔案
            </button>
          </div>
        </div>

        <!-- 內嵌預覽區 -->
        <div v-if="previewKind" class="rounded-xl border border-slate-200 dark:border-slate-800 p-4 bg-slate-950/5 dark:bg-slate-950 flex items-center justify-center">
          <img v-if="previewKind === 'image'" :src="previewUrl" class="max-h-[65vh] rounded-lg" />
          <video v-else-if="previewKind === 'video'" :src="previewUrl" controls class="max-h-[65vh] w-full rounded-lg" />
          <audio v-else-if="previewKind === 'audio'" :src="previewUrl" controls class="w-full" />
          <iframe v-else-if="previewKind === 'pdf'" :src="previewUrl" referrerpolicy="no-referrer" class="w-full h-[65vh] rounded-lg bg-white" />
          <div v-else-if="previewKind === 'zip'" class="w-full max-h-[60vh] overflow-auto bg-white dark:bg-slate-900 rounded-lg p-3 text-xs">
            <div class="font-semibold mb-2">ZIP 內容清單（共 {{ zipEntries.length }} 項）</div>
            <div v-for="e in zipEntries" :key="e.name" class="py-1 border-b border-slate-100 dark:border-slate-800 flex justify-between">
              <span class="font-mono">{{ e.name }}</span>
              <span class="text-slate-400">{{ e.is_dir ? '資料夾' : formatBytes(e.uncompressed_size) }}</span>
            </div>
          </div>
          <pre v-else-if="previewKind === 'text'" class="w-full text-xs font-mono whitespace-pre-wrap p-4 bg-slate-900 text-slate-100 rounded-lg overflow-auto max-h-[60vh]">{{ textContent }}</pre>
          <div v-else class="text-sm text-slate-500 py-8">此檔案格式暫不支援直接預覽，請點擊「下載檔案」。</div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { brand } from '@/branding'
import { ref, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { Cloud, Lock } from 'lucide-vue-next'
import { apiRequest, formatBytes, isSafeHttpUrl } from '@/api/client'
import TurnstileWidget from '@/components/TurnstileWidget.vue'

interface PublicShare {
  file_name: string
  has_password: boolean
  allow_preview: boolean
  allow_download: boolean
  download_count: number
  expires_at?: string
}

const route = useRoute()
const locked = ref(false)
const unlocking = ref(false)
const share = ref<PublicShare | null>(null)
const password = ref('')
const errorMsg = ref('')
const turnstileEnabled = ref(false)
const turnstileSiteKey = ref('')
const turnstileToken = ref('')
const turnstileRef = ref<InstanceType<typeof TurnstileWidget> | null>(null)

const previewKind = ref<'' | 'image' | 'video' | 'audio' | 'pdf' | 'zip' | 'text' | 'other'>('')
const previewUrl = ref('')
const textContent = ref('')
const zipEntries = ref<{ name: string; is_dir: boolean; uncompressed_size: number }[]>([])

onMounted(async () => {
  try {
    const featRes = await apiRequest<{
      features: {
        turnstile_enabled?: boolean
        turnstile_site_key?: string
        turnstile_protect_share?: boolean
      }
    }>('/api/v1/public/features')
    turnstileEnabled.value = Boolean(featRes.features.turnstile_enabled && featRes.features.turnstile_protect_share)
    turnstileSiteKey.value = featRes.features.turnstile_site_key || ''
  } catch {
    // 忽略公開功能開關讀取失敗
  }
  try {
    const shareToken = encodeURIComponent(String(route.params.token || ''))
    const res = await apiRequest<{ locked: boolean; share: PublicShare }>(
      `/api/v1/public/shares/${shareToken}`,
    )
    locked.value = !!res.locked
    if (!res.locked) {
      share.value = res.share
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '無法讀取分享資訊'
  }
})

async function unlockShare() {
  unlocking.value = true
  errorMsg.value = ''
  try {
    const shareToken = encodeURIComponent(String(route.params.token || ''))
    const res = await apiRequest<{ locked: boolean; share: PublicShare }>(
      `/api/v1/public/shares/${shareToken}/unlock`,
      {
        method: 'POST',
        body: JSON.stringify({
          password: password.value,
          turnstile_token: turnstileToken.value || undefined,
        }),
      },
    )
    locked.value = false
    share.value = res.share
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '密碼錯誤'
    turnstileRef.value?.reset()
  } finally {
    unlocking.value = false
  }
}

async function openPreview() {
  if (!share.value) return
  errorMsg.value = ''
  try {
    const name = share.value.file_name || ''
    const isMedia = /\.(mp4|webm|mov|mkv|mp3|wav|ogg|flac|m4a)$/i.test(name)
    const shareToken = encodeURIComponent(String(route.params.token || ''))
    const res = await apiRequest<{ url: string; zip_list_url: string; mime_type: string; file_name: string }>(
      `/api/v1/public/shares/${shareToken}/ticket`,
      {
        method: 'POST',
        body: JSON.stringify({ password: password.value, purpose: isMedia ? 'preview_media' : 'preview_image' }),
      },
    )

    const mime = res.mime_type || ''
    if (mime.startsWith('image/') || /\.(png|jpe?g|webp|gif|avif|svg)$/i.test(res.file_name)) {
      previewKind.value = 'image'
      previewUrl.value = res.url
    } else if (mime.startsWith('video/') || /\.(mp4|webm|mov|mkv)$/i.test(res.file_name)) {
      previewKind.value = 'video'
      previewUrl.value = res.url
    } else if (mime.startsWith('audio/') || /\.(mp3|wav|ogg|flac|m4a)$/i.test(res.file_name)) {
      previewKind.value = 'audio'
      previewUrl.value = res.url
    } else if (mime === 'application/pdf' || /\.pdf$/i.test(res.file_name)) {
      previewKind.value = 'pdf'
      previewUrl.value = res.url
    } else if (/\.zip$/i.test(res.file_name)) {
      previewKind.value = 'zip'
      const zResp = await fetch(res.zip_list_url)
      if (!zResp.ok) throw new Error(`無法讀取壓縮檔目錄（HTTP ${zResp.status}）`)
      const zRes = await zResp.json()
      zipEntries.value = zRes.entries || []
    } else if (
      mime.startsWith('text/') ||
      /\.(txt|md|json|ya?ml|toml|js|ts|go|py|lua|php|css|html|xml|log|properties|cfg)$/i.test(res.file_name)
    ) {
      previewKind.value = 'text'
      const txtResp = await fetch(res.url)
      if (!txtResp.ok) throw new Error(`無法載入文字內容（HTTP ${txtResp.status}）`)
      const txt = await txtResp.text()
      textContent.value = txt.slice(0, 300_000)
    } else {
      previewKind.value = 'other'
    }
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '預覽驗證失敗'
  }
}

async function download() {
  errorMsg.value = ''
  try {
    const shareToken = encodeURIComponent(String(route.params.token || ''))
    const res = await apiRequest<{ url: string }>(`/api/v1/public/shares/${shareToken}/ticket`, {
      method: 'POST',
      body: JSON.stringify({ password: password.value, purpose: 'download' }),
    })
    if (!isSafeHttpUrl(res.url)) {
      throw new Error('不安全的下載位址')
    }
    // 透過隱藏 <a> 標籤觸發下載，避免 Safari / iOS 封鎖非同步後的 window.open
    const link = document.createElement('a')
    link.href = res.url
    link.rel = 'noopener noreferrer'
    if (share.value?.file_name) {
      link.download = share.value.file_name
    }
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '下載驗證失敗'
  }
}
</script>
