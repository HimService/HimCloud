<template>
  <div class="max-w-6xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold">儲存方案管理</h1>
        <p class="text-sm text-slate-500 mt-1">管理傳輸與協作權限，設定新硬碟的節點分配規則。</p>
      </div>
      <button
        type="button"
        class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium"
        @click="openCreate"
      >
        新增儲存方案
      </button>
    </div>

    <details class="rounded-2xl border border-slate-200 dark:border-slate-700 p-5 bg-white dark:bg-slate-900">
      <summary class="cursor-pointer font-semibold">節點群組與儲存類型 · {{ nodes.length }} 個節點</summary>
      <p class="text-xs text-slate-500 my-3">填寫相同名稱即可組成群組。儲存類型由管理員指定，修改只影響新硬碟。</p>
      <div v-for="n in nodes" :key="n.id" class="grid grid-cols-3 gap-3 items-center py-2 text-sm">
        <span>{{ n.name }} · {{ n.region }}</span>
        <input class="field" v-model.trim="labels[n.id].Group" placeholder="群組名稱" maxlength="40"/>
        <select class="field" v-model="labels[n.id].Medium"><option value="">未分類</option><option v-for="m in media" :key="m">{{ m }}</option></select>
      </div>
      <button class="bg-blue-600 text-white text-sm rounded-lg px-4 py-2 mt-3" @click="saveLabels">儲存節點分類</button> {{ notice }}
    </details>
    <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-4">
      <div
        v-for="p in plans"
        :key="p.id"
        class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 flex flex-col justify-between space-y-4"
      >
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <h2 class="font-bold text-lg">{{ p.name }}</h2>
            <span class="text-xs font-mono text-slate-400">{{ p.id }}</span>
          </div>
          <div class="text-2xl font-bold text-blue-600">{{ p.storage_limit_gb }} GB</div>
          <ul class="text-xs text-slate-500 space-y-1 pt-2 border-t border-slate-100 dark:border-slate-800">
            <li>單檔上限：{{ p.max_file_size_gb === 0 ? '不限' : `${p.max_file_size_gb} GB` }}</li>
            <li>上傳限速：{{ p.max_upload_mbps === 0 ? '不限速' : `${p.max_upload_mbps} MB/s` }}</li>
            <li>下載限速：{{ p.max_download_mbps === 0 ? '不限速' : `${p.max_download_mbps} MB/s` }}</li>
            <li>同時上傳：{{ p.max_concurrency }} 個</li>
            <li>垃圾桶保留：{{ p.trash_retention_days }} 天</li>
            <li>版本保留：{{ p.version_retention }} 版</li>
            <li>公開分享：{{ p.allow_public_share ? '✅ 允許' : '❌ 禁止' }}</li>
            <li>共用硬碟：{{ p.allow_shared_drive ? '✅ 允許' : '❌ 禁止' }}</li>
          <li>同時下載：{{ p.policy?.downloads || '不限' }}</li>
            <li>每月流量：{{ p.policy?.monthlygb ? p.policy.monthlygb+' GB' : '不限' }}</li>
            <li class="pt-2 font-medium text-blue-600">{{ strategies[p.policy?.strategy || 'space'] }} · 保留 {{ p.policy?.reserve || 0 }}%</li>
            <li>{{ [p.policy?.group,p.policy?.medium,p.policy?.region].filter(Boolean).join(' / ') || '所有群組與地區' }}</li>
          </ul>
        </div>
        <div class="flex items-center gap-2 pt-2">
          <button type="button" class="flex-1 py-1.5 text-xs rounded-lg border border-blue-300 text-blue-600" @click="openEdit(p)">
            編輯方案
          </button>
          <button type="button" class="px-3 py-1.5 text-xs rounded-lg border border-rose-300 text-rose-600" @click="removePlan(p)">
            刪除
          </button>
        </div>
      </div>
    </div>

    <!-- 新增 / 編輯方案 Modal -->
    <div v-if="showModal" class="fixed inset-0 z-50 bg-black/60 flex items-center justify-center p-4" @click.self="showModal = false">
      <form class="bg-white dark:bg-slate-900 rounded-2xl max-w-2xl max-h-[90dvh] overflow-y-auto w-full p-6 space-y-4" @submit.prevent="savePlan">
        <div class="flex items-center justify-between">
          <h3 class="font-bold text-lg">{{ editingId ? '編輯儲存方案' : '新增儲存方案' }}</h3>
          <button type="button" class="text-xs px-2.5 py-1 rounded border" @click="showModal = false">關閉</button>
        </div>

        <div class="grid grid-cols-2 gap-3 text-sm">
          <div class="col-span-2">
            <label class="block text-xs font-medium mb-1">方案名稱</label>
            <input v-model="form.name" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">儲存容量上限 (GB)</label>
            <input v-model.number="form.storage_limit_gb" type="number" min="1" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">單檔上限 (GB，0=不限)</label>
            <input v-model.number="form.max_file_size_gb" type="number" min="0" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">上傳限速 (MB/s，0=不限)</label>
            <input v-model.number="form.max_upload_mbps" type="number" min="0" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">下載限速 (MB/s，0=不限)</label>
            <input v-model.number="form.max_download_mbps" type="number" min="0" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">同時上傳數</label>
            <input v-model.number="form.max_concurrency" type="number" min="1" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">垃圾桶保留天數</label>
            <input v-model.number="form.trash_retention_days" type="number" min="1" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div>
            <label class="block text-xs font-medium mb-1">版本保留數量</label>
            <input v-model.number="form.version_retention" type="number" min="1" required class="w-full px-3 py-2 rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          </div>
          <div class="col-span-2 flex items-center gap-6 pt-1">
            <label class="flex items-center gap-2 text-xs">
              <input v-model="form.allow_public_share" type="checkbox" /> 允許公開分享
            </label>
            <label class="flex items-center gap-2 text-xs">
              <input v-model="form.allow_shared_drive" type="checkbox" /> 允許共用硬碟
            </label>
          </div>
        </div>

        <section class="border-t border-slate-200 dark:border-slate-700 pt-4 space-y-3 text-sm">
          <h4 class="font-semibold">傳輸與協作 <small class="font-normal text-slate-500">數量填 0 表示不限</small></h4>
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-3">
            <label v-for="(title,key) in limits" :key="key">{{ title }}<input type="number" class="field" required min="0" v-model.number="form.policy[key]"/></label>
          </div>
          <p class="text-xs text-slate-500">流量按 UTC 月份累計已記錄上傳及下載簽發量，預覽也會計入。成員數不含擁有者。</p>
          <div class="flex gap-6"><label><input type="checkbox" v-model="form.policy.disabledav" :true-value="false" :false-value="true"/> WebDAV</label>
          <label><input type="checkbox" v-model="form.policy.history"/> 私人硬碟歷史版本與復原</label><label><input type="checkbox" v-model="form.policy.disables3" :true-value="false" :false-value="true"/> S3 API</label><label><input type="checkbox" v-model="form.policy.disablesync" :true-value="false" :false-value="true"/> 桌面同步與個人 API</label></div>
        </section>
        <section class="rounded-xl bg-slate-50 dark:bg-slate-800 p-4 space-y-3 text-sm">
          <h4 class="font-semibold">節點自動分配</h4>
          <div class="grid grid-cols-2 gap-3">
            <label>優先策略<select class="field" v-model="form.policy.strategy"><option v-for="(title,key) in strategies" :value="key" :key="key">{{ title }}</option></select></label>
            <label>額外保留容量 (%)<input type="number" class="field" min="0" max="99" required v-model.number="form.policy.reserve"/></label>
            <label>群組<select class="field" v-model="form.policy.group"><option value="">全部群組</option><option v-for="g in new Set([...Object.values(labels).map(l=>l.Group),form.policy.group].filter(Boolean))" :key="g">{{ g }}</option></select></label>
            <label>儲存類型<select class="field" v-model="form.policy.medium"><option value="">全部類型</option><option v-for="m in media" :key="m">{{ m }}</option></select></label>
            <label>地區<input class="field" placeholder="留空不限" list="regions" v-model.trim="form.policy.region"/></label>
            <datalist id="regions"><option v-for="n in nodes" :key="n.id" :value="n.region"/></datalist>
            <label class="self-center"><input type="checkbox" v-model="form.policy.strict"/> 扣除已分配的硬碟額度</label>
          </div>
          <p class="text-xs text-slate-500">可限定節點，未勾選時不限。所有條件同時生效，手動指定也需符合。延遲由 Panel 量測。</p>
          <div class="flex gap-3 flex-wrap"><label v-for="n in nodes" :key="n.id"><input type="checkbox" v-model="form.policy.nodes" :value="n.id"/> {{ n.name }}</label>
          <button type="button" class="text-blue-500" v-if="form.policy.nodes.length" @click="form.policy.nodes=[]">清除限定 ({{ form.policy.nodes.length }})</button></div>
        </section>
        <p v-if="errorMsg" class="text-sm text-rose-600">{{ errorMsg }}</p>

        <div class="flex justify-end gap-2">
          <button type="button" class="px-4 py-2 text-sm rounded-lg border" @click="showModal = false">取消</button>
          <button type="submit" class="px-4 py-2 text-sm rounded-lg bg-blue-600 text-white font-medium">保存方案</button>
        </div>
      </form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, onMounted } from 'vue'
