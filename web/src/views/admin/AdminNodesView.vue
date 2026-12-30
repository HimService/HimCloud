<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">節點管理</h1>
        <p class="text-sm text-slate-500 mt-1">統一管理、編輯內建儲存節點與外部主動回連（WSS）儲存節點</p>
      </div>
      <button
        type="button"
        class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium"
        @click="showCreate = !showCreate"
      >
        {{ showCreate ? '關閉表單' : '新增外部節點' }}
      </button>
    </div>

    <ProtectionPanel :nodes="nodes" @changed="load" />
    <!-- 新增節點表單 -->
    <form
      v-if="showCreate"
      class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 grid grid-cols-1 md:grid-cols-3 gap-4"
      @submit.prevent="createNode"
    >
      <div>
        <label class="block text-xs font-medium mb-1">節點名稱</label>
        <input v-model="form.name" required placeholder="例如：TW-02" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">地區</label>
        <input v-model="form.region" required placeholder="例如：Taiwan" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">對外傳輸 URL（必填）</label>
        <input
          v-model="form.public_url"
          type="url"
          required
          placeholder="https://tw02-drive.example.com"
          class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
        />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">資料面傳輸模式</label>
        <select v-model="form.transfer_mode" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
          <option value="inherit">跟隨系統全域設定 (inherit)</option>
          <option value="cloudflare">Cloudflare 模式（強制分片 ≤ 64 MiB）</option>
          <option value="direct">直連模式（允許整檔直傳）</option>
          <option value="custom">自訂模式（自由選擇分片或直傳）</option>
        </select>
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">容量上限 (GB)</label>
        <input v-model.number="form.storage_limit_gb" type="number" min="1" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div>
        <label class="block text-xs font-medium mb-1">系統保留空間 (GB)</label>
        <input v-model.number="form.storage_reserved_gb" type="number" min="0" required class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
      <div class="md:col-span-3 flex items-center justify-between">
        <span v-if="errorMsg" class="text-sm text-red-600">{{ errorMsg }}</span>
        <span v-else class="text-xs text-slate-500">所有節點設定皆儲存於 Panel 資料庫，節點綁定後會自動同步寫入 node.db。</span>
        <button type="submit" class="ml-auto px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium">
          建立並產生一次性註冊密鑰
        </button>
      </div>
    </form>

    <!-- 一次性 Enrollment Token 與快速部署指引 -->
    <div v-if="createdToken" class="p-5 rounded-2xl bg-amber-50 dark:bg-amber-950/40 border border-amber-300 dark:border-amber-800 space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div class="font-semibold text-amber-900 dark:text-amber-200">外部節點一次性綁定密鑰（僅顯示一次，綁定後自動下發全部設定）</div>
          <div v-if="createdExpiresAt" class="text-xs text-amber-800/80 dark:text-amber-300/80 mt-0.5">
            有效期限至：{{ formatDateTime(createdExpiresAt) }}（逾期請點擊「輪替憑證」重新產生）
          </div>
          <div v-if="createdBootstrap" class="text-xs mt-1" :class="createdBootstrap.panel_url_is_local ? 'text-rose-700 dark:text-rose-300 font-medium' : 'text-amber-900/80 dark:text-amber-200/80'">
            <template v-if="createdBootstrap.panel_url_is_local">
              注意：目前 Panel 對外網址為本機位址（{{ createdBootstrap.panel_url }}）。若外部節點部署於不同機器，請先於 config.panel.yaml 設定 app.public_url 或手動替換 panel_url。
            </template>
            <template v-else-if="createdBootstrap.panel_url_source === 'config'">
              已自動讀取 Panel 設定檔（app.public_url = {{ createdBootstrap.panel_url }}）並動態調配參數，可直接複製運行。
            </template>
            <template v-else>
              已自動偵測當前存取網址（{{ createdBootstrap.panel_url }}）並動態調配參數，可直接複製運行。
            </template>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="text-xs px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white font-medium"
            @click="copyBootstrapSnippet"
          >
            {{ copied ? '已複製！' : '一鍵複製設定' }}
          </button>
          <button type="button" class="text-xs px-2.5 py-1.5 rounded-lg bg-amber-600 text-white" @click="closeTokenBox">關閉</button>
        </div>
      </div>

      <div class="flex flex-wrap gap-2 text-xs">
        <button
          type="button"
          class="px-3 py-1 rounded-lg border transition"
          :class="snippetTab === 'yaml' ? 'bg-slate-900 text-white border-slate-900' : 'border-amber-300 dark:border-amber-700 text-amber-900 dark:text-amber-200'"
          @click="snippetTab = 'yaml'"
        >
          node.yaml 範本
        </button>
        <button
          type="button"
          class="px-3 py-1 rounded-lg border transition"
          :class="snippetTab === 'env' ? 'bg-slate-900 text-white border-slate-900' : 'border-amber-300 dark:border-amber-700 text-amber-900 dark:text-amber-200'"
          @click="snippetTab = 'env'"
        >
          Docker / 環境變數
        </button>
        <button
          type="button"
          class="px-3 py-1 rounded-lg border transition"
          :class="snippetTab === 'token' ? 'bg-slate-900 text-white border-slate-900' : 'border-amber-300 dark:border-amber-700 text-amber-900 dark:text-amber-200'"
          @click="snippetTab = 'token'"
        >
          僅密鑰
        </button>
      </div>

      <pre class="p-3 rounded-lg bg-slate-900 text-emerald-400 text-xs overflow-x-auto select-all whitespace-pre-wrap">{{ activeBootstrapSnippet }}</pre>
    </div>

    <div v-if="actionError" class="p-3 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-300 flex items-center justify-between gap-2">
      <span>{{ actionError }}</span>
      <button type="button" class="text-xs px-2 py-0.5 rounded border border-rose-300 dark:border-rose-700" @click="actionError = ''">關閉</button>
    </div>

    <!-- 節點列表 -->
    <div class="bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 overflow-x-auto">
      <table class="w-full text-sm text-left">
        <thead class="bg-slate-50 dark:bg-slate-800/60 text-xs uppercase text-slate-500">
          <tr>
            <th class="px-5 py-3">節點</th>
            <th class="px-5 py-3">地區 / 網址</th>
            <th class="px-5 py-3">狀態</th>
            <th class="px-5 py-3">使用 / 上限</th>
            <th class="px-5 py-3">類型</th>
            <th class="px-5 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
          <tr v-for="node in nodes" :key="node.id">
            <td class="px-5 py-3.5 font-medium">
              <div>{{ node.name }}</div>
              <div class="text-xs text-slate-400 font-mono">{{ node.id.slice(0, 8) }}</div>
            </td>
            <td class="px-5 py-3.5">
              <div>{{ node.region }}</div>
              <div v-if="node.public_url" class="text-xs text-slate-400 truncate max-w-xs">{{ node.public_url }}</div>
            </td>
            <td class="px-5 py-3.5">
              <div class="flex items-center gap-1.5 flex-wrap">
                <span class="px-2.5 py-0.5 rounded-full text-xs font-medium" :class="statusClass(node.status)">
                  {{ statusLabel(node.status) }}
                </span>
                <span
                  v-if="node.maintenance_mode"
                  class="px-2 py-0.5 rounded-full text-[11px] font-semibold bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300"
                >
                  維護中
                </span>
              </div>
            </td>
            <td class="px-5 py-3.5">
              <div>{{ formatBytes(node.storage_used_bytes) }} / {{ formatBytes(node.storage_limit_bytes) }}</div>
              <div v-if="node.storage_limit_bytes > 0" class="mt-1 flex items-center gap-2">
                <div class="w-24 meter-track">
                  <div
                    class="h-full rounded-full"
                    :class="nodeDiskPercent(node) >= 90 ? 'bg-rose-500' : nodeDiskPercent(node) >= 75 ? 'bg-amber-500' : 'bg-blue-600'"
                    :style="{ width: `${nodeDiskPercent(node)}%` }"
                  />
                </div>
                <span class="text-[11px]" :class="nodeDiskPercent(node) >= 90 ? 'text-rose-600 font-semibold' : 'text-slate-400'">
                  {{ nodeDiskPercent(node).toFixed(0) }}%
                </span>
              </div>
            </td>
            <td class="px-5 py-3.5 text-xs text-slate-500">
              <div>{{ node.is_local ? '內建節點 (Local)' : '外部節點 (WSS)' }}</div>
              <div class="text-[11px] text-slate-400 mt-0.5">
                傳輸：{{ transferModeLabel(node.transfer_mode) }} · 設定 v{{ node.config_version || 1 }}
              </div>
            </td>
            <td class="px-5 py-3.5 text-right space-x-1.5 whitespace-nowrap">
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-emerald-300 text-emerald-700 dark:text-emerald-300 hover:bg-emerald-50 dark:hover:bg-emerald-950/30"
                @click="monitoringNode = node"
              >
                即時監控
              </button>
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-blue-300 text-blue-600 hover:bg-blue-50 dark:hover:bg-blue-950/30"
                @click="openEdit(node)"
              >
                編輯
              </button>
              <button
                v-if="!node.is_local"
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-amber-300 text-amber-700 dark:text-amber-300"
                @click="rotateToken(node)"
              >
                輪替憑證
              </button>
              <button
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-slate-200 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800"
                @click="toggleMaintenance(node)"
              >
                {{ node.maintenance_mode ? '結束維護' : '維護模式' }}
              </button>
              <button
                v-if="!node.is_local"
                type="button"
                class="px-3 py-1 text-xs rounded-lg border border-rose-300 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/30"
                @click="deleteNode(node)"
              >
                刪除
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- 編輯節點 Modal -->
    <div v-if="editingNode" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="editingNode = null">
      <form class="bg-white dark:bg-slate-900 rounded-2xl max-w-lg w-full p-6 space-y-4" @submit.prevent="saveEdit">
        <div class="flex items-center justify-between">
          <h3 class="font-bold text-lg">編輯節點：{{ editingNode.name }}</h3>
          <button type="button" class="text-xs px-2.5 py-1 rounded border" @click="editingNode = null">關閉</button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
          <div>
            <label class="block text-xs font-medium mb-1">節點名稱</label>
            <input v-model="editForm.name" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">所在地區</label>
            <input v-model="editForm.region" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div class="sm:col-span-2">
            <label class="block text-xs font-medium mb-1">
              對外傳輸 URL{{ editingNode.is_local ? '（選填）' : '（必填，瀏覽器直連上傳下載用）' }}
            </label>
            <input
              v-model="editForm.public_url"
              type="url"
              :required="!editingNode.is_local"
              placeholder="https://tw01-drive.example.com"
              class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
            />
          </div>
          <div class="sm:col-span-2">
            <label class="block text-xs font-medium mb-1">資料面傳輸模式</label>
            <select v-model="editForm.transfer_mode" class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900">
              <option value="inherit">跟隨系統全域設定 (inherit)</option>
              <option value="cloudflare">Cloudflare 模式（強制分片 ≤ 64 MiB）</option>
              <option value="direct">直連模式（允許整檔直傳）</option>
              <option value="custom">自訂模式（自由選擇分片或直傳）</option>
            </select>
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">儲存容量上限 (GB)</label>
            <input v-model.number="editForm.storage_limit_gb" type="number" min="1" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">系統保留空間 (GB)</label>
            <input v-model.number="editForm.storage_reserved_gb" type="number" min="0" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
        </div>

        <div class="flex flex-wrap gap-5 pt-1 text-xs">
          <label class="flex items-center gap-2">
            <input v-model="editForm.allow_new_drives" type="checkbox" /> 允許建立新硬碟
          </label>
          <label class="flex items-center gap-2">
            <input v-model="editForm.maintenance_mode" type="checkbox" /> 維護模式
          </label>
          <label class="flex items-center gap-2 text-rose-600">
            <input v-model="editForm.disabled" type="checkbox" /> 停用節點
          </label>
        </div>

        <p v-if="editError" class="text-sm text-rose-600">{{ editError }}</p>

        <div class="flex justify-end gap-2 pt-2">
          <button type="button" class="px-4 py-2 text-sm rounded-lg border" @click="editingNode = null">取消</button>
          <button type="submit" class="px-4 py-2 text-sm rounded-lg bg-blue-600 hover:bg-blue-700 text-white font-medium">保存節點設定</button>
        </div>
      </form>
    </div>
    <!-- 節點即時監控與排空遷移 Modal -->
    <NodeMonitorModal :node="monitoringNode" :all-nodes="nodes" @close="monitoringNode = null" @updated="load" />
  </div>
