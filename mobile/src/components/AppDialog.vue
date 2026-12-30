<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { backNavigation } from '@/platform/backNavigation'
import { useDialogStore } from '@/stores/dialogStore'

const dialog = useDialogStore()
const inputRef = ref<HTMLInputElement | null>(null)
let unregisterBack: (() => void) | null = null

watch(
  () => dialog.state.visible,
  async (visible) => {
    if (visible && dialog.state.mode === 'prompt') {
      await nextTick()
      inputRef.value?.focus()
      inputRef.value?.select()
    }
  },
)

onMounted(() => {
  unregisterBack = backNavigation.register(() => {
    if (dialog.state.visible) {
      dialog.cancel()
      return true
    }
    return false
  })
})

onUnmounted(() => {
  unregisterBack?.()
})
</script>

<template>
  <Transition name="fade">
    <div
      v-if="dialog.state.visible"
      class="fixed inset-0 z-[60] bg-black/55 backdrop-blur-[2px] flex items-center justify-center p-5"
      @click.self="dialog.cancel()"
    >
      <form
        class="w-full max-w-sm rounded-3xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 shadow-2xl p-5 space-y-4"
        @submit.prevent="dialog.submit()"
      >
        <div class="space-y-1.5">
          <h3 class="text-base font-bold text-slate-900 dark:text-slate-100">
            {{ dialog.state.title }}
          </h3>
          <p
            v-if="dialog.state.message"
            class="text-xs leading-relaxed text-slate-600 dark:text-slate-300 whitespace-pre-line"
          >
            {{ dialog.state.message }}
          </p>
        </div>

        <input
          v-if="dialog.state.mode === 'prompt'"
          ref="inputRef"
          v-model="dialog.state.inputValue"
          type="text"
          :placeholder="dialog.state.placeholder"
          class="w-full px-3.5 py-2.5 rounded-xl border border-slate-300 dark:border-slate-700 bg-slate-50 dark:bg-slate-800/60 text-sm text-slate-900 dark:text-slate-100 focus:outline-none focus:border-blue-500"
        />

        <div class="grid grid-cols-2 gap-2.5 pt-1">
          <button
            type="button"
            class="py-2.5 rounded-xl bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200 text-sm font-medium active:scale-[0.98] transition-transform"
            @click="dialog.cancel()"
          >
            {{ dialog.state.cancelText }}
          </button>
          <button
            type="submit"
            class="py-2.5 rounded-xl text-white text-sm font-semibold active:scale-[0.98] transition-transform"
            :class="dialog.state.danger ? 'bg-rose-600 hover:bg-rose-700' : 'bg-blue-600 hover:bg-blue-700'"
          >
            {{ dialog.state.confirmText }}
          </button>
        </div>
      </form>
    </div>
  </Transition>
</template>
