<script setup lang="ts">
import {reactive, ref, computed} from 'vue'
import {Cloud, Check, Upload} from 'lucide-vue-next'
import {readable, brandReady, brand, defaults, applyBrand, type Branding} from '@/branding'
import {apiRequest} from '@/api/client'

const draft = reactive({...brand})
const busy = ref(false)
const error = ref('')
const saved = ref(false)
const dirty = computed(()=>JSON.stringify(draft)!==JSON.stringify(brand))
const images = [
  {key:'logo',title:'網站 Logo',kb:256,edge:1024},
  {key:'icon',title:'分頁圖示',kb:64,edge:256},
  {key:'background',title:'登入背景',kb:2048,edge:4096},
] as const
const colors=['#2563eb','#0f766e','#047857','#6d28d9','#be185d','#c2410c','#334155']
const dark = computed(()=>draft.theme==='dark'||(draft.theme==='system' && matchMedia('(prefers-color-scheme: dark)').matches))
function reset(b:Branding){
  Object.assign(draft,b)
  error.value=''
  saved.value=false
}
async function pick(event:Event,item:typeof images[number]){
  const input=event.target as HTMLInputElement
  const file=input.files?.[0]
  input.value=''
  if(!file) return
  error.value=''
  busy.value=true
  try{
    if(!['image/png','image/jpeg'].includes(file.type)||file.size>item.kb*1024) throw Error()
    const reader=new FileReader()
    const data=await new Promise<string>((resolve,reject)=>{
      reader.onload=()=>resolve(String(reader.result))
      reader.onerror=reject
      reader.readAsDataURL(file)
    })
    const img=new Image()
    img.src=data
    await img.decode()
    if(Math.max(img.width,img.height)>item.edge) throw Error()
    draft[item.key]=data
  }catch{error.value=item.title+' 請使用符合下方尺寸及容量限制的 PNG 或 JPEG 圖片'}
  finally{busy.value=false}
}
async function save(){
  busy.value=true
  error.value=''
  try{
    const result=await apiRequest<Branding>('/api/v1/admin/branding',{method:'PUT',body:JSON.stringify(draft)})
    applyBrand(result)
    reset(result)
    saved.value=true
  }catch(e){error.value=e instanceof Error?e.message:'儲存失敗'}
  finally{busy.value=false}
}
</script>