</template>

<script setup lang="ts">
import ProtectionPanel from "@/components/ProtectionPanel.vue"
import { computed, reactive, ref, onMounted } from 'vue'
import { apiRequest, formatBytes, type NodeItem } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import NodeMonitorModal from '@/components/NodeMonitorModal.vue'

interface NodeBootstrapSnippet {
  panel_url: string
  panel_url_source: 'config' | 'request' | 'default'
  panel_url_is_local: boolean
  node_port: number
  panel_via_cloudflare: boolean
  yaml: string
  env: string
  token: string
}

const { confirm } = useConfirm()
const nodes = ref<NodeItem[]>([])
const showCreate = ref(false)
const createdToken = ref('')
const createdExpiresAt = ref('')
const createdPanelUrl = ref('')
const createdBootstrap = ref<NodeBootstrapSnippet | null>(null)
const snippetTab = ref<'yaml' | 'env' | 'token'>('yaml')
const copied = ref(false)
const errorMsg = ref('')
const actionError = ref('')

const form = reactive({
  name: '',
  region: 'Taiwan',
  public_url: '',
  transfer_mode: 'inherit',
  storage_limit_gb: 500,
  storage_reserved_gb: 5,
})

const editingNode = ref<NodeItem | null>(null)
const monitoringNode = ref<NodeItem | null>(null)
const editError = ref('')
const editForm = reactive({
  name: '',
  region: '',
  public_url: '',
  transfer_mode: 'inherit',
  storage_limit_gb: 100,
  storage_reserved_gb: 5,
  allow_new_drives: true,
  maintenance_mode: false,
  disabled: false,
})

