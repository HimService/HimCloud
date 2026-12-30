<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">使用者管理</h1>
        <p class="text-sm text-slate-500 mt-1">管理帳號權限、編輯使用者、自定義容量額度，並分發指定儲存節點給指定使用者</p>
      </div>
      <button
        type="button"
        class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium"
        @click="showCreate = !showCreate"
      >
        {{ showCreate ? '關閉表單' : '新增使用者' }}
      </button>
    </div>

    <!-- 新增使用者表單 -->
    <form
      v-if="showCreate"
      class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 grid grid-cols-1 md:grid-cols-4 gap-4"
      @submit.prevent="createUser"
    >
      <div>
        <label class="block text-xs font-medium mb-1">帳號名稱</label>
        <input v-model="form.username" required minlength="3" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">電子郵件</label>
        <input v-model="form.email" type="email" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">初始密碼（至少 8 字元）</label>
        <input v-model="form.password" type="password" required minlength="8" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">角色</label>
        <select v-model="form.role" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
          <option value="user">一般使用者</option>
          <option value="admin">系統管理員</option>
        </select>
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">儲存方案</label>
        <select v-model="form.plan_id" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900" @change="applyPlanQuotaToCreate">
          <option v-for="plan in plans" :key="plan.id" :value="plan.id">
            {{ plan.name }} ({{ plan.storage_limit_gb }} GB)
          </option>
        </select>
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">自定義額度 (GB)</label>
        <input v-model.number="form.storage_limit_gb" type="number" min="1" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">預設分配節點</label>
        <select v-model="form.node_id" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
          <option value="">依方案自動分配</option>
          <option v-for="n in nodes" :key="n.id" :value="n.id">{{ n.name }} ({{ n.region }})</option>
        </select>
      </div>
      <div class="flex items-end">
        <button type="submit" class="w-full px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium">
          建立使用者
        </button>
      </div>
      <p v-if="errorMsg" class="md:col-span-4 text-sm text-red-600">{{ errorMsg }}</p>
    </form>

    <!-- 使用者清單 -->
    <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
      <table class="w-full text-sm text-left">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
          <tr>
            <th class="px-5 py-3">使用者</th>
            <th class="px-5 py-3">角色</th>
            <th class="px-5 py-3">方案 / 已用與總額度</th>
            <th class="px-5 py-3">狀態</th>
            <th class="px-5 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-for="u in users" :key="u.id">
            <td class="px-5 py-3.5">
              <div class="font-medium">{{ u.username }}</div>
              <div class="text-xs text-slate-400">{{ u.email }}</div>
            </td>
            <td class="px-5 py-3.5">{{ u.role === 'admin' ? '管理員' : '一般使用者' }}</td>
            <td class="px-5 py-3.5 min-w-[200px]">
              <div class="flex items-center justify-between text-xs mb-1">
                <span class="px-2 py-0.5 rounded bg-slate-100 dark:bg-slate-800">{{ planName(u.plan_id) }}</span>
                <span class="font-medium">{{ formatBytes(u.storage_used_bytes) }} / {{ u.storage_limit_gb }} GB</span>
              </div>
              <UsageBar capacity label="使用者額度" :value="u.storage_used_bytes" :max="u.storage_limit_gb*1024**3"/>
            </td>
            <td class="px-5 py-3.5">
              <span
                class="px-2.5 py-0.5 rounded-full text-xs font-medium"
                :class="u.is_active ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300' : 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'"
              >
                {{ u.is_active ? '啟用中' : '已停權' }}
              </span>
            </td>
            <td class="px-5 py-3.5 text-right space-x-1.5">
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30"
                @click="openEditUser(u)"
              >
                編輯
              </button>
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-emerald-300 text-emerald-600 hover:bg-emerald-50 dark:hover:bg-emerald-950/30"
                @click="openUserDrives(u)"
              >
                分配節點 / 硬碟
              </button>
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
                @click="toggleActive(u)"
              >
                {{ u.is_active ? '停權' : '啟用' }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 編輯使用者 Modal -->
    <div v-if="editingUser" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="editingUser = null">
      <form class="bg-white dark:bg-slate-900 rounded-2xl max-w-lg w-full p-6 space-y-4" @submit.prevent="saveEditUser">
        <div class="flex items-center justify-between">
          <h3 class="font-bold text-lg">編輯使用者：{{ editingUser.username }}</h3>
          <button type="button" class="text-xs px-2.5 py-1 rounded border" @click="editingUser = null">關閉</button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs font-medium mb-1">帳號名稱</label>
            <input v-model="editForm.username" required minlength="3" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">電子郵件</label>
            <input v-model="editForm.email" type="email" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">角色</label>
            <select v-model="editForm.role" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
              <option value="user">一般使用者</option>
              <option value="admin">系統管理員</option>
            </select>
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">套用儲存方案</label>
            <select v-model="editForm.plan_id" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900" @change="applyPlanQuotaToEdit">
              <option v-for="plan in plans" :key="plan.id" :value="plan.id">
                {{ plan.name }} ({{ plan.storage_limit_gb }} GB)
              </option>
            </select>
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">自定義總額度 (GB)</label>
            <input v-model.number="editForm.storage_limit_gb" type="number" min="1" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">重設密碼（留空則不修改）</label>
            <input v-model="editForm.password" type="password" minlength="8" placeholder="至少 8 字元" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
        </div>

        <label class="flex items-center gap-2 text-sm">
          <input v-model="editForm.is_active" type="checkbox" />
          <span>帳號啟用中</span>
        </label>

        <p v-if="editError" class="text-sm text-rose-600">{{ editError }}</p>

        <div class="flex justify-end gap-2 pt-2">
          <button type="button" class="px-4 py-2 text-sm rounded-lg border" @click="editingUser = null">取消</button>
          <button type="submit" class="px-4 py-2 text-sm rounded-lg bg-blue-600 hover:bg-blue-700 text-white font-medium">保存變更</button>
        </div>
      </form>
    </div>

    <!-- 分配指定節點與硬碟額度 Modal（已抽離為獨立自適應元件） -->
    <UserDrivesModal
      v-if="drivesModalUser"
      :user="drivesModalUser"
      :nodes="nodes"
      @close="drivesModalUser = null"
      @updated="load"
    />
  </div>
</template>

<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import { reactive, ref, onMounted } from 'vue'
import { apiRequest, formatBytes, type NodeItem, type Plan, type User } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import UserDrivesModal from '@/components/admin/UserDrivesModal.vue'

const { confirmDelete } = useConfirm()
const users = ref<User[]>([])
const plans = ref<Plan[]>([])
const nodes = ref<NodeItem[]>([])
const showCreate = ref(false)
const errorMsg = ref('')

const form = reactive({
  username: '',
  email: '',
  password: '',
  role: 'user' as 'admin' | 'user',
  plan_id: 'plan-basic',
  storage_limit_gb: 100,
  node_id: '',
})

const editingUser = ref<User | null>(null)
const editError = ref('')
const editForm = reactive({
  username: '',
  email: '',
  password: '',
  role: 'user' as 'admin' | 'user',
  plan_id: 'plan-basic',
  storage_limit_gb: 100,
  is_active: true,
})

const drivesModalUser = ref<User | null>(null)

function planName(id: string): string {
  return plans.value.find((p) => p.id === id)?.name || id
}

function applyPlanQuotaToCreate() {
  const p = plans.value.find((x) => x.id === form.plan_id)
  if (p) form.storage_limit_gb = p.storage_limit_gb
}

function applyPlanQuotaToEdit() {
  const p = plans.value.find((x) => x.id === editForm.plan_id)
  if (p) editForm.storage_limit_gb = p.storage_limit_gb
}

async function load() {
  const [uRes, pRes, nRes] = await Promise.all([
    apiRequest<{ users: User[] }>('/api/v1/admin/users'),
    apiRequest<{ plans: Plan[] }>('/api/v1/admin/plans'),
    apiRequest<{ nodes: NodeItem[] }>('/api/v1/admin/nodes'),
  ])
  users.value = uRes.users || []
  plans.value = pRes.plans || []
  nodes.value = nRes.nodes || []
}

async function createUser() {
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/admin/users', {
      method: 'POST',
      body: JSON.stringify(form),
    })
    form.username = ''
    form.email = ''
    form.password = ''
    showCreate.value = false
    await load()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立使用者失敗'
  }
}

