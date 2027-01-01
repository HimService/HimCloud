<template>
  <div class="space-y-8">
    <!-- 頂部總覽標題與篩選列 -->
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-slate-900 dark:text-slate-100">硬碟空間</h1>
        <p class="text-sm text-slate-500 dark:text-slate-400 mt-1">
          依歸屬分類檢視您的個人硬碟與他人共用的空間，點擊任一張卡片即可進入瀏覽檔案。
        </p>
      </div>

      <div class="flex items-center gap-3 flex-wrap">
        <div
          v-if="writableDrives.length > 0"
          class="flex items-center gap-2"
        >
          <select
            v-if="writableDrives.length > 1"
            v-model="quickUploadDriveId"
            aria-label="快速上傳目標硬碟"
            class="px-3 py-2 text-xs rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 text-slate-700 dark:text-slate-200 focus:outline-none focus:ring-2 focus:ring-blue-500"
          >
            <option v-for="d in writableDrives" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
          <label
            class="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-xl bg-blue-600 hover:bg-blue-700 text-white text-xs font-medium cursor-pointer shadow-sm transition-colors"
            title="直接選擇檔案上傳至硬碟"
          >
            <Upload class="w-4 h-4" />
            <span>快速上傳</span>
            <input type="file" multiple class="hidden" @change="onQuickUploadChange" />
          </label>
        </div>

        <div class="flex items-center gap-2 text-xs text-slate-500 dark:text-slate-400 bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-xl px-3.5 py-2">
          <span>我的硬碟 <strong class="text-slate-800 dark:text-slate-100">{{ ownDrives.length }}</strong></span>
          <span class="text-slate-300 dark:text-slate-700">|</span>
          <span>與我共用 <strong class="text-purple-600 dark:text-purple-300">{{ sharedDrives.length }}</strong></span>
        </div>

        <div class="relative">
          <Search class="w-4 h-4 text-slate-400 absolute left-3 top-2.5" />
          <input
            v-model="filterQuery"
            type="text"
            placeholder="篩選硬碟、擁有者或節點..."
            class="pl-9 pr-8 py-2 text-sm rounded-xl border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 w-64 focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
          <button
            v-if="filterQuery"
            type="button"
            class="absolute right-2.5 top-2.5 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200"
            title="清除篩選"
            @click="filterQuery = ''"
          >
            <X class="w-4 h-4" />
          </button>
        </div>
      </div>
    </div>

    <!-- 分類一：我的硬碟 -->
    <section class="space-y-3.5">
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-2.5">
          <div class="w-7 h-7 rounded-lg bg-blue-100 dark:bg-blue-950/70 text-blue-600 dark:text-blue-300 flex items-center justify-center">
            <HardDrive class="w-4 h-4" />
          </div>
          <h2 class="text-base font-bold text-slate-800 dark:text-slate-100">我的硬碟</h2>
          <span class="px-2 py-0.5 text-xs font-semibold rounded-full bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300">
            {{ grouped.owned.length }}
          </span>
        </div>
        <span class="text-xs text-slate-400">可點擊卡片右上角鉛筆圖示自訂硬碟名稱，方便共用時辨識</span>
      </div>

      <div
        v-if="grouped.owned.length > 0"
        class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4"
      >
        <DriveCard
          v-for="d in grouped.owned"
          :key="d.id"
          :drive="d"
          :current-user-id="currentUserId"
          :is-system-admin="isSystemAdmin"
          @open="$emit('open', $event)"
          @rename="$emit('rename', $event)"
          @members="$emit('members', $event)"
        />
      </div>
      <div
        v-else
        class="p-8 rounded-2xl border border-dashed border-slate-200 dark:border-slate-800 text-center text-sm text-slate-400 bg-white/50 dark:bg-slate-900/40"
      >
        {{ filterQuery ? '沒有符合篩選條件的個人硬碟' : '目前尚未分配個人硬碟，請聯繫管理員建立。' }}
      </div>
    </section>

    <!-- 分類二：與我共用 -->
    <section class="space-y-3.5">
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-2.5">
          <div class="w-7 h-7 rounded-lg bg-purple-100 dark:bg-purple-950/70 text-purple-600 dark:text-purple-300 flex items-center justify-center">
            <Users class="w-4 h-4" />
          </div>
          <h2 class="text-base font-bold text-slate-800 dark:text-slate-100">與我共用</h2>
          <span class="px-2 py-0.5 text-xs font-semibold rounded-full bg-purple-50 dark:bg-purple-950/60 text-purple-700 dark:text-purple-300">
            {{ grouped.shared.length }}
          </span>
        </div>
        <span class="text-xs text-slate-400">他人分享給您的硬碟會標註擁有者帳號與您的存取權限</span>
      </div>

      <div
        v-if="grouped.shared.length > 0"
        class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4"
      >
        <DriveCard
          v-for="d in grouped.shared"
          :key="d.id"
          :drive="d"
          :current-user-id="currentUserId"
          :is-system-admin="isSystemAdmin"
          @open="$emit('open', $event)"
          @rename="$emit('rename', $event)"
          @members="$emit('members', $event)"
        />
      </div>
      <div
        v-else
        class="p-8 rounded-2xl border border-dashed border-slate-200 dark:border-slate-800 text-center text-sm text-slate-400 bg-white/50 dark:bg-slate-900/40"
      >
        {{ filterQuery ? '沒有符合篩選條件的共用硬碟' : '目前沒有他人與您共用的硬碟。' }}
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { HardDrive, Users, Search, X, Upload } from 'lucide-vue-next'
import type { Drive } from '@/api/client'
import DriveCard from '@/components/DriveCard.vue'
import { canWriteDrive, groupDrivesByCategory } from '@/utils/driveMeta'

const props = defineProps<{
  ownDrives: Drive[]
  sharedDrives: Drive[]
  currentUserId?: string
  isSystemAdmin?: boolean
}>()

const emit = defineEmits<{
  open: [drive: Drive]
  rename: [drive: Drive]
  members: [drive: Drive]
  'quick-upload': [payload: { drive: Drive; files: File[] }]
}>()

const filterQuery = ref('')

const grouped = computed(() =>
  groupDrivesByCategory(props.ownDrives, props.sharedDrives, props.currentUserId, filterQuery.value),
)

const writableDrives = computed(() => {
  const seen = new Set<string>()
  const list: Drive[] = []
  for (const d of [...props.ownDrives, ...props.sharedDrives]) {
    if (seen.has(d.id)) continue
    seen.add(d.id)
    if (canWriteDrive(d, props.currentUserId, props.isSystemAdmin)) {
      list.push(d)
    }
  }
  return list
})

const quickUploadDriveId = ref('')

watch(
  writableDrives,
  (list) => {
    if (!list.some((d) => d.id === quickUploadDriveId.value)) {
      quickUploadDriveId.value = list[0]?.id || ''
    }
  },
  { immediate: true },
)

function onQuickUploadChange(e: Event) {
  const input = e.target as HTMLInputElement | null
  const picked = input?.files ? Array.from(input.files) : []
  if (input) input.value = ''
  if (!picked.length) return
  const target = writableDrives.value.find((d) => d.id === quickUploadDriveId.value) || writableDrives.value[0]
  if (!target) return
  emit('quick-upload', { drive: target, files: picked })
}
</script>
