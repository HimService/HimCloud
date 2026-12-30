<script setup lang="ts">
import {ref,onMounted,onUnmounted} from 'vue'
import {Megaphone,TriangleAlert,Wrench,NotebookText,X} from 'lucide-vue-next'
import {apiRequest} from '@/api/client'
import {kinds,type Notice,type Feed} from '@/announcements'
const icons={emergency:TriangleAlert,maintenance:Wrench,notice:Megaphone,release:NotebookText}
const items=ref<Notice[]>([]),error=ref('')
let timer=0, generation=0,offset=0
async function update(){
 const g=++generation
 try{
  const f=await apiRequest<Feed>('/api/v1/announcements')
  if(g!==generation)return
  offset=f.now-Date.now()/1000
  items.value=f.announcements
 }catch{expire()}
}
function expire(){items.value=items.value.filter(n=>!n.end||n.end>Date.now()/1000+offset)}
async function dismiss(n:Notice){
 try{await apiRequest('/api/v1/announcements/'+encodeURIComponent(String(n.id))+'/dismiss?revision='+encodeURIComponent(String(n.revision)),{method:'POST'});error.value='';items.value=items.value.filter(i=>i.id!==n.id)}
 catch(e){error.value=String(e)}
 await update()
}
onMounted(()=>{void update();let ticks=0;timer=window.setInterval(()=>{expire();if(++ticks%20===0)void update()},1000);window.addEventListener('focus',update)})
onUnmounted(()=>{generation++;clearInterval(timer);window.removeEventListener('focus',update)})
</script>
<template>
<section v-if="items.length" aria-live="polite" class="mb-5 space-y-3">
 <article v-for="n in items" :key="n.id" :class="n.kind" class="notice-card flex items-start gap-3 rounded-xl border px-4 py-3">
  <component :is="icons[n.kind]" class="size-5 shrink-0 mt-1"/>
  <div class="min-w-0 flex-1 break-words">
   <div class="flex flex-wrap items-center gap-2"><span class="text-xs font-bold">{{ kinds[n.kind] }}</span><strong>{{ n.title }}</strong></div>
   <p class="whitespace-pre-wrap text-sm leading-6 mt-1 max-h-56 overflow-auto">{{ n.body }}</p>
  </div>
  <button v-if="n.dismissible" aria-label="關閉公告" class="p-1" @click="dismiss(n)"><X class="size-4"/></button>
 </article>
 <p v-if="error" class="text-red-500">{{ error }}</p>
</section>
</template>
<style scoped>
.notice-card{--tone:#2563eb;border-color:color-mix(in srgb,var(--tone) 35%,transparent);border-left:4px solid var(--tone);background:color-mix(in srgb,var(--tone) 9%,transparent)}
.notice-card>svg{color:var(--tone)}.emergency{--tone:#ef4444}.maintenance{--tone:#d97706}.release{--tone:#0d9488}
</style>