import { apiRequest, type Plan } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'

const { confirmDelete } = useConfirm()
const plans = ref<Plan[]>([])
const showModal = ref(false)
const editingId = ref('')
const errorMsg = ref('')

const strategies:Record<string,string>={space:'剩餘空間最多',load:'傳輸數最少',latency:'延遲最低',balanced:'空間與負載平衡'}
const limits={monthlygb:'月流量 (GB)',downloads:'同時下載數',maxshares:'有效分享連結',maxshared:'共用硬碟數',maxmembers:'每碟成員數'} as const
const media=['HDD','SSD','NVMe']
const nodes=ref<{id:string;name:string;region:string}[]>([])
const labels=ref<Record<string,{Group:string;Medium:string}>>({})
const notice=ref('')
async function saveLabels(){
 try{await apiRequest('/api/v1/admin/node-labels',{method:'PUT',body:JSON.stringify(labels.value)});notice.value='已儲存'}
 catch(e){notice.value=String(e)}
}
const defaults=()=>({strategy:'space',monthlygb:0,downloads:0,maxshares:0,maxshared:0,maxmembers:0,history:false,disablesync:false,disabledav:false,disables3:false,strict:false,region:'',reserve:0,nodes:[] as string[],group:'',medium:''})
const form = reactive({
  policy:defaults(),
  name: '',
  storage_limit_gb: 100,
  max_file_size_gb: 50,
  max_upload_mbps: 20,
  max_download_mbps: 40,
  max_concurrency: 4,
  trash_retention_days: 14,
  version_retention: 5,
  allow_public_share: true,
  allow_shared_drive: true,
})

