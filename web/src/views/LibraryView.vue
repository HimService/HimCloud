<script setup lang="ts">
import UsageBar from "@/components/UsageBar.vue"
import {computed,onMounted,onUnmounted,ref,shallowRef,watch} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {apiRequest,formatBytes,type Drive} from '@/api/client'
import {useExperience,type Entry} from '@/stores/experience'
import {useAuthStore} from '@/stores/auth'
import DriveCard from '@/components/DriveCard.vue'
import Thumb from '@/components/Thumb.vue'
import FilePreviewModal from '@/components/FilePreviewModal.vue'
const route=useRoute(),router=useRouter(),ux=useExperience(),auth=useAuthStore()
const mode=String(route.name),title=({storage:'儲存空間',shared:'共用硬碟',photos:'相片與影片',notifications:'通知中心',search:'搜尋結果'} as Record<string,string>)[mode]
const shareIds=ref(new Set<string>()),shareFilter=ref(false),ownerFilter=ref(''),until=ref(''),upper=ref(0)
const entries=shallowRef<Entry[]>([]),shared=ref<Drive[]>([]),preview=ref<Entry|null>(null)
const busy=ref(true),error=ref(''),kind=ref(''),drive=ref(''),tag=ref(''),starred=ref(false),after=ref(''),size=ref(0),limit=ref(48),filter=ref('全部'),selected=ref<string[]>([])
const controller=new AbortController()
const types=['圖片','影片','音樂','文件','壓縮檔','其他','資料夾']
function category(f:Entry){
 if(f.is_dir)return '資料夾'
 const ext=f.name.toLowerCase().split('.').pop()||''
 return types[['png jpg jpeg gif webp avif heic bmp svg','mp4 mov webm avi mkv m4v','ogg mp3 wav flac m4a','doc docx txt pdf ppt pptx xlsx xls md csv','zip rar 7z gz tar'].findIndex(g=>g.split(' ').includes(ext))]||'其他'
}
const allDrives=computed(()=>[...auth.drives,...shared.value])
const paths=computed(()=>new Map(entries.value.map(x=>[x.id,x])))
function path(f:Entry){
 const names=[f.name];let parent=paths.value.get(f.parent_id)
 while(parent&&names.length<64){names.unshift(parent.name);parent=paths.value.get(parent.parent_id)}
 return [allDrives.value.find(d=>d.id===f.drive_id)?.name,...names].join(' / ')
}
const duplicate=computed(()=>{
 const seen=new Set<string>(),dups=new Set<string>()
 for(const f of entries.value)if(!f.is_dir&&f.sha256){if(seen.has(f.sha256))dups.add(f.sha256);seen.add(f.sha256)}
 return dups
})
const totals=computed(()=>{
 const map=new Map<string,number>()
 for(const f of entries.value)if(!f.is_dir)map.set(category(f),(map.get(category(f))||0)+f.size_bytes)
 for(const d of auth.drives)for(const [key,n] of [['歷史版本',d.version_bytes],['垃圾桶',d.trash_bytes]] as const) map.set(key,(map.get(key)||0)+(n||0))
 return [...map].sort((a,b)=>b[1]-a[1])
})
const quota=computed(()=>auth.drives.reduce((v,d)=>v+d.quota_bytes,0))
const needle=computed(()=>String(route.query.q||'').split(/\s+/).find(t=>!t.includes(':'))||'')
function fragments(name:string){
 const i=name.toLowerCase().indexOf(needle.value.toLowerCase())
 return !needle.value||i<0?[name]:[name.slice(0,i),name.slice(i,i+needle.value.length),name.slice(i+needle.value.length)]
}
const results=computed(()=>{
 const aliases:Record<string,string>={video:'影片',image:'圖片',audio:'音樂',folder:'資料夾',document:'文件',archive:'壓縮檔'}
 const rules=String(route.query.q||'').toLowerCase().split(/\s+/).filter(Boolean).map(t=>{
  const m=t.match(/^size:([<>])([\d.]+)(gb|mb|kb|b)$/)
  if(m){const n=Number(m[2])*1024**['b','kb','mb','gb'].indexOf(m[3]);return (f:Entry)=>m[1]==='>'?f.size_bytes>n:f.size_bytes<n}
  const [k,v]=t.split(':')
  if(k==='after'&&v)return(f:Entry)=>f.updated_at>=v
  if(k==='type'&&aliases[v])return(f:Entry)=>category(f)===aliases[v]
  if((k==='type'||k==='ext')&&v)return(f:Entry)=>f.name.toLowerCase().endsWith('.'+v)
  return(f:Entry)=>{
   const name=f.name.toLowerCase()
   if(name.includes(t))return true
   if(t.length<3)return false
   let i=0
   for(const c of name)if(c===t[i]&&++i===t.length)return true
   return false
  }
 })
 return entries.value.filter(f=>{
  if(shareFilter.value&&!shareIds.value.has(f.id)||ownerFilter.value&&!auth.drives.some(d=>d.id===f.drive_id)!==(ownerFilter.value==='shared')||until.value&&f.updated_at.slice(0,10)>until.value||upper.value>0&&f.size_bytes>upper.value*1048576)return false
  if(mode==='photos'&&!['圖片','影片'].includes(category(f)))return false
  if(mode==='storage'&&(f.is_dir||filter.value==='重複檔案'&&!duplicate.value.has(f.sha256||'')||filter.value==='大型檔案'&&f.size_bytes<104857600||filter.value==='一年未修改'&&Date.parse(f.updated_at)>Date.now()-31536000000))return false
  return (!drive.value||drive.value===f.drive_id)&&(!kind.value||category(f)===kind.value)&&(!tag.value||ux.prefs.tags[f.id]?.includes(tag.value))&&(!starred.value||f.is_starred)&&f.updated_at>=after.value&&f.size_bytes>=size.value*1048576&&rules.every(test=>test(f))
 }).sort((a,b)=>mode==='storage'?filter.value==='重複檔案'?(a.sha256||'').localeCompare(b.sha256||''):b.size_bytes-a.size_bytes:b.updated_at.localeCompare(a.updated_at))
})
watch(results,()=>{limit.value=48;selected.value=[]})
function openShared(d:Drive){void router.push('/drives/'+d.id)}
function open(f:Entry){
 if(f.is_dir)void router.push({path:'/drives/'+f.drive_id,query:{folder:f.id,label:f.name}})
 else preview.value=f
}
function step(delta:number){
 const a=results.value.filter(f=>!f.is_dir),i=a.findIndex(f=>f.id===preview.value?.id)
 if(a.length)preview.value=a[(i+delta+a.length)%a.length]
}
let swipe=0
function touchStart(e:TouchEvent){swipe=e.touches.length===1?e.touches[0].clientX:-1}
function touchEnd(e:TouchEvent){
 if(mode!=='photos'||!preview.value||swipe<0||e.touches.length)return
 const dx=e.changedTouches[0].clientX-swipe
 if(Math.abs(dx)>100)step(dx<0?1:-1)
}
function arrows(e:KeyboardEvent){
 if(preview.value&&mode==='photos'&&['ArrowLeft','ArrowRight'].includes(e.key))step(e.key==='ArrowRight'?1:-1)
 if(e.key==='Escape')preview.value=null
}
async function load(){
 busy.value=true;error.value=''
 try{
  if(mode==='notifications'){await ux.refresh();return}
  await auth.loadUserDrives()
  if(mode!=='storage')shared.value=(await apiRequest<{drives:Drive[]}>('/api/v1/drives/shared')).drives||[]
  if(mode==='shared')return
  if(mode==='search'){
   const res=await apiRequest<{shares:{file_id:string;revoked:boolean;expires_at?:string;share_type:string}[]}>('/api/v1/shares')
   shareIds.value=new Set((res.shares||[]).filter(x=>!x.revoked&&(!x.expires_at||Date.parse(x.expires_at)>Date.now())&&x.share_type!=='request').map(x=>x.file_id))
  }
  const list:Entry[]=[]
  let cursor=''
  do{
   const r=await apiRequest<{files:Entry[];cursor:string}>('/api/v1/me/catalog?own='+(mode==='storage'?1:0)+'&cursor='+encodeURIComponent(cursor),{signal:controller.signal})
   list.push(...(r.files||[]));cursor=r.cursor
  }while(cursor)
  entries.value=list
 }catch(e){error.value=String(e)}finally{busy.value=false}
}
async function clean(){
 const ids=[...selected.value]
 if(!ids.length||!window.confirm('將勾選的 '+ids.length+' 個檔案移至垃圾桶？清空垃圾桶後才會釋放空間。'))return
 busy.value=true
 const groups=new Map<string,string[]>()
 for(const id of ids){
  const d=paths.value.get(id)?.drive_id
  if(d){if(!groups.has(d))groups.set(d,[]);groups.get(d)!.push(id)}
 }
 const done:{drive:string;ids:string[]}[]=[]
 const change=(drive:string,ids:string[],trash:boolean)=>apiRequest('/api/v1/files/batch-trash',{method:'POST',body:JSON.stringify({drive,ids,trash})})
 try{
  for(const [drive,items] of groups)for(let i=0;i<items.length;i+=10000){
   const batch=items.slice(i,i+10000)
   await change(drive,batch,true)
   done.push({drive,ids:batch})
  }
 }catch{ux.notify('部分操作失敗')}
 await load()
 const count=done.reduce((sum,g)=>sum+g.ids.length,0)
 if(count)ux.notify('已移至垃圾桶 '+count+' / '+ids.length,async()=>{for(const g of done)await change(g.drive,g.ids,false);if(!controller.signal.aborted)await load()})
}
onMounted(()=>{void load();window.addEventListener('keydown',arrows)})
onUnmounted(()=>{controller.abort();window.removeEventListener('keydown',arrows)})
</script>
<template>
<div class="max-w-6xl mx-auto space-y-5">
 <header class="flex justify-between items-center"><h1 class="text-2xl font-bold">{{title}}</h1><button v-if="mode==='notifications'" class="field" @click="ux.prefs.read=new Date().toISOString();ux.prefs.dismissed=ux.notices.map(n=>n.id);ux.save()">全部標為已讀</button></header>
 <p v-if="busy" class="panel animate-pulse">正在整理資料…</p>
 <p v-else-if="error" role="alert" class="panel text-red-500">{{error}} <button @click="load">重試</button></p>
 <section v-else-if="mode==='notifications'" class="panel">
 <RouterLink v-for="n in ux.notices" :key="n.id" :to="n.link" class="block py-3 text-sm" :class="{'text-amber-600':!ux.prefs.dismissed.includes(n.id)}">{{n.message}} →</RouterLink>
 <p v-if="!ux.logs.length&&!ux.notices.length">目前沒有新活動</p>
 <div v-for="l in ux.logs" :key="l.id" class="py-4 border-b border-slate-200/30 text-sm">
 <b :class="{'text-blue-500':Date.parse(l.created_at)>(Date.parse(ux.prefs.read)||0)}">{{l.action}}</b> · {{new Date(l.created_at).toLocaleString(ux.prefs.locale,{timeZone:ux.prefs.zone})}}<p class="mt-1 break-all">{{l.detail}}</p>
 </div></section>
 <section v-else-if="mode==='shared'" class="grid sm:grid-cols-2 xl:grid-cols-3 gap-5">
 <p v-if="!shared.length">尚無共用硬碟</p>
 <DriveCard v-for="d in shared" :key="d.id" :drive="d" :current-user-id="auth.user?.id" readonly-card @open="openShared"/>
 </section>
 <template v-else>
 <section v-if="mode==='storage'" class="panel space-y-4">
 <h2 class="section-title">個人硬碟 · 總容量 {{formatBytes(quota)}}</h2>
 <div v-for="[k,n] in totals" :key="k" class="flex items-center gap-4 text-sm"><span class="w-20">{{k}}</span><UsageBar class="min-w-0 flex-1" :label="k+'占總容量比例'" :max="quota" :value="n"/><span class="w-20 text-right text-xs tabular-nums">{{formatBytes(n)}}</span></div>
 <div class="flex gap-2 flex-wrap"><button v-for="s in ['全部','重複檔案','大型檔案','一年未修改']" :key="s" :class="filter===s?'action':'field'" @click="filter=s">{{s}}</button><RouterLink to="/trash" class="field">管理垃圾桶</RouterLink></div>
 <p v-if="filter==='重複檔案'" class="text-sm">依 SHA-256 排列內容相同的檔案。請逐組確認要保留的副本。</p>
 <button v-if="selected.length" class="action" @click="clean">移至垃圾桶（{{selected.length}}）</button>
 </section>
 <div class="flex flex-wrap items-center gap-2">
 <select v-model="drive" class="field"><option value="">全部硬碟</option><option v-for="d in allDrives" :key="d.id" :value="d.id">{{d.name}}</option></select>
 <select v-model="kind" class="field"><option value="">所有類型</option><option v-for="t in types" :key="t">{{t}}</option></select>
 <input v-model="after" type="date" aria-label="修改時間起點" class="field">
 <input v-model.number="size" class="field w-20" type="number" min="0" aria-label="最小 MB"> MB 以上
 <template v-if="mode==='search'">
 <input v-model.number="upper" class="field w-20" type="number" min="0" aria-label="最大 MB"> MB 以下（0 不限）
 <label>截止 <input v-model="until" class="field" type="date"></label>
 <select v-model="ownerFilter" class="field"><option value="">所有擁有者</option><option value="own">自己</option><option value="shared">其他使用者</option></select>
 <label><input type="checkbox" v-model="shareFilter"> 我已分享</label></template>
 <input v-model="tag" class="field w-28" placeholder="標籤">
 <label class="text-sm"><input type="checkbox" v-model="starred"> 已加星號</label>
 </div>
 <p class="text-sm text-slate-500">{{results.length}} 個項目 <span v-if="mode==='search'"> · 支援 type:video、ext:zip、size:&gt;1GB、after:2026-01-01</span></p>
 <div :class="mode==='photos'?'tile-grid':'panel'">
 <div v-for="f in results.slice(0,limit)" :key="f.id" class="flex items-center gap-3 py-2">
 <input v-if="mode==='storage'" type="checkbox" v-model="selected" :value="f.id" :aria-label="f.name">
 <button class="min-w-0 flex-1 flex gap-3 text-left items-center" :class="{'flex-col':mode==='photos'}" @click="open(f)">
 <Thumb :file="f" :class="mode==='photos'?'h-40 w-full':'size-12 shrink-0'"/>
 <span class="min-w-0 w-full"><b class="block truncate text-sm"><span v-for="(p,i) in fragments(f.name)" :key="i" :class="{'bg-amber-200 text-slate-900':i===1}">{{p}}</span></b><small class="block text-slate-500 truncate" :title="path(f)">{{path(f)}}</small><small v-if="filter==='重複檔案'">{{f.sha256?.slice(0,12)}}</small></span>
 <span v-if="mode!=='photos'" class="text-xs shrink-0">{{f.is_dir?'資料夾':formatBytes(f.size_bytes)}}</span>
 </button></div>
 <p v-if="!results.length" class="text-slate-500 text-sm">沒有符合條件的檔案</p>
 </div>
 <button v-if="limit<results.length" class="field" @click="limit+=48">顯示更多</button>
 <FilePreviewModal @touchstart="touchStart" @touchend="touchEnd" :file="preview" @close="preview=null"/>
 <div v-if="preview&&mode==='photos'" class="fixed bottom-2 left-1/2 -translate-x-1/2 z-[60] flex gap-3"><button class="field" @click="step(-1)">上一張</button><button class="field" @click="step(1)">下一張</button></div>
 </template>
</div>
</template>