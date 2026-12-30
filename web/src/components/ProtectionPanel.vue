<template>
<section class="rounded-2xl border border-slate-200 dark:border-slate-800 bg-white dark:bg-slate-900 p-5 space-y-4">
 <div class="flex items-center gap-3">
  <h2 class="font-semibold grow">節點備援</h2>
  <button v-if="supported" @click="toggleAlerts">{{alerts?"關閉桌面通知":"開啟桌面通知"}}</button>
  <button @click="refresh">重新整理</button>
  <button class="bg-blue-600 text-white" @click="open?open=false:startNew()">{{open?'收起':'新增配對'}}</button>
 </div>
 <p v-if="error" role="alert" class="text-sm text-red-500">{{error}}</p>
 <form v-if="open" class="space-y-4" @submit.prevent="send(editing?'update':'bind',form)">
  <div class="grid sm:grid-cols-2 lg:grid-cols-3 gap-4">
   <label>來源節點<select required :disabled="editing" v-model="form.Source"><option value="">選擇來源</option><option v-for="n in sources" :key="n.id" :value="n.id">{{n.name}} · {{formatBytes(n.storage_limit_bytes)}}</option></select></label>
   <label>用途<select :disabled="editing" v-model="form.Kind" @change="form.Target='';form.Mode='performance';form.Interval=form.Kind==='standby'?30:21600"><option value="backup">一般備份</option><option value="standby">專屬熱備預留</option></select></label>
   <label>目的節點<select required :disabled="editing" v-model="form.Target"><option value="">選擇目的節點</option><option v-for="n in targets" :key="n.id" :value="n.id" :disabled="available(n)<need">{{n.name}} · 可預留 {{formatBytes(available(n))}}</option></select></label>
   <label v-if="form.Kind==='standby'">標準上傳同步<select v-model="form.Mode"><option value="performance">效能 · 排程複製完整檔案</option><option value="strict">嚴謹 · 每個分塊等待確認</option></select></label>
   <label v-if="form.Mode==='strict'" class="flex gap-2 items-center"><input type="checkbox" v-model="form.Degrade">備援離線時允許新上傳降級</label>
   <label>快照預留容量（GiB）<input type="number" min="0" required v-model.number="reserve"></label>
   <label>快照保留天數<input type="number" required min="1" max="3650" v-model.number="form.Retention"></label>
   <label>同步間隔（秒）<input type="number" required min="5" max="31536000" v-model.number="form.Interval"></label>
   <label>儲存位置（auto 或磁碟編號）<input required :disabled="editing" pattern="auto|[0-9]+" v-model="form.Pool"></label>
   <label>優先級（高分優先）<input type="number" min="0" max="100" required v-model.number="form.Priority"></label>
   <label>每隔幾天演練（0 停用）<input type="number" min="0" max="365" required v-model.number="form.DrillDays"></label>
   <label>時段起點（Panel 當地小時）<input type="number" min="0" max="23" required v-model.number="form.StartHour"></label>
   <label>時段終點（相同即停用）<input type="number" min="0" max="23" required v-model.number="form.EndHour"></label>
   <label>時段內限速（Mbps）<input type="number" min="0" max="1000000" required v-model.number="form.WindowMbps"></label>
   <label>限速（Mbps，0 為不限）<input type="number" required min="0" max="1000000" v-model.number="form.Mbps"></label>
   <label class="flex items-center gap-2"><input type="checkbox" :disabled="editing" v-model="form.Encrypted">靜態加密</label>
  </div>
  <p class="text-xs text-slate-500">需預留 {{formatBytes(need)}}。磁碟 0 為預設目錄，額外位置依 MYCLOUD_VAULT_PATHS 的順序編號。來源須支援 HTTPS Range，目的節點需更新至支援備援的版本。啟用加密時，請在目的節點設定並另行保存 MYCLOUD_VAULT_KEY（至少 32 位元組）。</p>
  <p class="text-xs text-amber-600">嚴謹模式適用新建的標準分塊上傳，需兩端更新。其他寫入途徑依排程複製。正式接管尚未開放。已有快照後無法直接解除配對。排程會保留最後一份成功快照，並回收過期且沒有引用的分塊。</p>
  <button class="bg-blue-600 text-white" :disabled="busy||!target||available(target)<need">{{editing?'儲存設定':'建立並開始排程'}}</button>
 </form>
 <p v-if="!pairs.length" class="text-sm text-slate-500">尚未配置節點備援</p>
 <div v-for="p in pairs" :key="p.Source+':'+p.Target" class="border-t dark:border-slate-700 pt-4 space-y-2 text-sm">
  <div class="flex flex-wrap gap-3"><strong>{{name(p.Source)}} → {{name(p.Target)}}</strong><span>{{p.Kind==='backup'?'一般備份':(p.Mode==='strict'?'嚴謹雙寫':'效能同步')+' · 不可接管'}}</span><span class="ml-auto">{{states[p.State]||p.State}}</span></div>
  <p class="text-xs text-slate-500">目標合計預留 {{formatBytes(p.Required)}} · 已傳輸 {{formatBytes(p.Bytes)}} · {{p.Encrypted?'加密':'未加密'}} · 每 {{p.Interval}} 秒 · 保留 {{p.Retention}} 天 · 磁碟 {{p.Pool||0}} · 優先級 {{p.Priority}}</p>
  <p v-if="p.Detail" class="text-amber-600">{{p.Detail}}</p>
  <div class="flex gap-2 flex-wrap"><button @click="editPair(p)">調整設定</button><button @click="history(p)">歷史快照</button><button v-for="(label,op) in actions" :key="op" :disabled="busy||p.State==='running'" @click="send(op,p)">{{label}}</button></div>
 </div>
