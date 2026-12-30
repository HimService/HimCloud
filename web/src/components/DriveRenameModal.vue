<template>
  <div
    v-if="drive"
    class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4"
    @click.self="$emit('close')"
  >
    <div class="bg-white dark:bg-slate-900 rounded-2xl max-w-md w-full p-6 space-y-4 shadow-xl border border-slate-200 dark:border-slate-800">
      <div class="flex items-center justify-between gap-2">
        <h3 class="font-bold text-base">重新命名硬碟</h3>
        <button
          type="button"
          class="text-xs px-2.5 py-1 rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
          @click="$emit('close')"
        >
          關閉
        </button>
      </div>

      <p class="text-xs text-slate-500 dark:text-slate-400">
        設定具辨識度的硬碟名稱（例如「家庭相簿」、「專案資料」），讓您與共用成員都能一目了然。
      </p>

      <form class="space-y-3" @submit.prevent="submit">
        <div>
          <div class="flex items-center justify-between text-xs font-medium mb-1">
            <label for="drive-rename-input">硬碟名稱</label>
            <span class="text-slate-400">{{ trimmedLength }} / {{ MAX_DRIVE_NAME_LENGTH }}</span>
          </div>
          <input
            id="drive-rename-input"
            ref="inputRef"
            v-model="nameInput"
            type="text"
            :maxlength="MAX_DRIVE_NAME_LENGTH"
            placeholder="輸入硬碟名稱..."
            class="w-full px-3 py-2 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>

        <p v-if="errorMsg" class="text-xs text-rose-600 font-medium">{{ errorMsg }}</p>

        <div class="flex justify-end gap-2 pt-1">
          <button
            type="button"
            class="px-4 py-2 text-xs rounded-xl border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
            @click="$emit('close')"
          >
            取消
          </button>
          <button
            type="submit"
            :disabled="submitting"
            class="px-4 py-2 text-xs rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium"
          >
            {{ submitting ? '儲存中...' : '儲存名稱' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { apiRequest, type Drive } from '@/api/client'
import { MAX_DRIVE_NAME_LENGTH } from '@/utils/driveMeta'

const props = defineProps<{
  drive: Drive | null
}>()

const emit = defineEmits<{
  close: []
  renamed: [drive: Drive]
}>()

const nameInput = ref('')
const errorMsg = ref('')
const submitting = ref(false)
const inputRef = ref<HTMLInputElement | null>(null)

const trimmedLength = computed(() => nameInput.value.trim().length)

watch(
  () => props.drive,
  async (val) => {
    errorMsg.value = ''
    if (val) {
      nameInput.value = val.name
      await nextTick()
      inputRef.value?.focus()
      inputRef.value?.select()
    }
  },
  { immediate: true },
)

async function submit() {
  if (!props.drive || submitting.value) return
  const nextName = nameInput.value.trim()
  if (!nextName) {
    errorMsg.value = '硬碟名稱不可為空'
    return
  }
  if (nextName.length > MAX_DRIVE_NAME_LENGTH) {
    errorMsg.value = `硬碟名稱不可超過 ${MAX_DRIVE_NAME_LENGTH} 個字元`
    return
  }
  if (nextName === props.drive.name) {
    emit('close')
    return
  }

  submitting.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ drive: Drive }>(`/api/v1/drives/${props.drive.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name: nextName }),
    })
    emit('renamed', res.drive)
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '重新命名硬碟失敗'
  } finally {
    submitting.value = false
  }
}
</script>