async function load() {
  const res = await apiRequest<{ plans: Plan[] }>('/api/v1/admin/plans')
  plans.value = res.plans || []
}

function openCreate() {
  editingId.value = ''
  errorMsg.value = ''
  Object.assign(form, {
    policy:defaults(),name: '',
    storage_limit_gb: 200,
    max_file_size_gb: 100,
    max_upload_mbps: 50,
    max_download_mbps: 100,
    max_concurrency: 6,
    trash_retention_days: 30,
    version_retention: 10,
    allow_public_share: true,
    allow_shared_drive: true,
  })
  showModal.value = true
}

function openEdit(p: Plan) {
  editingId.value = p.id
  errorMsg.value = ''
  Object.assign(form, {
    policy:{...defaults(),...p.policy,strategy:p.policy?.strategy||"space",nodes:[...(p.policy?.nodes||[])]},name: p.name,
    storage_limit_gb: p.storage_limit_gb,
    max_file_size_gb: p.max_file_size_gb,
    max_upload_mbps: p.max_upload_mbps,
    max_download_mbps: p.max_download_mbps,
    max_concurrency: p.max_concurrency,
    trash_retention_days: p.trash_retention_days,
    version_retention: p.version_retention,
    allow_public_share: p.allow_public_share,
    allow_shared_drive: p.allow_shared_drive,
  })
  showModal.value = true
}

async function savePlan() {
  errorMsg.value = ''
  try {
    if (editingId.value) {
      await apiRequest(`/api/v1/admin/plans/${editingId.value}`, {
        method: 'PATCH',
        body: JSON.stringify(form),
      })
    } else {
      await apiRequest('/api/v1/admin/plans', {
        method: 'POST',
        body: JSON.stringify(form),
      })
    }
    showModal.value = false
    await load()
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '保存方案失敗'
  }
}

async function removePlan(p: Plan) {
  const confirmed = await confirmDelete({
    title: '刪除儲存方案',
    message: `確定要刪除儲存方案「${p.name}」（${p.storage_limit_gb} GB）嗎？`,
    detail: '此方案模板刪除後將無法還原。',
    confirmText: '確認刪除方案',
  })
  if (!confirmed) return
  await apiRequest(`/api/v1/admin/plans/${p.id}`, { method: 'DELETE' })
  await load()
}

onMounted(async()=>{
 await load()
 const data=await apiRequest<{nodes:typeof nodes.value}>('/api/v1/admin/nodes')
 labels.value=(await apiRequest<{labels:typeof labels.value}>('/api/v1/admin/node-labels')).labels
 for(const n of data.nodes||[]) labels.value[n.id]??={Group:'',Medium:''}
 nodes.value=data.nodes||[]
})
</script>

<style scoped>
.field{display:block;width:100%;border:1px solid #94a3b870;border-radius:8px;padding:8px;margin-top:4px;background:transparent}
.field option{color:#0f172a;background:white}
</style>