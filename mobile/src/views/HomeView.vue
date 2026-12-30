<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  Activity,
  Clock,
  CloudDownload,
  HardDrive,
  Image as ImageIcon,
  Link2,
  Megaphone,
  RefreshCw,
  Star,
  Trash2,
  Users,
  X,
} from 'lucide-vue-next'
import type { AnnouncementItem, MonthlyUsage } from '@/domain/models'
import { useDriveStore } from '@/stores/driveStore'
import { useSessionStore } from '@/stores/sessionStore'
import { formatBytes } from '@/utils/format'

const router = useRouter()
const session = useSessionStore()
const driveStore = useDriveStore()

const announcements = ref<AnnouncementItem[]>([])
const monthlyUsage = ref<MonthlyUsage | null>(null)

const totalQuota = computed(() => {
  const limitGb = session.currentUser?.storage_limit_gb ?? 0
  if (limitGb > 0) return limitGb * 1024 * 1024 * 1024
  return session.drives.reduce((acc, d) => acc + (d.quota_bytes || 0), 0)
})

const totalUsed = computed(() => {
  if (session.currentUser && session.currentUser.storage_used_bytes > 0) {
    return session.currentUser.storage_used_bytes
  }
  return session.drives.reduce((acc, d) => acc + (d.used_bytes || 0), 0)
})

const usagePercent = computed(() => {
  if (totalQuota.value <= 0) return 0
  return Math.min(100, Math.round((totalUsed.value / totalQuota.value) * 100))
})

async function loadHomeExtras() {
  if (!session.isAuthenticated) return
  const client = session.getClient()
  const [annList, usage] = await Promise.all([
    client.listAnnouncements().catch(() => []),
    client.getMonthlyUsage().catch(() => null),
  ])
  announcements.value = annList
  monthlyUsage.value = usage
}

async function handleDismissAnnouncement(item: AnnouncementItem) {
  try {
    await session.getClient().dismissAnnouncement(item.id, item.revision)
    announcements.value = announcements.value.filter((a) => a.id !== item.id)
  } catch {
    announcements.value = announcements.value.filter((a) => a.id !== item.id)
  }
}

async function handleRefresh() {
  await session.refreshAccount()
  await loadHomeExtras()
}

async function openDrive(driveId: string) {
  await driveStore.openDrive(driveId)
  await router.push({ name: 'files' })
}

async function openSpecial(kind: 'recent' | 'starred' | 'trash') {
  await driveStore.openSpecial(kind)
  await router.push({ name: 'files' })
}

onMounted(async () => {
  if (session.drives.length === 0) {
    await session.refreshAccount()
  }
  await loadHomeExtras()
})
</script>