const effectivePanelUrl = computed(() => createdPanelUrl.value || window.location.origin)

const activeBootstrapSnippet = computed(() => {
  if (!createdToken.value) return ''
  if (createdBootstrap.value) {
    if (snippetTab.value === 'token') return createdBootstrap.value.token
    if (snippetTab.value === 'env') return createdBootstrap.value.env
    return createdBootstrap.value.yaml
  }
  const panelUrl = effectivePanelUrl.value
  if (snippetTab.value === 'token') {
    return `NODE_ENROLLMENT_TOKEN=${createdToken.value}`
  }
  if (snippetTab.value === 'env') {
    return [
      `APP_MODE=node`,
      `PANEL_URL=${panelUrl}`,
      `NODE_ENROLLMENT_TOKEN=${createdToken.value}`,
      `# 若連線至 Panel 有經過 Cloudflare 請設為 true`,
      `PANEL_VIA_CLOUDFLARE=false`,
      `# 若 Node 在內網需經代理連外，可選填 PANEL_PROXY_URL=http://127.0.0.1:7890`,
    ].join('\n')
  }
  return [
    `app:`,
    `  mode: "node"`,
    `  host: "0.0.0.0"`,
    `  port: 8081`,
    ``,
    `node:`,
    `  panel_url: "${panelUrl}"`,
    `  panel_via_cloudflare: false # 若連線至 Panel 經過 Cloudflare 請設為 true`,
    `  panel_proxy_url: "" # 選填：HTTP/SOCKS5 代理`,
    `  panel_tls_insecure: false # 選填：內網自簽憑證設為 true`,
    `  enrollment_token: "${createdToken.value}"`,
    `  db_path: "data/node.db"`,
    `  storage_path: "storage"`,
    `  storage_reserved_gb: 5 # 本機磁碟保留底線`,
  ].join('\n')
})

