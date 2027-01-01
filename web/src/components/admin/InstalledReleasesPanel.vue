<template>
  <div class="pt-3 border-t border-slate-200 dark:border-slate-800 space-y-3">
    <!-- 區塊標題與快速回滾／清理操作列 -->
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="text-sm font-semibold text-slate-800 dark:text-slate-100 flex items-center gap-2 min-w-0">
        <RotateCcw class="size-4 text-amber-600 shrink-0" />
        <span class="truncate">已安裝本機版本與一鍵回滾</span>
        <span
          v-if="releases.length > 0"
          class="px-2 py-0.5 text-[11px] font-medium rounded-full bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300 shrink-0 tabular-nums"
        >
          共 {{ releases.length }} 個
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          v-if="prunableCount > 0"
          type="button"
          class="px-3 py-1.5 text-xs font-medium rounded-lg border border-rose-200 dark:border-rose-900/70 text-rose-600 dark:text-rose-300 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-50 inline-flex items-center gap-1.5 whitespace-nowrap transition-colors"
          :disabled="isBusy || pruning || Boolean(deletingTag)"
          @click="$emit('prune-releases', DEFAULT_PRUNE_KEEP_COUNT)"
        >
          <Trash2 class="size-3.5 shrink-0" />
          {{ pruning ? '清理中...' : `清理舊版（可清 ${prunableCount} 個）` }}
        </button>

        <button
          v-if="previousReleaseTag"
          type="button"
          class="px-3 py-1.5 text-xs font-medium rounded-lg bg-amber-600 hover:bg-amber-700 text-white disabled:opacity-50 whitespace-nowrap transition-colors"
          :disabled="isBusy || pruning"
          @click="$emit('rollback', previousReleaseTag, false)"
        >
          一鍵回滾上一版 ({{ previousReleaseTag }})
        </button>

        <button
          v-if="overlayActive"
          type="button"
          class="px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50 whitespace-nowrap transition-colors"
          :disabled="isBusy || pruning"
          @click="$emit('rollback', '', true)"
        >
          還原為映像檔原始版本
        </button>
      </div>
    </div>

    <!-- 版本過多時自動顯示搜尋篩選列 -->
    <div
      v-if="showSearchBar"
      class="flex flex-wrap items-center justify-between gap-2"
    >
      <div class="relative flex-1 min-w-[200px] max-w-xs">
        <Search class="size-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="searchQuery"
          type="search"
          placeholder="搜尋本機版本號（例如 main-fc733aa）..."
          class="w-full pl-8 pr-3 py-1.5 text-xs rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-slate-800 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-blue-500/40"
        />
      </div>
      <div class="text-xs text-slate-500 dark:text-slate-400 tabular-nums">
        <template v-if="searchQuery.trim()">
          符合 {{ filteredReleases.length }} / {{ releases.length }} 個版本
        </template>
        <template v-else>
          每次更新後自動保留最新 {{ DEFAULT_PRUNE_KEEP_COUNT }} 版（永遠保護使用中與上一版）
        </template>
      </div>
    </div>

    <!-- 固定最大高度與分頁的本機版本清單，防止大量版本撐爆頁面 -->
    <div
      v-if="releases.length > 0"
      class="border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden bg-white dark:bg-slate-900"
    >
      <div
        v-if="paginated.items.length > 0"
        class="divide-y divide-slate-200 dark:divide-slate-800 max-h-80 overflow-y-auto"
      >
        <div
          v-for="item in paginated.items"
          :key="item.tag_name"
          class="p-3 flex items-center justify-between gap-3 text-xs hover:bg-slate-50/70 dark:hover:bg-slate-800/40 transition-colors"
        >
          <div class="min-w-0 flex-1 flex items-center gap-2 flex-wrap">
            <span
              class="font-mono font-semibold text-slate-900 dark:text-white truncate max-w-[220px] sm:max-w-[300px]"
              :title="item.tag_name"
            >
              {{ item.tag_name }}
            </span>
            <span
              v-if="item.is_current"
              class="px-2 py-0.5 rounded-full bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300 shrink-0"
            >
              使用中
            </span>
            <span
              v-if="item.is_previous"
              class="px-2 py-0.5 rounded-full bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300 shrink-0"
            >
              上一版
            </span>
            <span class="text-slate-400 whitespace-nowrap">
              安裝於 {{ formatTime(item.installed_at) }}
            </span>
            <span
              v-if="item.size_bytes && item.size_bytes > 0"
              class="text-slate-400 whitespace-nowrap tabular-nums"
            >
              · {{ formatBytes(item.size_bytes) }}
            </span>
          </div>

          <div v-if="!item.is_current" class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              class="px-3 py-1 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50 whitespace-nowrap transition-colors"
              :disabled="isBusy || pruning || deletingTag === item.tag_name"
              @click="$emit('rollback', item.tag_name, false)"
            >
              切換至此版
            </button>
            <button
              type="button"
              class="p-1.5 rounded-lg border border-slate-200 dark:border-slate-700 text-slate-500 hover:text-rose-600 hover:border-rose-300 dark:hover:border-rose-800 hover:bg-rose-50 dark:hover:bg-rose-950/40 disabled:opacity-50 transition-colors"
              :disabled="isBusy || pruning || Boolean(deletingTag)"
              :title="`刪除本機版本 ${item.tag_name}`"
              :aria-label="`刪除本機版本 ${item.tag_name}`"
              @click="$emit('delete-release', item.tag_name)"
            >
              <Trash2 class="size-3.5" />
            </button>
          </div>
        </div>
      </div>

      <div v-else class="p-4 text-center text-xs text-slate-400">
        找不到符合「{{ searchQuery }}」的本機版本。
      </div>

      <!-- 分頁控制列（超過單頁筆數時顯示） -->
      <div
        v-if="paginated.totalPages > 1"
        class="px-3 py-2 border-t border-slate-200 dark:border-slate-800 bg-slate-50/80 dark:bg-slate-800/40 flex flex-wrap items-center justify-between gap-2 text-xs text-slate-500 dark:text-slate-400"
      >
        <span class="tabular-nums">
          顯示第 {{ paginated.startIndex }}–{{ paginated.endIndex }} 筆，共 {{ paginated.totalItems }} 筆
        </span>
        <div class="flex items-center gap-1.5">
          <button
            type="button"
            class="px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 inline-flex items-center gap-1 transition-colors"
            :disabled="paginated.page <= 1"
            @click="currentPage = paginated.page - 1"
          >
            <ChevronLeft class="size-3.5" />
            上一頁
          </button>
          <span class="px-2 font-medium text-slate-700 dark:text-slate-200 tabular-nums">
            {{ paginated.page }} / {{ paginated.totalPages }}
          </span>
          <button
            type="button"
            class="px-2.5 py-1 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-40 inline-flex items-center gap-1 transition-colors"
            :disabled="paginated.page >= paginated.totalPages"
            @click="currentPage = paginated.page + 1"
          >
            下一頁
            <ChevronRight class="size-3.5" />
          </button>
        </div>
      </div>
    </div>

    <p v-else class="text-xs text-slate-400">
      目前尚無透過後台下載的本機更新版本（正執行容器映像內建版本）。
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight, RotateCcw, Search, Trash2 } from 'lucide-vue-next'
import { formatBytes } from '@/api/client'
import {
  DEFAULT_PRUNE_KEEP_COUNT,
  INSTALLED_RELEASES_PAGE_SIZE,
  INSTALLED_RELEASES_SEARCH_THRESHOLD,
  countPrunableReleases,
  filterInstalledReleases,
  paginateItems,
  sortInstalledReleases,
  type InstalledReleaseItem,
} from '@/utils/releaseList'