function openEditUser(u: User) {
  editingUser.value = u
  editError.value = ''
  editForm.username = u.username
  editForm.email = u.email
  editForm.password = ''
  editForm.role = u.role
  editForm.plan_id = u.plan_id
  editForm.storage_limit_gb = u.storage_limit_gb
  editForm.is_active = u.is_active
}

async function saveEditUser() {
  if (!editingUser.value) return
  editError.value = ''
  try {
    await apiRequest(`/api/v1/admin/users/${editingUser.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        username: editForm.username,
        email: editForm.email,
        password: editForm.password || undefined,
        role: editForm.role,
        plan_id: editForm.plan_id,
        storage_limit_gb: editForm.storage_limit_gb,
        is_active: editForm.is_active,
      }),
    })
    editingUser.value = null
    await load()
  } catch (err) {
    editError.value = err instanceof Error ? err.message : '更新失敗'
  }
}

async function toggleActive(u: User) {
  if (u.is_active) {
    const confirmed = await confirmDelete({
      title: '確認停權使用者',
      message: `確定要停權帳號「${u.username}」（${u.email}）嗎？`,
      detail: '停權後該使用者將無法登入系統與存取雲端硬碟，後續可隨時重新啟用。',
      confirmText: '確認停權',
    })
    if (!confirmed) return
  }
  await apiRequest(`/api/v1/admin/users/${u.id}`, {
    method: 'PATCH',
    body: JSON.stringify({ is_active: !u.is_active }),
  })
  await load()
}

function openUserDrives(u: User) {
  drivesModalUser.value = u
}

onMounted(load)
</script>