<template>
  <form class="max-w-6xl mx-auto space-y-6" @submit.prevent="save">
    <header class="flex flex-wrap gap-4 justify-between items-center">
      <div><h1 class="text-2xl font-bold">品牌與外觀</h1><p class="mt-1 text-sm text-slate-500">設定整個網站的識別與登入畫面</p></div>
      <div class="flex items-center gap-4 text-sm">
        <button type="button" :disabled="busy||!dirty" class="disabled:opacity-40" @click="reset(brand)">取消變更</button>
        <button class="bg-blue-600 text-white px-5 py-2.5 rounded-xl disabled:opacity-50" :disabled="busy||!brandReady.loaded||!readable(draft.color)||!dirty||!draft.name.trim()">儲存變更</button>
      </div>
    </header>
    <p v-if="error" role="alert" class="text-red-500">{{ error }}</p>
    <p v-else-if="saved&&!dirty" role="status" class="text-emerald-600">已套用至全站。其他已開啟的分頁重新整理後即可看到。</p>
    <p v-if="!brandReady.loaded" role="alert" class="text-amber-600">無法讀取品牌設定，請確認 Panel 已更新並重新整理頁面。</p>
    <fieldset :disabled="busy||!brandReady.loaded" class="grid xl:grid-cols-2 items-start gap-6 min-w-0">
      <div class="space-y-5">
        <section>
          <h2>網站識別</h2>
          <label>網站名稱<input v-model="draft.name" maxlength="48" required type="text"></label>
          <label>登入歡迎文字<input v-model="draft.welcome" maxlength="100" type="text"></label>
          <label>登入頁尾<input v-model="draft.footer" maxlength="150" placeholder="例如 © HimService" type="text"></label>
        </section>
        <section>
          <h2>品牌圖片</h2>
          <div v-for="item in images" :key="item.key" class="flex flex-wrap items-center gap-3 text-sm">
            <label class="cursor-pointer flex items-center gap-3 flex-1">
              <span class="grid place-items-center size-12 border border-dashed border-slate-400 rounded-xl overflow-hidden">
                <img v-if="draft[item.key]" :src="draft[item.key]" class="size-12 object-contain" alt="">
                <Upload v-else class="size-4"/>
              </span>
              <span>{{ item.title }}<small class="block text-slate-500">最長邊 {{ item.edge }} px · {{ item.kb }} KB</small></span>
              <input type="file" class="sr-only" accept="image/png,image/jpeg" @change="pick($event,item)">
            </label>
            <button v-if="draft[item.key]" type="button" class="text-red-500" @click="draft[item.key]=''">移除</button>
          </div>
          <p class="text-xs text-slate-500">支援 PNG、JPEG。未指定分頁圖示時使用 Logo。</p>
        </section>
      </div>
      <div class="space-y-5">
        <section>
          <h2>登入預覽</h2>
          <div class="relative isolate rounded-xl overflow-hidden grid place-items-center p-7 bg-linear-to-br from-sky-100 to-blue-300">
            <img v-if="draft.background" :src="draft.background" class="absolute inset-0 size-full object-cover -z-10" alt="">
            <div class="w-full max-w-64 text-center rounded-2xl p-6 shadow-xl wrap-anywhere" :class="dark?'bg-slate-900 text-white':'bg-white text-slate-900'">
              <img v-if="draft.logo" :src="draft.logo" class="size-11 object-contain mx-auto" alt="">
              <Cloud v-else class="size-11 rounded-xl p-2 text-white mx-auto" :style="{background:draft.color}"/>
              <strong class="block text-lg mt-3">{{ draft.name }}</strong>
              <p class="text-xs opacity-70">{{ draft.welcome }}</p>
              <div class="mt-5 p-2 text-xs text-left rounded-lg border border-slate-400/50">帳號</div>
              <div class="my-2 p-2 text-xs text-left rounded-lg border border-slate-400/50">••••••••</div>
              <div class="rounded-lg text-white text-sm p-2" :style="{background:draft.color}">登入</div>
              <p v-if="draft.footer" class="mt-4 text-xs opacity-70">{{ draft.footer }}</p>
            </div>
          </div>
        </section>
        <section>
          <h2>全站主題</h2>
          <div class="flex items-center gap-2 flex-wrap">
            <button v-for="color in colors" :key="color" type="button" :aria-label="color" class="size-7 rounded-full grid place-items-center" :style="{background:color}" @click="draft.color=color"><Check v-if="draft.color===color" class="size-4 text-white"/></button>
            <input v-model="draft.color" type="color" aria-label="自訂主題色" class="size-8">
            <span class="font-mono text-xs">{{ draft.color }}</span>
          </div>
          <p v-if="!readable(draft.color)" class="text-sm text-red-500">主題色太亮，請選擇較深的顏色讓白色文字清晰可讀。</p>
          <label>預設外觀<select v-model="draft.theme"><option value="light">淺色</option><option value="dark">深色</option><option value="system">跟隨系統</option></select></label>
          <p class="text-xs text-slate-500">使用者已選擇的個人外觀會優先套用。</p>
        </section>
        <button type="button" class="text-sm text-slate-500 underline" @click="reset(defaults)">還原 MyCloud 預設值</button>
      </div>
    </fieldset>
  </form>
</template>
<style scoped>
@reference "tailwindcss";
@custom-variant dark (&:where(.dark, .dark *));
section { @apply bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 rounded-2xl p-5 space-y-4; }
h2 { @apply font-semibold; }
label { @apply text-sm; }
section > label { display:block; }
input[type=text],select { @apply block mt-1.5 rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-900 w-full p-2.5; }
button:enabled { cursor:pointer; }
</style>
