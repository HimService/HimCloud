<script setup lang="ts">
import AnnouncementBar from "@/components/AnnouncementBar.vue"
import UsageBar from "@/components/UsageBar.vue"
import {ref,watch,computed,onMounted,onUnmounted} from 'vue'
import {useRoute,useRouter} from 'vue-router'
import {Cloud,CloudDownload,House,HardDrive,Users,Images,Clock,Star,Link,Inbox,ArrowUpDown,Trash2,ChartPie,Gift,Settings,LayoutDashboard,Menu,Search,Bell,Plus,LogOut,Sun,Moon} from 'lucide-vue-next'
import {usePlayer} from '@/stores/player'
import {useExperience} from '@/stores/experience'
import {useAuthStore} from '@/stores/auth'
import {useTransferStore} from '@/stores/transfers'
import {brand} from '@/branding'
import {formatBytes} from '@/api/client'
const ux=useExperience(),auth=useAuthStore(),tasks=useTransferStore(),route=useRoute(),router=useRouter()
const player=usePlayer()
const links=[
 {to:'/',icon:House,title:'首頁'},{to:'/drives',icon:HardDrive,title:'我的硬碟'},{to:'/shared',icon:Users,title:'共用硬碟'},{to:'/photos',icon:Images,title:'相片'},
 {to:'/recent',icon:Clock,title:'最近使用'},{to:'/starred',icon:Star,title:'已加星號'},{to:'/shares',icon:Link,title:'我的分享'},{to:'/requests',icon:Inbox,title:'檔案收集'},
 {to:'/transfers',icon:ArrowUpDown,title:'傳輸中心'},{to:'/remote-downloads',icon:CloudDownload,title:'離線下載'},{to:'/trash',icon:Trash2,title:'垃圾桶'},{to:'/storage',icon:ChartPie,title:'儲存空間'},{to:'/benefits',icon:Gift,title:'方案與額度'},{to:'/settings',icon:Settings,title:'個人設定'}]
const small=ref(localStorage.getItem('compactNav')==='1'),drawer=ref(false),profile=ref(false),focused=ref(false),online=ref(navigator.onLine)
const query=ref(''),search=ref<HTMLInputElement>(),dark=ref(false)
const usage=computed(()=>auth.drives.reduce((a,d)=>a+d.used_bytes+(d.trash_bytes||0)+(d.version_bytes||0)+(d.reserved_bytes||0),0)),quota=computed(()=>auth.drives.reduce((a,d)=>a+d.quota_bytes,0))
const percent=computed(()=>quota.value>0?Math.min(100,usage.value/quota.value*100):0)
const rate=computed(()=>!quota.value?'未分配':percent.value>0&&percent.value<0.1?'< 0.1%':Number(percent.value.toFixed(1))+'%')
const quotaInfo=computed(()=> '已使用 '+formatBytes(usage.value)+'，共 '+formatBytes(quota.value)+'，剩餘 '+formatBytes(Math.max(0,quota.value-usage.value)))
const suggestions=computed(()=>[...ux.prefs.history,...ux.prefs.pins.map(x=>x.name)].filter(x=>x.toLowerCase().includes(query.value.toLowerCase())).slice(0,6))
async function logout(){player.stop();await auth.logout();window.location.replace('/login')}
function active(to:string){
 return route.path===to || (to==='/drives'&&route.name==='drive-detail') || (to==='/settings'&&route.name==='api-docs')
}
function toggle(){
 if(innerWidth<1024)drawer.value=!drawer.value
 else{small.value=!small.value;localStorage.setItem('compactNav',small.value?'1':'0')}
}
watch(()=>ux.prefs.theme,t=>{
 const choice=t==='default'?localStorage.getItem('mycloud_theme')||brand.theme:t
 dark.value=choice==='dark'||choice==='system'&&matchMedia('(prefers-color-scheme:dark)').matches
 document.documentElement.classList.toggle('dark',dark.value)
},{immediate:true})
function submit(q:string){
 query.value=q.trim()
 if(query.value){ux.prefs.history=[query.value,...ux.prefs.history.filter(x=>x!==query.value)].slice(0,10);void ux.save()}
 search.value?.blur()
 void router.push({path:'/search',query:{q:query.value}})
}
function key(e:KeyboardEvent){
 if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='k'){e.preventDefault();search.value?.focus();search.value?.select()}
 if(e.key==='Escape'){profile.value=drawer.value=false;search.value?.blur()}
}
function network(){tasks.networkChanged();online.value=navigator.onLine;if(online.value)ux.notify('已恢復連線')}
let refresh=0
function poll(){clearTimeout(refresh);refresh=window.setTimeout(()=>{if(!document.hidden)void ux.refresh().catch(()=>{})},500)}
let interval=0
watch(()=>route.fullPath,()=>{profile.value=drawer.value=false;query.value=String(route.query.q||'')},{immediate:true})
watch(()=>tasks.completedCount,(n,o)=>{if(n>o){ux.notify('檔案上傳完成');poll()
 if(ux.prefs.audio&&window.AudioContext){
  const ctx=new AudioContext(),osc=ctx.createOscillator(),gain=ctx.createGain()
  osc.frequency.value=740;gain.gain.value=.04;gain.gain.exponentialRampToValueAtTime(.001,ctx.currentTime+.16)
  osc.connect(gain).connect(ctx.destination);osc.start();osc.stop(ctx.currentTime+.18);osc.onended=()=>void ctx.close()
 }}})