async function copyBootstrapSnippet() {
  if (!activeBootstrapSnippet.value) return
  try {
    await navigator.clipboard.writeText(activeBootstrapSnippet.value)
    copied.value = true
    window.setTimeout(() => {
      copied.value = false
    }, 2000)
  } catch {
    copied.value = false
  }
}

function closeTokenBox() {
  createdToken.value = ''
  createdExpiresAt.value = ''
  createdBootstrap.value = null
  copied.value = false
}

async function load() {
  const res = await apiRequest<{ nodes: NodeItem[] }>('/api/v1/admin/nodes')
  nodes.value = res.nodes || []
}

async function createNode() {
  errorMsg.value = ''
  actionError.value = ''
  createdToken.value = ''
  createdExpiresAt.value = ''
  createdBootstrap.value = null
  try {
    const res = await apiRequest<{
      node: NodeItem
      enrollment_token: string
      enrollment_expires_at?: string
      panel_url?: string
      bootstrap?: NodeBootstrapSnippet
    }>('/api/v1/admin/nodes', {
      method: 'POST',
      body: JSON.stringify(form),
    })
    createdToken.value = res.enrollment_token
    createdExpiresAt.value = res.enrollment_expires_at || ''
    createdPanelUrl.value = res.panel_url || ''
    createdBootstrap.value = res.bootstrap || null
    snippetTab.value = 'yaml'
    form.name = ''
    form.public_url = ''
    form.transfer_mode = 'inherit'
    showCreate.value = false
    await load()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '建立節點失敗'
  }
}

function openEdit(node: NodeItem) {
  editingNode.value = node
  editError.value = ''
  editForm.name = node.name
  editForm.region = node.region
  editForm.public_url = node.public_url || ''
  editForm.transfer_mode = node.transfer_mode || 'inherit'
  editForm.storage_limit_gb = Math.max(1, Math.round(node.storage_limit_bytes / (1024 * 1024 * 1024)))
  editForm.storage_reserved_gb = Math.max(0, Math.round((node.storage_reserved_bytes || 0) / (1024 * 1024 * 1024)))
  editForm.allow_new_drives = node.allow_new_drives
  editForm.maintenance_mode = node.maintenance_mode
  editForm.disabled = node.status === 'disabled'
}