const props = defineProps<{
  releases: InstalledReleaseItem[]
  previousReleaseTag: string
  overlayActive: boolean
  isBusy: boolean
  deletingTag: string
  pruning: boolean
}>()

defineEmits<{
  (e: 'rollback', tagName: string, restoreBaseImage: boolean): void
  (e: 'delete-release', tagName: string): void
  (e: 'prune-releases', keepCount: number): void
}>()

const searchQuery = ref('')
const currentPage = ref(1)

const sortedReleases = computed(() => sortInstalledReleases(props.releases))
const filteredReleases = computed(() => filterInstalledReleases(sortedReleases.value, searchQuery.value))
const paginated = computed(() =>
  paginateItems(filteredReleases.value, currentPage.value, INSTALLED_RELEASES_PAGE_SIZE),
)
const showSearchBar = computed(
  () => props.releases.length > INSTALLED_RELEASES_SEARCH_THRESHOLD || searchQuery.value.trim().length > 0,
)
const prunableCount = computed(() => countPrunableReleases(props.releases, DEFAULT_PRUNE_KEEP_COUNT))

// 搜尋關鍵字變動時回到第 1 頁，避免停留在空白頁碼
watch(searchQuery, () => {
  currentPage.value = 1
})

// 當清單刪除後總頁數縮減，自動同步修正目前頁碼
watch(
  () => paginated.value.page,
  (clampedPage) => {
    if (currentPage.value !== clampedPage) {
      currentPage.value = clampedPage
    }
  },
)

function formatTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-TW', { hour12: false })
}
</script>
