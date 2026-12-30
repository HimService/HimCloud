<template>
  <div class="min-h-screen flex items-center justify-center p-4 bg-slate-100 dark:bg-slate-950">
    <div class="w-full max-w-md bg-white dark:bg-slate-900 rounded-2xl shadow-lg border border-slate-200 dark:border-slate-800 p-8">
      <div class="flex items-center gap-3 mb-6">
        <div class="w-11 h-11 rounded-xl bg-blue-600 text-white flex items-center justify-center">
          <Cloud class="w-6 h-6" />
        </div>
        <div>
          <h1 class="text-xl font-bold">MyCloud 初始化精靈</h1>
          <p class="text-sm text-slate-500">建立首位系統管理員並完成基本設定</p>
        </div>
      </div>

      <form class="space-y-4" @submit.prevent="submit">
        <div>
          <label class="block text-sm font-medium mb-1">系統名稱</label>
          <input
            v-model="form.site_name"
            type="text"
            required
            class="w-full px-3.5 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>

        <div>
          <label class="block text-sm font-medium mb-1">管理員帳號</label>
          <input
            v-model="form.username"
            type="text"
            required
            minlength="3"
            placeholder="例如：admin"
            class="w-full px-3.5 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>

        <div>
          <label class="block text-sm font-medium mb-1">電子郵件</label>
          <input
            v-model="form.email"
            type="email"
            required
            placeholder="admin@example.com"
            class="w-full px-3.5 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>

        <div>
          <label class="block text-sm font-medium mb-1">管理員密碼（至少 8 字元）</label>
          <input
            v-model="form.password"
            type="password"
            required
            minlength="8"
            class="w-full px-3.5 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
          />
        </div>

        <p v-if="errorMsg" class="text-sm text-red-600 dark:text-red-400">{{ errorMsg }}</p>

        <button
          type="submit"
          :disabled="submitting"
          class="w-full py-2.5 px-4 rounded-lg bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white font-medium transition-colors"
        >
          {{ submitting ? '正在初始化...' : '完成初始化並進入系統' }}
        </button>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Cloud } from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()

const form = reactive({
  site_name: 'MyCloud',
  username: 'admin',
  email: '',
  password: '',
})
const submitting = ref(false)
const errorMsg = ref('')

async function submit() {
  submitting.value = true
  errorMsg.value = ''
  try {
    await auth.initialize(form)
    await router.push({ name: 'admin-dashboard' })
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '初始化失敗'
  } finally {
    submitting.value = false
  }
}
</script>
