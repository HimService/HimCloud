<template>
  <div
    role="button"
    tabindex="0"
    class="group relative flex flex-col justify-between p-5 rounded-2xl border bg-white dark:bg-slate-900 text-left transition-all cursor-pointer focus:outline-none focus:ring-2 focus:ring-blue-500"
    :class="
      own
        ? 'border-slate-200 dark:border-slate-800 hover:border-blue-400 dark:hover:border-blue-500 hover:shadow-md'
        : 'border-purple-200/80 dark:border-purple-900/70 hover:border-purple-400 dark:hover:border-purple-500 hover:shadow-md'
    "
    @click="$emit('open', drive)"
    @keydown.enter.prevent="$emit('open', drive)"
    @keydown.space.prevent="$emit('open', drive)"
  >
    <!-- 頂部：圖示、名稱、快捷操作 -->
    <div class="flex items-start justify-between gap-3">
      <div class="flex items-start gap-3.5 min-w-0">
        <div
          class="w-11 h-11 rounded-xl flex items-center justify-center shrink-0 transition-transform group-hover:scale-105"
          :class="
            own
              ? 'bg-blue-50 text-blue-600 dark:bg-blue-950/70 dark:text-blue-300'
              : 'bg-purple-50 text-purple-600 dark:bg-purple-950/70 dark:text-purple-300'
          "
        >
          <HardDrive v-if="own" class="w-5 h-5" />
          <Users v-else class="w-5 h-5" />
        </div>

        <div class="min-w-0">
          <h3 class="font-bold text-base text-slate-900 dark:text-slate-100 truncate group-hover:text-blue-600 dark:group-hover:text-blue-400 transition-colors">
            {{ drive.name }}
          </h3>
          <div class="mt-1 flex items-center gap-1.5 flex-wrap text-xs">
            <template v-if="own">
              <span
                v-if="(drive.member_count || 0) > 0"
                class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full border bg-purple-50 text-purple-700 border-purple-200 dark:bg-purple-950/60 dark:text-purple-300 dark:border-purple-800 font-medium"
              >
                <Users class="w-3 h-3" /> 已共用 {{ drive.member_count }} 人
              </span>
              <span
                v-else
                class="inline-flex items-center px-2 py-0.5 rounded-full border bg-slate-50 text-slate-500 border-slate-200 dark:bg-slate-800/70 dark:text-slate-400 dark:border-slate-700"
              >
                私人空間
              </span>
            </template>
            <template v-else>
              <span class="font-medium text-purple-700 dark:text-purple-300">
                來自 {{ ownerDisplay }}
              </span>
              <span
                class="inline-flex items-center px-2 py-0.5 rounded-full border font-medium"
                :class="roleBadgeClass"
              >
                {{ roleLabel }}
              </span>
            </template>
          </div>
          <!-- 開發者模式：直接在卡片上複製硬碟 ID，免去到設定頁查找 -->
          <DevCopyChip v-if="devMode" class="mt-2" label="ID" :value="drive.id" />
        </div>
      </div>

      <!-- 擁有者／管理員快捷操作按鈕（阻止事件冒泡避免直接進入硬碟） -->
      <div v-if="canManage && !readonlyCard" class="flex items-center gap-1 shrink-0" @click.stop>
        <button
          type="button"
          class="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
          title="重新命名硬碟"
          @click="$emit('rename', drive)"
        >
          <Pencil class="w-4 h-4" />
        </button>
        <button
          type="button"
          class="p-1.5 rounded-lg text-slate-400 hover:text-purple-600 dark:hover:text-purple-300 hover:bg-purple-50 dark:hover:bg-purple-950/40 transition-colors"
          title="管理共用成員"
          @click="$emit('members', drive)"
        >
          <UserPlus class="w-4 h-4" />
        </button>
      </div>
    </div>

    <!-- 中段：節點資訊與容量進度條 -->
    <div class="mt-5 space-y-2">
      <div class="flex items-center justify-between text-xs text-slate-500 dark:text-slate-400">
        <span class="inline-flex items-center gap-1.5 font-mono">
          <Server class="w-3.5 h-3.5 text-slate-400" />
          {{ drive.node_name || 'Local' }}
        </span>
        <span>
          {{ formatBytes(drive.used_bytes) }} / {{ formatBytes(drive.quota_bytes) }}
          <span class="ml-1 font-semibold text-slate-600 dark:text-slate-300">({{ usagePercent }}%)</span>
        </span>
      </div>

      <UsageBar capacity label="硬碟使用率" :value="drive.used_bytes" :max="drive.quota_bytes"/>
    </div>

    <!-- 底部進入提示 -->
    <div v-if="!own" class="mt-3 flex justify-between gap-2 text-xs text-slate-500 dark:text-slate-400">
      <span class="inline-flex items-center gap-1"><Users class="size-3.5"/>共用成員 {{drive.member_count||0}} 人</span>
      <span>剩餘 {{formatBytes(Math.max(0,drive.quota_bytes-drive.used_bytes-(drive.trash_bytes||0)-(drive.version_bytes||0)-(drive.reserved_bytes||0)))}}</span>
    </div>
    <div class="mt-4 pt-3 border-t border-slate-100 dark:border-slate-800/80 flex items-center justify-between text-xs">
      <span class="text-slate-400">
        {{ own ? '點擊進入管理檔案' : '點擊瀏覽共用檔案' }}
      </span>
      <span
        class="inline-flex items-center gap-1 font-medium transition-transform group-hover:translate-x-0.5"
        :class="own ? 'text-blue-600 dark:text-blue-400' : 'text-purple-600 dark:text-purple-400'"
      >
        開啟 <ChevronRight class="w-3.5 h-3.5" />
      </span>
    </div>
  </div>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import DevCopyChip from '@/components/dev/DevCopyChip.vue'
import { useDeveloperMode } from '@/composables/useDeveloperMode'
import { computed } from 'vue'
import { HardDrive, Users, Server, Pencil, UserPlus, ChevronRight } from 'lucide-vue-next'
import { formatBytes, type Drive } from '@/api/client'
import {
  canManageDrive,
  driveOwnerDisplay,
  driveRoleBadgeClass,
  driveRoleLabel,
  driveUsagePercent,
  getDriveAccessRole,
  isOwnDrive,
} from '@/utils/driveMeta'

const props = defineProps<{
  drive: Drive
  currentUserId?: string
  isSystemAdmin?: boolean
  readonlyCard?: boolean
}>()

defineEmits<{
  open: [drive: Drive]
  rename: [drive: Drive]
  members: [drive: Drive]
}>()

const own = computed(() => isOwnDrive(props.drive, props.currentUserId))
const role = computed(() => getDriveAccessRole(props.drive, props.currentUserId))
const roleLabel = computed(() => driveRoleLabel(role.value))
const roleBadgeClass = computed(() => driveRoleBadgeClass(role.value))
const ownerDisplay = computed(() => driveOwnerDisplay(props.drive))
const canManage = computed(() => canManageDrive(props.drive, props.currentUserId, props.isSystemAdmin))
const usagePercent = computed(() => driveUsagePercent(props.drive))
const { enabled: devMode } = useDeveloperMode()


</script>
