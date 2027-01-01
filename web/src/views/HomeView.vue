<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import {computed,onMounted,ref} from 'vue'
import {Upload,FolderUp,FolderPlus,FilePlus,Inbox,HardDrive,PinOff} from 'lucide-vue-next'
import {useRouter} from 'vue-router'
import {useExperience,type Entry} from '@/stores/experience'
import {useAuthStore} from '@/stores/auth'
import {type Drive,apiRequest,formatBytes} from '@/api/client'
import Thumb from '@/components/Thumb.vue'
import FilePreviewModal from '@/components/FilePreviewModal.vue'
const ux=useExperience(),auth=useAuthStore(),router=useRouter()
const actions=[['upload','上傳檔案',Upload],['directory','上傳資料夾',FolderUp],['folder','新增資料夾',FolderPlus],['text','新增文字檔',FilePlus],['request','建立檔案收集',Inbox]] as const
const drive=ref(auth.drives[0]?.id||''),recent=ref<Entry[]>([]),preview=ref<Entry|null>(null),loading=ref(true)
function used(d:Drive){return d.used_bytes+(d.trash_bytes||0)+(d.version_bytes||0)+(d.reserved_bytes||0)}
function rate(d:Drive){
 if(!d.quota_bytes)return '未分配'
 const n=used(d)*100/d.quota_bytes
 return n>0&&n<.1?'< 0.1%':Number(n.toFixed(1))+'%'
}
const free=computed(()=>auth.drives.reduce((v,d)=>v+Math.max(0,d.quota_bytes-d.used_bytes-(d.version_bytes||0)-(d.trash_bytes||0)-(d.reserved_bytes||0)),0))
const hour=new Date().getHours()
function open(f:Entry){
 if(f.is_dir)void router.push({path:'/drives/'+f.drive_id,query:{folder:f.id,label:f.name}})
 else preview.value=f
}
onMounted(async()=>{
 try{
 await auth.loadUserDrives()
 if(!auth.drives.some(d=>d.id===drive.value))drive.value=auth.drives[0]?.id||''
 recent.value=(await apiRequest<{files:Entry[]}>('/api/v1/files/recent')).files||[]
 }catch{ux.notify('無法載入首頁資料')}finally{loading.value=false}
})
</script>
<template>
<div class="max-w-7xl mx-auto space-y-8">
 <header class="flex justify-between flex-wrap gap-4 items-center">
 <div><h1 class="text-2xl font-bold tracking-tight">{{hour<12?'早安':hour<18?'午安':'晚上好'}}，{{ux.prefs.nickname||auth.user?.username}}</h1>
 <p class="mt-2 text-sm text-slate-500">{{auth.drives.length}} 個個人硬碟 · 尚有 {{formatBytes(free)}} 可用</p></div>
 <RouterLink to="/settings" class="field">自訂首頁</RouterLink>
 </header>
 <section v-if="drive" class="panel flex flex-wrap items-center gap-3" :class="{'ring-2 ring-blue-500':$route.query.new}">
 <select v-model="drive" aria-label="目標硬碟" class="field"><option v-for="d in auth.drives" :key="d.id" :value="d.id">{{d.name}}</option></select>
 <RouterLink :to="{path:'/drives/'+drive,query:{action:'camera'}}" class="lg:hidden field">拍照</RouterLink>
 <RouterLink v-for="[action,label,icon] in actions" :key="action" :to="{path:'/drives/'+drive,query:{action}}" class="inline-flex items-center gap-2 text-sm px-3 py-2 rounded-xl" :class="action==='upload'?'action':'hover:bg-blue-50 dark:hover:bg-blue-950'"><component :is="icon" class="size-4"/>{{label}}</RouterLink>
 </section>
 <p v-else-if="!loading" class="panel">尚未分配個人硬碟。可從共用硬碟查看已授權的空間。</p>
 <div class="flex flex-col gap-8">
 <section v-if="ux.prefs.showDrives" :style="{order:ux.prefs.order.indexOf('我的硬碟')}">
 <div class="flex justify-between items-center mb-4"><h2 class="section-title">我的硬碟</h2><RouterLink :to="{name:'drives',query:{overview:'1'}}" class="text-sm text-blue-500">管理硬碟 →</RouterLink></div>
 <div class="grid sm:grid-cols-2 xl:grid-cols-3 gap-4">
 <RouterLink v-for="d in auth.drives" :key="d.id" :to="'/drives/'+d.id" class="panel hover:border-blue-500">
 <div class="flex items-center gap-3"><HardDrive class="size-10 rounded-xl p-2 bg-blue-50 text-blue-600"/><b class="truncate">{{d.name}}</b>
 <span class="ml-auto shrink-0 rounded-full px-2.5 py-1 text-xs font-semibold tabular-nums" :class="!d.quota_bytes?'text-slate-500':used(d)>=d.quota_bytes*.95?'bg-rose-500/10 text-rose-600 dark:text-rose-400':used(d)>=d.quota_bytes*.8?'bg-amber-500/10 text-amber-700 dark:text-amber-400':'bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-300'">{{rate(d)}}</span></div>
 <div class="mt-5 mb-2.5 flex flex-wrap justify-between items-baseline gap-1 text-xs text-slate-500 dark:text-slate-400 tabular-nums">
 <span><strong class="text-base text-slate-900 dark:text-slate-100">{{formatBytes(used(d))}}</strong> / {{formatBytes(d.quota_bytes)}}</span>
 <span>剩餘 {{formatBytes(Math.max(0,d.quota_bytes-used(d)))}}</span>
 </div>
 <UsageBar capacity :label="d.name+' 容量使用率'" :value="used(d)" :max="d.quota_bytes"/>
 </RouterLink></div></section>
 <section v-for="block in [{title:'快速存取',items:ux.prefs.pins,show:ux.prefs.showPins},{title:'最近使用',items:recent.slice(0,ux.prefs.recent),show:ux.prefs.showRecent}].filter(b=>b.show)" :key="block.title" :style="{order:ux.prefs.order.indexOf(block.title)}">
 <h2 class="section-title mb-4">{{block.title}}</h2>
 <div class="tile-grid">
 <div v-for="f in block.items" :key="f.id" class="panel p-3 hover:border-blue-500 relative">
 <button class="block w-full text-left" @click="open(f)"><Thumb :file="f" class="h-28"/><span class="block truncate mt-3 text-sm font-medium">{{f.name}}</span></button>
 <button v-if="block.title==='快速存取'" class="absolute right-4 top-4 rounded-lg p-2 bg-white text-slate-700" title="取消釘選" @click="ux.pin(f)"><PinOff class="size-4"/></button>
 </div></div>
 <p v-if="!block.items.length" class="panel text-sm text-slate-500" :class="{'animate-pulse':loading}">{{loading?'載入中…':block.title==='快速存取'?'在硬碟裡對檔案或資料夾按右鍵，即可釘選到這裡。':'還沒有最近使用的檔案。'}}</p>
 </section>
 </div>
 <FilePreviewModal :file="preview" @close="preview=null"/>
</div>
</template>