async function saveEdit() {
  if (!editingNode.value) return
  if (editForm.disabled && editingNode.value.status !== 'disabled') {
    const confirmed = await confirm({
      title: '確認停用節點',
      message: `確定要停用節點「${editingNode.value.name}」嗎？`,
      detail: '停用後該節點將停止提供檔案上傳與下載服務，直到重新啟用為止。',
      confirmText: '確認停用',
      severity: 'warning',
    })
    if (!confirmed) return
  }
  editError.value = ''
  try {
    await apiRequest(`/api/v1/admin/nodes/${editingNode.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify(editForm),
    })
    editingNode.value = null
    await load()
  } catch (err) {
    editError.value = err instanceof Error ? err.message : '更新節點失敗'
  }
}

async function rotateToken(node: NodeItem) {
  const confirmed = await confirm({
    title: '重置節點註冊憑證',
    message: `確定要重置節點「${node.name}」的註冊憑證嗎？`,
    detail: '舊憑證與現有連線將立即失效，該節點需使用新憑證重新綁定。',
    confirmText: '確認重置憑證',
    severity: 'warning',
  })
  if (!confirmed) return
  const res = await apiRequest<{
    enrollment_token: string
    enrollment_expires_at?: string
    panel_url?: string
    bootstrap?: NodeBootstrapSnippet
  }>(`/api/v1/admin/nodes/${node.id}/rotate-token`, {
    method: 'POST',
  })
  createdToken.value = res.enrollment_token
  createdExpiresAt.value = res.enrollment_expires_at || ''
  createdPanelUrl.value = res.panel_url || ''
  createdBootstrap.value = res.bootstrap || null
  snippetTab.value = 'yaml'
  await load()
}

async function deleteNode(node: NodeItem) {
  actionError.value = ''
  const confirmed = await confirm({
    title: '確認刪除外部節點',
    message: `確定要永久刪除外部節點「${node.name}」嗎？`,
    detail: '刪除後將立即中斷該節點連線並移除 Panel 紀錄（若節點上仍有硬碟或備援配對，系統會阻止刪除）。',
    confirmText: '確認刪除',
    severity: 'danger',
  })
  if (!confirmed) return
  try {
    await apiRequest(`/api/v1/admin/nodes/${node.id}`, {
      method: 'DELETE',
    })
    await load()
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '刪除節點失敗'
  }
}

function transferModeLabel(mode?: string): string {
  switch (mode) {
    case 'cloudflare':
      return 'Cloudflare'
    case 'direct':
      return '直連'
    case 'custom':
      return '自訂'
    default:
      return '跟隨全域'
  }
}

function formatDateTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-TW', { hour12: false })
}

function nodeDiskPercent(node: NodeItem): number {
  if (!node.storage_limit_bytes) return 0
  return Math.min(100, (node.storage_used_bytes / node.storage_limit_bytes) * 100)
}

async function toggleMaintenance(node: NodeItem) {
  const next = !node.maintenance_mode
  const ok = await confirm({
    title: next ? '開啟節點維護模式' : '結束節點維護模式',
    message: next
      ? `確定要將節點「${node.name}」切換為維護模式嗎？`
      : `確定要讓節點「${node.name}」結束維護並恢復寫入服務嗎？`,
    detail: next
      ? '開啟後將禁止新檔案寫入與建立新硬碟，現有檔案仍可正常下載，且會同步通知管理員 Webhook。'
      : '結束維護後將恢復正常檔案上傳與新硬碟分配。',
    confirmText: next ? '開啟維護模式' : '恢復正常服務',
    severity: next ? 'warning' : 'info',
  })
  if (!ok) return
  await apiRequest(`/api/v1/admin/nodes/${node.id}/maintenance`, {
    method: 'POST',
    body: JSON.stringify({ maintenance_mode: next }),
  })
  await load()
}

function statusLabel(status: NodeItem['status']): string {
  const map: Record<NodeItem['status'], string> = {
    online: '線上',
    offline: '離線',
    pending: '待註冊',
    maintenance: '維護中',
    disabled: '已停用',
  }
  return map[status] || status
}

function statusClass(status: NodeItem['status']): string {
  switch (status) {
    case 'online':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
    case 'maintenance':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300'
    case 'pending':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300'
    default:
      return 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300'
  }
}

onMounted(load)
</script>