<details v-if="events.length" class="text-sm">
 <summary class="cursor-pointer">近期同步與演練紀錄</summary>
 <div class="max-h-72 overflow-auto mt-3"><div v-for="(ev,i) in events" :key="i" class="py-2 border-t dark:border-slate-800">
 <p>{{name(ev.Source)}} → {{name(ev.Target)}} · {{actions[ev.Action]}} · {{states[ev.State]||ev.State}}</p>
 <p class="text-xs text-slate-500">{{new Date(ev.Finished*1000).toLocaleString()}} · {{ev.Finished-ev.Started}} 秒 · {{formatBytes(ev.Bytes)}} {{ev.Detail}}</p>
 </div></div>
 </details>
 <div v-if="selected" class="border-t pt-4 space-y-3">
 <div class="flex items-center justify-between"><strong>{{name(selected.Source)}} → {{name(selected.Target)}} · 歷史快照</strong><button @click="selected=null">關閉</button></div>
 <select v-model="snapshot" @change="listFiles"><option value="">選擇快照（最近 500 筆）</option><option v-for="s in snapshots" :key="s.ID" :value="s.ID">{{new Date(s.Created*1000).toLocaleString()}}</option></select>
 <p class="text-xs text-slate-500">復原會在原私人硬碟根目錄新增副本，保留現有檔案。</p>
 <p v-if="notice" role="status">{{notice}}</p>
 <div class="max-h-72 overflow-auto"><div v-for="f in files" :key="f.ID" class="flex items-center gap-2 text-sm py-1"><span class="grow truncate">{{f.Name}} · {{formatBytes(f.Size)}}</span><button :disabled="busy" @click="restore(f)">復原副本</button></div></div>
