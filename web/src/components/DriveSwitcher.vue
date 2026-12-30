<template>
  <div ref="rootRef" class="relative">
    <!-- 觸發按鈕：即使在收合狀態也一眼可辨識是個人硬碟還是他人共用硬碟 -->
    <button
      type="button"
      class="inline-flex items-center gap-2.5 px-3.5 py-2 rounded-xl border text-sm font-semibold transition-colors max-w-[340px]"
      :class="
        currentIsOwn
          ? 'border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 hover:bg-slate-50 dark:hover:bg-slate-800 text-slate-900 dark:text-slate-100'
          : 'border-purple-300 dark:border-purple-800 bg-purple-50/60 dark:bg-purple-950/40 hover:bg-purple-50 dark:hover:bg-purple-950/60 text-slate-900 dark:text-slate-100'
      "
      :aria-expanded="open"
      @click="open = !open"
    >
      <HardDrive v-if="currentIsOwn" class="w-4 h-4 text-blue-600 dark:text-blue-400 shrink-0" />
      <Users v-else class="w-4 h-4 text-purple-600 dark:text-purple-400 shrink-0" />

      <span class="truncate">{{ currentDrive?.name || '選擇硬碟' }}</span>

      <span
        v-if="currentDrive && !currentIsOwn"
        class="text-xs font-medium text-purple-700 dark:text-purple-300 shrink-0"
      >
        · {{ driveOwnerDisplay(currentDrive) }}
      </span>
      <span
        v-else-if="currentDrive"
        class="text-xs font-normal text-slate-400 shrink-0 hidden sm:inline"
      >
        ({{ currentDrive.node_name || 'Local' }})
      </span>

      <ChevronDown class="w-4 h-4 text-slate-400 shrink-0 transition-transform" :class="open ? 'rotate-180' : ''" />
    </button>

    <!-- 分組下拉選單 -->
    <div
      v-if="open"
      class="absolute left-0 mt-2 w-80 max-w-[90vw] rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-700 shadow-xl z-40 overflow-hidden"
    >
      <div class="max-h-96 overflow-y-auto p-2 space-y-2">
        <!-- 分組：我的硬碟 -->
        <div v-if="grouped.owned.length > 0">
          <div class="px-2.5 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400 flex items-center gap-1.5">
            <HardDrive class="w-3.5 h-3.5 text-blue-500" />
            <span>我的硬碟 ({{ grouped.owned.length }})</span>
          </div>
          <div class="space-y-0.5">
            <button
              v-for="d in grouped.owned"
              :key="d.id"
              type="button"
              class="w-full px-2.5 py-2 rounded-xl text-left flex items-center justify-between gap-2 transition-colors"
              :class="
                d.id === selectedDriveId
                  ? 'bg-blue-50 dark:bg-blue-950/60 text-blue-700 dark:text-blue-200'
                  : 'hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-200'
              "
              @click="selectDrive(d.id)"
            >
              <div class="min-w-0">
                <div class="text-sm font-semibold truncate">{{ d.name }}</div>
                <div class="text-xs text-slate-400 flex items-center gap-1.5 mt-0.5">
                  <span class="font-mono">{{ d.node_name || 'Local' }}</span>
                  <span v-if="(d.member_count || 0) > 0" class="text-purple-600 dark:text-purple-300">
                    · 已共用 {{ d.member_count }} 人
                  </span>
                </div>
              </div>
              <Check v-if="d.id === selectedDriveId" class="w-4 h-4 text-blue-600 dark:text-blue-400 shrink-0" />
            </button>
          </div>
        </div>

        <!-- 分組：與我共用 -->
        <div v-if="grouped.shared.length > 0" class="pt-1 border-t border-slate-100 dark:border-slate-800">
          <div class="px-2.5 py-1.5 text-[11px] font-semibold uppercase tracking-wider text-purple-500 dark:text-purple-400 flex items-center gap-1.5">
            <Users class="w-3.5 h-3.5" />
            <span>與我共用 ({{ grouped.shared.length }})</span>
          </div>
          <div class="space-y-0.5">
            <button
              v-for="d in grouped.shared"
              :key="d.id"
              type="button"
              class="w-full px-2.5 py-2 rounded-xl text-left flex items-center justify-between gap-2 transition-colors"
              :class="
                d.id === selectedDriveId
                  ? 'bg-purple-50 dark:bg-purple-950/60 text-purple-700 dark:text-purple-200'
                  : 'hover:bg-slate-100 dark:hover:bg-slate-800 text-slate-700 dark:text-slate-200'
              "
              @click="selectDrive(d.id)"
            >
              <div class="min-w-0">
                <div class="flex items-center gap-1.5">
                  <span class="text-sm font-semibold truncate">{{ d.name }}</span>
                  <span
                    class="px-1.5 py-0.2 rounded-full border text-[10px] font-medium shrink-0"
                    :class="driveRoleBadgeClass(d.access_role)"
                  >
                    {{ driveRoleLabel(d.access_role) }}
                  </span>
                </div>
                <div class="text-xs text-slate-400 flex items-center gap-1.5 mt-0.5">
                  <span class="text-purple-600 dark:text-purple-300 font-medium">來自 {{ driveOwnerDisplay(d) }}</span>
                  <span>·</span>
                  <span class="font-mono">{{ d.node_name || 'Local' }}</span>
                </div>
              </div>
              <Check v-if="d.id === selectedDriveId" class="w-4 h-4 text-purple-600 dark:text-purple-400 shrink-0" />
            </button>
          </div>
        </div>
      </div>

      <!-- 底部返回卡片總覽捷徑 -->
      <div class="p-1.5 border-t border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-950/40">
        <button
          type="button"
          class="w-full px-2.5 py-2 rounded-xl text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 flex items-center justify-center gap-1.5 transition-colors"
          @click="goOverview"
        >
          <LayoutGrid class="w-3.5 h-3.5" />
          <span>檢視所有硬碟總覽</span>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { HardDrive, Users, ChevronDown, Check, LayoutGrid } from 'lucide-vue-next'
