<template>
 <section v-if="enabled" class="panel">
  <h2 id="pref-history"><History />私人硬碟歷史版本</h2>
  <p class="text-sm text-slate-500 my-2">顯示最近 500 筆快照檔案。復原會在原硬碟根目錄新增副本。</p>
  <p role="status" class="text-sm">{{message}}</p>
  <input v-if="items.length" v-model="query" placeholder="搜尋檔名" class="bg-transparent rounded-lg border px-3 py-2 my-2 w-full">
  <p v-else class="pref-empty">目前沒有可復原的版本</p>
  <div class="max-h-80 overflow-auto divide-y divide-slate-200 dark:divide-slate-700">
   <div v-for="v in items.filter(x=>x.Name.includes(query))" :key="v.Snapshot+v.File" class="flex items-center py-2 gap-3 text-sm">
    <div class="grow min-w-0"><p class="truncate">{{v.Name}}</p><p class="text-xs text-slate-500">{{new Date(v.Created*1000).toLocaleString()}} · {{formatBytes(v.Size)}}</p></div>
    <button class="field shrink-0 text-blue-600 dark:text-blue-300" :disabled="busy" @click="restore(v)">復原副本</button>
   </div>
  </div>
 </section>
</template>
<script setup lang="ts">
import {History} from "lucide-vue-next"
import {ref,onMounted} from 'vue'
import {apiRequest,formatBytes} from '@/api/client'
type Version={Snapshot:string,File:string,Name:string,Created:number,Size:number}
const path='/api/v1/me/history'
const items=ref<Version[]>([]),query=ref(''),enabled=ref(false),busy=ref(false),message=ref('')
onMounted(async()=>{
 try{const r=await apiRequest<{enabled:boolean,items?:Version[]}>(path);enabled.value=r.enabled;items.value=r.items||[]}
 catch(e){enabled.value=true;message.value=String(e)}
})
async function restore(v:Version){
 if(!confirm('確定復原「'+v.Name+'」的副本？'))return
 busy.value=true
 try{await apiRequest(path,{method:'POST',body:JSON.stringify({Snapshot:v.Snapshot,File:v.File})});message.value='已復原至原硬碟根目錄'}
 catch(e){message.value=String(e)}finally{busy.value=false}
}
</script>