</div>
</section>
</template>
<script setup lang="ts">
import {computed,ref,reactive,onMounted,onUnmounted} from 'vue'
import {apiRequest,formatBytes,type NodeItem} from '@/api/client'
const supported='Notification' in window
const alerts=ref(localStorage.getItem('mycloud-protection-alerts')==='yes')
async function toggleAlerts(){
 if(!alerts.value&&await Notification.requestPermission()!=='granted'){error.value='瀏覽器未允許通知';return}
 alerts.value=!alerts.value
 localStorage.setItem('mycloud-protection-alerts',alerts.value?'yes':'no')
}
const props=defineProps<{nodes:NodeItem[]}>()
const emit=defineEmits(['changed'])
const form=reactive({Pool:'auto',Priority:50,DrillDays:0,StartHour:0,EndHour:0,WindowMbps:0,Source:'',Target:'',Kind:'backup',Mode:'performance',Degrade:true,SnapshotBytes:0,Retention:30,Interval:21600,Mbps:0,Encrypted:true})
const initial={...form}
const editing=ref(false)
function startNew(){Object.assign(form,initial);editing.value=false;reserve.value=0;open.value=true}
function editPair(p:Pair){Object.assign(form,p);reserve.value=p.SnapshotBytes/2**30;editing.value=true;open.value=true}
type Pair=typeof form & {State:string,Detail:string,Required:number,Bytes:number}
const pairs=ref<Pair[]>([]),reserve=ref(0),error=ref(''),busy=ref(false),open=ref(false)
const states:Record<string,string>={running:'執行中',copied:'快照已建立',drilled:'演練通過',verified:'驗證通過',failed:'失敗',pending:'等待排程',interrupted:'等待續傳'}
const actions={sync:'立即同步',verify:'完整性驗證',drill:'隔離演練',remove:'解除配對'}
const path='/api/v1/admin/protection'
const node=(id:string)=>props.nodes.find(n=>n.id===id)
const name=(id:string)=>node(id)?.name||id
const target=computed(()=>node(form.Target))
const need=computed(()=>(node(form.Source)?.storage_limit_bytes||0)+reserve.value*2**30)
const sources=computed(()=>props.nodes.filter(n=>!pairs.value.some(p=>p.Target===n.id)))
const targets=computed(()=>editing.value&&target.value?[target.value]:props.nodes.filter(n=>!n.is_local&&n.id!==form.Source&&!n.storage_allocated_bytes&&!n.storage_used_bytes&&!pairs.value.some(p=>p.Source===n.id||p.Target===n.id&&(p.Source===form.Source||p.Kind==='standby'||form.Kind==='standby'))))
function available(n:NodeItem){if(editing.value)return n.storage_limit_bytes;return n.storage_limit_bytes-(n.storage_reserved_bytes||0)-(pairs.value.find(p=>p.Target===n.id)?.Required||0)}
type Entry={ID:string,Name:string,Size:number,Folder:boolean}
const selected=ref<Pair|null>(null),snapshot=ref(''),snapshots=ref<{ID:string,Created:number}[]>([]),files=ref<Entry[]>([]),notice=ref('')
function call<T>(Action:string,File=''){return apiRequest<T>(path,{method:'POST',body:JSON.stringify({Action,File,Pair:selected.value,Snapshot:snapshot.value})})}
async function history(p:Pair){
 selected.value=p;snapshot.value='';files.value=[];snapshots.value=[];notice.value=''
 try{const res=await call<{snapshots:typeof snapshots.value}>('history');if(selected.value===p)snapshots.value=res.snapshots}catch(e){notice.value=String(e)}
}
async function listFiles(){
 files.value=[];notice.value=''
 const id=snapshot.value
 if(!id)return
 try{const res=await call<{files:Entry[]}>('files');if(snapshot.value===id)files.value=res.files.filter(f=>!f.Folder)}catch(e){notice.value=String(e)}
}
async function restore(f:Entry){
 if(!confirm('確定要復原「'+f.Name+'」的副本？'))return
 busy.value=true
 try{await call('restore',f.ID);notice.value='已復原至原硬碟根目錄'}catch(e){notice.value=String(e)}finally{busy.value=false}
}
type Report={Source:string,Target:string,State:string,Finished:number,Started:number,Detail:string,Bytes:number,Action:keyof typeof actions}
const events=ref<Report[]>([])
async function refresh(){try{const res=await apiRequest<{pairs:Pair[],events:Report[]}>(path);pairs.value=res.pairs;events.value=res.events}catch(e){error.value=String(e)}}
async function send(action:string,p:typeof form){
 if(action==='remove'&&!confirm('確定解除配對？此操作不會刪除實體資料。'))return
 busy.value=true;error.value=''
 try{
 const Pair=action==='bind'||action==='update'?{...p,SnapshotBytes:reserve.value*2**30}:{Source:p.Source,Target:p.Target}
 await apiRequest(path,{method:'POST',body:JSON.stringify({Action:action,Pair})})
 open.value=false;await refresh();emit('changed')
 }catch(e){error.value=String(e)}finally{busy.value=false}
}
let timer:number
onMounted(()=>{refresh();timer=window.setInterval(refresh,10000)})
onUnmounted(()=>window.clearInterval(timer))
</script>
<style scoped>
button{font-size:.8rem;padding:.45rem .75rem;border-radius:.6rem;border:1px solid #94a3b84d}
button:disabled{opacity:.5}
label{font-size:.8rem}
select,input:not([type=checkbox]){display:block;width:100%;margin-top:.35rem;padding:.55rem;border:1px solid #94a3b870;border-radius:.6rem;background:transparent}
option{color:#172033;background:white}
</style>