import type { Drive } from '@/api/client'
import {
  driveOwnerDisplay,
  driveRoleBadgeClass,
  driveRoleLabel,
  groupDrivesByCategory,
  isOwnDrive,
} from '@/utils/driveMeta'

const props = defineProps<{
  ownDrives: Drive[]
  sharedDrives: Drive[]
  selectedDriveId: string
  currentUserId?: string
}>()

const emit = defineEmits<{
  select: [driveId: string]
  overview: []
}>()

const open = ref(false)
const rootRef = ref<HTMLElement | null>(null)

const grouped = computed(() =>
  groupDrivesByCategory(props.ownDrives, props.sharedDrives, props.currentUserId),
)

const currentDrive = computed(
  () =>
    grouped.value.owned.find((d) => d.id === props.selectedDriveId) ||
    grouped.value.shared.find((d) => d.id === props.selectedDriveId) ||
    null,
)

const currentIsOwn = computed(() => isOwnDrive(currentDrive.value, props.currentUserId))

function selectDrive(driveId: string) {
  open.value = false
  if (driveId !== props.selectedDriveId) {
    emit('select', driveId)
  }
}

function goOverview() {
  open.value = false
  emit('overview')
}

function handleOutsideClick(e: MouseEvent) {
  if (!open.value || !rootRef.value) return
  if (!rootRef.value.contains(e.target as Node)) {
    open.value = false
  }
}

function handleEscape(e: KeyboardEvent) {
  if (e.key === 'Escape' && open.value) {
    open.value = false
  }
}

onMounted(() => {
  window.addEventListener('click', handleOutsideClick)
  window.addEventListener('keydown', handleEscape)
})

onUnmounted(() => {
  window.removeEventListener('click', handleOutsideClick)
  window.removeEventListener('keydown', handleEscape)
})
</script>