<template>
  <div class="safe-top max-w-lg w-full mx-auto px-4 pb-6 space-y-4">
    <!-- 頂部問候列 -->
    <header class="flex items-center justify-between pt-2">
      <div>
        <p class="text-xs text-slate-500 dark:text-slate-400">{{ session.activeServer?.name }}</p>
        <h1 class="text-xl font-bold tracking-tight">
          你好，{{ session.currentUser?.username || session.activeServer?.username }}
        </h1>
      </div>
      <button
        type="button"
        class="p-2.5 rounded-xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 text-slate-600 dark:text-slate-300"
        aria-label="重新整理"
        @click="handleRefresh"
      >
        <RefreshCw class="w-4 h-4" :class="session.loading ? 'animate-spin' : ''" />
      </button>
    </header>

    <!-- 系統公告橫幅 -->
    <section v-if="announcements.length > 0" class="space-y-2">
      <div
        v-for="ann in announcements"
        :key="ann.id"
        class="rounded-2xl bg-amber-50 dark:bg-amber-950/40 border border-amber-200 dark:border-amber-800 p-3.5 flex items-start gap-2.5"
      >
        <Megaphone class="w-4 h-4 text-amber-600 dark:text-amber-400 shrink-0 mt-0.5" />
        <div class="min-w-0 flex-1">
          <p class="text-xs font-bold text-amber-900 dark:text-amber-200">{{ ann.title }}</p>
          <p class="text-xs text-amber-800/90 dark:text-amber-300/90 mt-0.5 whitespace-pre-line">
            {{ ann.body }}
          </p>
        </div>
        <button
          type="button"
          class="p-1 text-amber-600/70 hover:text-amber-900"
          aria-label="關閉公告"
          @click="handleDismissAnnouncement(ann)"
        >
          <X class="w-4 h-4" />
        </button>
      </div>
    </section>

    <!-- 儲存配額與本月流量總覽卡 -->
    <section class="rounded-2xl bg-gradient-to-br from-blue-600 to-indigo-600 text-white p-5 shadow-md shadow-blue-600/20 space-y-2.5">
      <div class="flex items-baseline justify-between">
        <span class="text-xs font-medium text-blue-100">個人雲端空間使用量</span>
        <span class="text-lg font-bold">{{ usagePercent }}%</span>
      </div>
      <div class="h-2 rounded-full bg-white/25 overflow-hidden">
        <div class="h-full rounded-full bg-white transition-all" :style="{ width: `${usagePercent}%` }" />
      </div>
      <p class="text-xs text-blue-100">
        已使用 {{ formatBytes(totalUsed) }} / 總配額 {{ totalQuota > 0 ? formatBytes(totalQuota) : '無限制' }}
      </p>
      <div
        v-if="monthlyUsage"
        class="pt-2 border-t border-white/15 flex items-center justify-between text-[11px] text-blue-100"
      >
        <span class="inline-flex items-center gap-1"><Activity class="w-3.5 h-3.5" /> 本月流量</span>
        <span>上傳 {{ formatBytes(monthlyUsage.upload_bytes) }} · 下載 {{ formatBytes(monthlyUsage.download_bytes) }}</span>
      </div>
    </section>

    <!-- 六大快速功能捷徑 -->
    <section class="grid grid-cols-3 gap-2.5">
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="openSpecial('recent')"
      >
        <Clock class="w-5 h-5 text-blue-500" />
        <span>最近使用</span>
      </button>
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="openSpecial('starred')"
      >
        <Star class="w-5 h-5 text-amber-500" />
        <span>已加星號</span>
      </button>
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="router.push({ name: 'photos' })"
      >
        <ImageIcon class="w-5 h-5 text-emerald-500" />
        <span>相簿備份</span>
      </button>
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="router.push({ name: 'remote-downloads' })"
      >
        <CloudDownload class="w-5 h-5 text-cyan-500" />
        <span>離線下載</span>
      </button>
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="router.push({ name: 'shares' })"
      >
        <Link2 class="w-5 h-5 text-indigo-500" />
        <span>我的分享</span>
      </button>
      <button
        type="button"
        class="flex flex-col items-center gap-1.5 p-3 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 text-xs font-medium"
        @click="openSpecial('trash')"
      >
        <Trash2 class="w-5 h-5 text-rose-500" />
        <span>垃圾桶</span>
      </button>
    </section>

    <!-- 我的硬碟與共用硬碟 -->
    <section class="space-y-3">
      <h2 class="text-sm font-semibold text-slate-700 dark:text-slate-200">我的硬碟</h2>
      <div v-if="session.drives.length === 0" class="text-xs text-slate-500 py-6 text-center">
        目前尚無可用硬碟，請稍後重新整理或聯絡管理員分配硬碟。
      </div>
      <div v-else class="space-y-2.5">
        <button
          v-for="drive in session.drives"
          :key="drive.id"
          type="button"
          class="w-full text-left p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200/80 dark:border-slate-800 flex items-center gap-3.5 active:scale-[0.99] transition-transform"
          @click="openDrive(drive.id)"
        >
          <div
            class="w-11 h-11 rounded-xl flex items-center justify-center shrink-0"
            :class="
              drive.is_shared
                ? 'bg-violet-100 text-violet-600 dark:bg-violet-950/60 dark:text-violet-300'
                : 'bg-blue-100 text-blue-600 dark:bg-blue-950/60 dark:text-blue-300'
            "
          >
            <Users v-if="drive.is_shared" class="w-5 h-5" />
            <HardDrive v-else class="w-5 h-5" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between gap-2">
              <p class="text-sm font-semibold truncate">{{ drive.name }}</p>
              <span
                v-if="drive.is_shared"
                class="text-[10px] px-2 py-0.5 rounded-full bg-violet-100 dark:bg-violet-950 text-violet-700 dark:text-violet-300 font-medium"
              >
                共用
              </span>
            </div>
            <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
              {{ formatBytes(drive.used_bytes) }} /
              {{ drive.quota_bytes > 0 ? formatBytes(drive.quota_bytes) : '不限' }}
              <span v-if="drive.node_name"> · {{ drive.node_name }}</span>
            </p>
          </div>
        </button>
      </div>
    </section>
  </div>
</template>
