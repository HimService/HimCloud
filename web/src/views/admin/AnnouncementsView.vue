<script setup lang="ts">
import {computed,ref,onMounted,onUnmounted} from 'vue'
import {Plus,Megaphone,Trash2,Pencil} from 'lucide-vue-next'
import {apiRequest} from '@/api/client'
import {kinds,scopes,type Notice,type Feed} from '@/announcements'
import {useConfirm} from '@/composables/useConfirm'
const {confirmDelete}=useConfirm()
const root='/api/v1/admin/',url=root+'announcements'
const blank=():Notice=>({id:'',revision:0,title:'',body:'',kind:'notice',scope:'all',targets:[],start:0,end:0,dismissible:true})
const draft=ref(blank()),list=ref<Notice[]>([]),modal=ref(false),busy=ref(false),error=ref(''),now=ref(0),start=ref(''),end=ref(''),search=ref('')
type Item={id:string;name?:string;username?:string;email?:string;region?:string}
const options=ref<Record<string,Item[]>>({all:[],node:[],user:[],plan:[]})
const label=(i:Item)=>[i.name||i.username,i.email||i.region].filter(Boolean).join(' · ')
const choices=computed(()=>options.value[draft.value.scope].filter(i=>label(i).toLowerCase().includes(search.value.toLowerCase())))
const local=(t:number)=>t?new Date(t*1000-new Date(t*1000).getTimezoneOffset()*60000).toISOString().slice(0,19):''
const stamp=(v:string)=>v?Math.floor(Date.parse(v)/1000):0
const display=(v:number)=>v?new Date(v*1000).toLocaleString('zh-TW',{hour12:false}):'無期限'
const status=(n:Notice)=>n.start>now.value?'已排程':n.end&&n.end<=now.value?'已到期':'發布中'
function edit(n=blank()){
 draft.value={...n,targets:[...(n.targets||[])]};start.value=local(n.start);end.value=local(n.end);search.value='';error.value='';modal.value=true
}
async function load(){
 const f=await apiRequest<Feed>(url);list.value=f.announcements;now.value=f.now
}
let timer=0
onMounted(async()=>{
 timer=window.setInterval(()=>now.value++,1000)
 try{await Promise.all([load(),...['user','node','plan'].map(async k=>{
 const key=k+'s';options.value[k]=(await apiRequest<Record<string,Item[]>>(root+key))[key]||[]
 })])}catch(e){error.value=String(e)}
})
onUnmounted(()=>clearInterval(timer))
async function save(){
 const n={...draft.value,start:stamp(start.value),end:stamp(end.value)}
 if(n.scope!=='all'&&!n.targets.length){error.value='請至少選擇一個對象';return}
 if(n.end&&n.end<=(n.start||now.value)){error.value='到期時間須晚於發布時間';return}
 busy.value=true;error.value=''
 try{await apiRequest(url+(n.id?'/'+n.id:''),{method:n.id?'PUT':'POST',body:JSON.stringify(n)});modal.value=false;await load()}
 catch(e){error.value=String(e)}finally{busy.value=false}
}
async function remove(n:Notice){
 if(!await confirmDelete({title:'刪除公告',message:'確定刪除「'+n.title+'」？',detail:'將停止顯示並移除公告紀錄。',confirmText:'刪除公告'}))return
 try{await apiRequest(url+'/'+n.id+'?revision='+n.revision,{method:'DELETE'});await load()}catch(e){error.value=String(e)}
}
</script>
<template>
<div class="max-w-5xl mx-auto space-y-5">
 <header class="flex justify-between items-center gap-3"><div><h1 class="text-2xl font-bold">公告管理</h1><p class="text-sm mt-1 text-slate-500">安排維護、故障通知與產品更新。時間依本機時區顯示。</p></div>
 <button class="primary" @click="edit()"><Plus class="size-4"/>新增公告</button></header>
 <p v-if="error&&!modal" class="text-red-500">{{ error }}</p>
 <div v-if="!list.length" data-announcement class="card py-16 text-center text-slate-500"><Megaphone class="mx-auto mb-3"/>目前沒有公告</div>
 <article v-for="n in list" :key="n.id" data-announcement class="card p-5">
  <div class="flex items-start gap-3"><div class="flex-1 min-w-0 break-words">
  <div class="flex gap-3 items-center text-xs font-medium"><span class="bg-blue-500/10 text-blue-500 rounded-md px-2 py-1">{{ status(n) }}</span>{{ kinds[n.kind] }} · {{ scopes[n.scope] }} {{ n.targets?.length||'' }} · {{ n.dismissible?'允許關閉':'固定顯示' }}</div>
  <h2 class="font-bold mt-3">{{ n.title }}</h2><p class="whitespace-pre-wrap text-sm mt-1 line-clamp-3">{{ n.body }}</p>
  <p class="text-xs text-slate-500 mt-4">{{ display(n.start) }} 至 {{ display(n.end) }}</p></div>
  <button title="編輯" class="p-2 text-blue-500" @click="edit(n)"><Pencil class="size-4"/></button><button title="刪除" class="p-2 text-red-500" @click="remove(n)"><Trash2 class="size-4"/></button></div>
 </article>
 <div v-if="modal" class="fixed inset-0 bg-slate-950/60 z-50 grid place-items-center p-4">
 <form data-announcement class="card p-6 w-full max-w-xl max-h-[92dvh] overflow-auto space-y-4 text-sm" @submit.prevent="save">
 <h2 class="font-bold text-lg">{{ draft.id?'編輯公告':'新增公告' }}</h2>
 <div class="grid grid-cols-2 gap-3"><label>類型<select v-model="draft.kind"><option v-for="(v,k) in kinds" :key="k" :value="k">{{ v }}</option></select></label>
 <label>發布對象<select v-model="draft.scope" @change="draft.targets=[];search=''"><option v-for="(v,k) in scopes" :key="k" :value="k">{{ v }}</option></select></label></div>
 <div v-if="draft.scope!=='all'">
 <input v-model="search" placeholder="搜尋對象，可複選"/>
 <div class="max-h-32 overflow-auto py-2"><label v-for="i in choices" :key="i.id" class="block py-1"><input type="checkbox" :value="i.id" v-model="draft.targets"/> {{ label(i) }}</label></div>
 已選 {{ draft.targets.length }} 個 <button type="button" class="text-blue-500" @click="draft.targets=[]">清空</button>
 <span v-if="draft.scope==='node'"> · 包含硬碟擁有者與共用成員</span></div>
 <label>標題<input required maxlength="100" v-model.trim="draft.title"/></label>
 <label>公告內容<textarea required rows="5" maxlength="5000" v-model="draft.body"/></label>
 <div class="grid sm:grid-cols-2 gap-3"><label>發布時間（空白立即）<input type="datetime-local" step="1" v-model="start"/></label><label>到期時間（空白永久）<input type="datetime-local" step="1" v-model="end"/></label></div>
 <label><input type="checkbox" v-model="draft.dismissible"/> 允許使用者關閉</label>
 <p v-if="draft.id" class="text-xs text-slate-500">儲存後，先前關閉此公告的使用者也會再次看到。</p>
 <p v-if="error" class="text-red-500">{{ error }}</p>
 <div class="flex gap-4 justify-end"><button type="button" :disabled="busy" @click="modal=false">取消</button><button class="primary" :disabled="busy">{{ draft.id?'儲存變更':stamp(start)>now?'排程發布':'立即發布' }}</button></div>
 </form></div>
</div>
</template>
<style scoped>
.card{border:1px solid #94a3b844;border-radius:18px;background:white}
:global(.dark .card[data-announcement]){background:#0f172a}
.primary{display:flex;gap:6px;align-items:center;white-space:nowrap;background:#2563eb;color:white;font-size:14px;border-radius:10px;padding:10px 16px}
label{display:block;min-width:0}
input:not([type=checkbox]),textarea,select{display:block;width:100%;border-radius:9px;border:1px solid #94a3b880;padding:9px;margin-top:5px;background:transparent}
option{color:#0f172a;background:white}
</style>