watch(()=>tasks.failedCount,(n,o)=>{if(n>o)ux.notify('部分上傳失敗，請前往傳輸中心查看')})
onMounted(()=>{
 tasks.applyServerTransferConfig({mode:auth.setupStatus?.transfer_mode,chunkSizeMB:auth.setupStatus?.transfer_chunk_size_mb,concurrency:auth.setupStatus?.transfer_concurrency})
 void ux.init();poll();interval=window.setInterval(poll,60000)
 window.addEventListener('keydown',key);window.addEventListener('online',network);window.addEventListener('offline',network)
})
onUnmounted(()=>{clearInterval(interval);clearTimeout(refresh);window.removeEventListener('keydown',key);window.removeEventListener('online',network);window.removeEventListener('offline',network)})
</script>
<template>
<div class="min-h-dvh flex" @click="profile=false">
 <button v-if="drawer" aria-label="關閉導覽" class="fixed inset-0 bg-black/30 z-30 lg:hidden" @click="drawer=false"/>
 <aside :class="[small?'lg:w-[68px] mini':'lg:w-[248px]',drawer?'translate-x-0':'-translate-x-full']" class="fixed lg:sticky top-0 z-40 h-dvh w-[248px] shrink-0 lg:translate-x-0 flex flex-col bg-white dark:bg-slate-900 border-r border-slate-200 dark:border-slate-800 transition-all duration-200">
  <RouterLink to="/" class="h-16 flex items-center px-4 gap-3 shrink-0">
    <img v-if="brand.logo" class="size-9 object-contain" :src="brand.logo" alt=""><Cloud v-else class="size-9 p-2 shrink-0 bg-blue-600 text-white rounded-xl"/>
    <b class="truncate text-lg">{{brand.name}}</b>
  </RouterLink>
  <nav class="sidebar-scroll p-3 overflow-y-auto flex-1">
    <template v-for="(l,i) in links" :key="l.to">
      <hr v-if="i===4||i===8" class="my-3 border-slate-200 dark:border-slate-800">
      <RouterLink :to="l.to" :title="l.title" class="navitem" :class="{active:active(l.to)}"><component :is="l.icon" class="size-5 shrink-0"/><span>{{l.title}}</span></RouterLink>
    </template>
  </nav>
  <div class="p-3">
    <RouterLink v-if="auth.isAdmin" to="/admin" title="管理員面板" class="navitem"><LayoutDashboard class="size-5 shrink-0"/><span>管理員面板</span></RouterLink>
    <RouterLink to="/storage" :title="quotaInfo" :aria-label="quotaInfo" class="quota-card block mt-2 rounded-2xl p-3.5 border border-slate-200/80 dark:border-slate-700/70 bg-slate-50 dark:bg-slate-800/65 hover:border-blue-400 transition-colors" :class="percent>=95?'text-red-500':percent>=80?'text-amber-500':'text-blue-600 dark:text-blue-400'">
      <div class="flex items-center gap-2"><Cloud class="size-5 shrink-0"/><span class="text-sm font-semibold text-slate-800 dark:text-slate-100">儲存空間</span><span class="ml-auto rounded-md bg-current/10 px-1.5 py-0.5 text-xs font-semibold tabular-nums">{{rate}}</span></div>
      <span class="block mt-3 text-xs text-slate-500 dark:text-slate-400 tabular-nums"><strong class="text-base text-slate-900 dark:text-white">{{formatBytes(usage)}}</strong> / {{formatBytes(quota)}}</span>
      <UsageBar class="mt-2" capacity label="儲存空間使用率" :value="usage" :max="quota"/>
      <span class="block mt-2 text-xs text-slate-500 dark:text-slate-400">剩餘 {{formatBytes(Math.max(0,quota-usage))}}</span>
    </RouterLink>
  </div>
 </aside>
 <div class="flex-1 min-w-0">
  <header class="sticky top-0 z-20 flex items-center gap-3 sm:gap-5 h-16 px-4 lg:px-8 bg-white/95 dark:bg-slate-900/95 border-b border-slate-200 dark:border-slate-800">
   <button aria-label="切換導覽" @click="toggle"><Menu class="size-5"/></button>
   <form @submit.prevent="submit(query)" class="relative flex-1 max-w-2xl mr-auto min-w-0">
    <Search class="absolute size-4 left-3 top-3 text-slate-400"/>
    <input ref="search" type="search" v-model="query" placeholder="搜尋所有硬碟" aria-label="搜尋所有硬碟" class="w-full bg-slate-100 dark:bg-slate-800 rounded-xl h-10 pl-10 pr-3 text-sm" @focus="focused=true" @blur="focused=false">
    <div v-if="focused&&suggestions.length" class="absolute top-11 w-full panel shadow-xl">
     <button v-for="s in suggestions" :key="s" type="button" class="block p-2 text-sm text-left w-full truncate" @mousedown.prevent @click="submit(s)">{{s}}</button>
    </div>
   </form>
   <RouterLink to="/transfers" title="傳輸中心" class="flex text-xs gap-1"><ArrowUpDown class="size-5"/>{{tasks.activeCount||(tasks.isPreparing?'…':'')}}</RouterLink>
   <RouterLink to="/notifications" title="通知中心" class="relative"><Bell class="size-5"/><i v-if="ux.unread&&ux.prefs.alerts" class="absolute right-0 top-0 size-2 rounded-full bg-red-500"/></RouterLink>
   <button @click.stop="profile=!profile" class="rounded-full size-9 bg-blue-600 text-white font-semibold" aria-label="帳號選單"><img v-if="typeof ux.prefs.avatar==='string'&&ux.prefs.avatar?.startsWith('data:image/jpeg;base64,')" :src="ux.prefs.avatar" class="rounded-full size-9" alt=""><template v-else>{{(ux.prefs.nickname||auth.user?.username||'').slice(0,1).toUpperCase()}}</template></button>
   <div v-if="profile" class="panel absolute right-4 top-14 w-60 shadow-lg" @click.stop>
    <b class="block truncate p-2">{{auth.user?.username}}</b>
    <RouterLink to="/settings" class="navitem"><Settings/>個人設定</RouterLink>
    <button class="navitem" @click="ux.prefs.theme=dark?'light':'dark';ux.save()"><Sun v-if="dark"/><Moon v-else/>切換外觀</button>
    <button class="navitem" @click="logout"><LogOut/>登出</button>
   </div>
  </header>
  <RouterLink v-if="tasks.missingCount && route.name !== 'transfers'" to="/transfers" class="block bg-blue-50 text-blue-800 dark:bg-blue-950 dark:text-blue-200 text-sm p-2 text-center">
    有 {{ tasks.missingCount }} 個未完成的上傳 · 前往傳輸中心選取原檔續傳 →
  </RouterLink>
  <p v-if="!online" class="bg-amber-100 text-amber-900 text-sm p-2 text-center">網路已中斷，連線恢復後會自動繼續上傳</p>
  <RouterLink v-if="(tasks.activeCount||tasks.isPreparing)&&route.name!=='drive-detail'&&route.name!=='transfers'" to="/transfers" class="fixed z-30 bottom-24 lg:bottom-6 right-5 panel shadow-lg text-sm">
    <template v-if="tasks.activeCount">上傳 {{tasks.overallPercent}}% · {{formatBytes(tasks.totalSpeedBps)}}/s · 排隊 {{tasks.queuedCount}}<template v-if="tasks.isPreparing"> · 準備中</template></template>
    <template v-else>正在準備上傳佇列{{ tasks.preparingFileCount ? `（${tasks.preparingFileCount} 個檔案）` : '' }}...</template>
  </RouterLink>
  <main class="p-4 lg:p-8 pb-24"><AnnouncementBar/><RouterView v-slot="{Component}"><component :is="Component" :key="route.name" class="page-in"/></RouterView></main>
 </div>
 <nav class="fixed bottom-0 inset-x-0 lg:hidden z-20 bg-white dark:bg-slate-900 flex justify-around py-3 text-xs">
   <RouterLink v-for="i in [0,1,2,11]" :key="i" :to="links[i].to" :style="{order:i<2?i:4+i}" class="grid justify-items-center gap-1" :class="{'text-blue-600':active(links[i].to)}"><component :is="links[i].icon" class="size-5"/>{{links[i].title}}</RouterLink>
   <RouterLink
     :to="route.name === 'drive-detail' ? { path: route.path, query: { ...route.query, action: 'upload' } } : '/?new=1'"
     class="order-3 bg-blue-600 text-white rounded-full p-2.5"
     aria-label="新增"
   ><Plus/></RouterLink>
 </nav>
 <div v-if="player.index>=0" class="fixed bottom-20 lg:bottom-4 left-1/2 -translate-x-1/2 z-30 flex flex-wrap items-center justify-center gap-2 panel shadow-xl max-w-[94vw] w-max text-sm">
 <select class="field max-w-44" :value="player.index" @change="player.play(Number(($event.target as HTMLSelectElement).value))"><option v-for="(f,i) in player.queue" :key="f.id" :value="i">{{f.name}}</option></select>
 <audio v-if="player.url" :src="player.url" :loop="player.repeat" autoplay controls @ended="player.next" class="max-w-full h-9"/>
 <span v-if="player.error">{{player.error}}</span>
 <button @click="player.play(player.index-1)">上一首</button><button @click="player.next">下一首</button>
 <button :class="{'text-blue-500':player.shuffle}" @click="player.shuffle=!player.shuffle">隨機</button><button :class="{'text-blue-500':player.repeat}" @click="player.repeat=!player.repeat">單曲循環</button><button aria-label="關閉播放" @click="player.stop">✕</button>
 </div>
 <div v-if="ux.toast" role="status" class="fixed left-1/2 -translate-x-1/2 z-[100] bg-slate-800 text-white rounded-xl shadow-xl p-4 text-sm flex gap-4" :class="player.index>=0?'bottom-40 lg:bottom-20':'bottom-24 lg:bottom-6'">
 {{ux.toast}}<button v-if="ux.undo" class="text-blue-200" @click="ux.revert">復原</button><button @click="ux.toast=''">✕</button>
 </div>
</div>
</template>
<style scoped>
@reference "tailwindcss";
@custom-variant dark (&:where(.dark, .dark *));
.navitem{@apply flex w-full items-center gap-3 px-3 py-2.5 text-sm rounded-xl font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors;}
.navitem.active{@apply bg-blue-50 text-blue-700 dark:bg-blue-950 dark:text-blue-200;}
@media(min-width:1024px){.mini span,.mini b{display:none}.mini .navitem{justify-content:center}.mini .quota-card{padding:11px 7px}.mini .quota-card>div:first-child{justify-content:center}}
.sidebar-scroll { scrollbar-width: none; }
.sidebar-scroll::-webkit-scrollbar { display: none; }
</style>