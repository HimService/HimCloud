<script setup lang="ts">
import {ShieldCheck, UserRound, Palette, Globe, Bell, Monitor, CodeXml, LockKeyhole} from 'lucide-vue-next'
import {ref,onMounted,nextTick} from 'vue'
import {useExperience} from '@/stores/experience'
import {useAuthStore} from '@/stores/auth'
import {apiRequest} from '@/api/client'
import {useConfirm} from '@/composables/useConfirm'
const dialog=useConfirm()
const ux=useExperience(),auth=useAuthStore()
const email=ref(auth.user?.email||''),password=ref(''),newPassword=ref(''),code=ref(''),saving=ref(false)
const challenge=ref<HTMLDialogElement>(),otp=ref<HTMLInputElement>(),verificationError=ref('')
function resetChallenge(){
 code.value=''
 verificationError.value=''
}
async function submitAccount(){
 if(!password.value||saving.value)return
 saving.value=true
 resetChallenge()
 try{
  const status=await apiRequest<{enabled:boolean}>('/api/v1/auth/totp/status',{cache:'no-store'})
  if(status.enabled){
   challenge.value?.showModal()
   otp.value?.focus()
   return
  }
 }catch{ux.notify('無法確認雙因素驗證狀態，請稍後重試');return}
 finally{saving.value=false}
 await update()
}
async function update(){
 if(!password.value||saving.value)return
 saving.value=true
 try{
  await apiRequest('/api/v1/me/account',{method:'PUT',body:JSON.stringify({email:email.value,password:password.value,newPassword:newPassword.value,code:code.value})})
  challenge.value?.close()
  password.value=newPassword.value=code.value=''
  if(auth.user)auth.user.email=email.value
  const revoke=await dialog.confirm({
   title:'帳號資料已更新',message:'要登出其他裝置嗎？目前這台裝置會保持登入。',
   confirmText:'登出其他裝置',cancelText:'保持登入',severity:'info'
  })
  if(revoke){
   try{
    sessions.value=await apiRequest('/api/v1/me/devices/others',{method:'DELETE'})
    ux.notify('已登出其他裝置')
   }catch{ux.notify('帳號已更新，但無法確認其他裝置的登出狀態');await devices()}
  }else{await devices()}
 }catch(e){
  if(challenge.value?.open){
   verificationError.value=e instanceof Error?e.message:'驗證失敗，請重新輸入'
   code.value=''
   void nextTick(()=>otp.value?.focus())
  }else ux.notify(String(e))
 }finally{saving.value=false}
}
async function avatar(e:Event){
 const file=(e.target as HTMLInputElement).files?.[0]
 if(!file)return
 try{
  if(!['image/png','image/jpeg','image/webp'].includes(file.type)||file.size>5242880)throw Error()
  const image=await createImageBitmap(file)
  const c=document.createElement('canvas')
  c.width=c.height=128
  const edge=Math.min(image.width,image.height)
  c.getContext('2d')!.drawImage(image,(image.width-edge)/2,(image.height-edge)/2,edge,edge,0,0,128,128)
  image.close()
  ux.prefs.avatar=c.toDataURL('image/jpeg',.86)
  await ux.save()
 }catch{ux.notify('請使用 5 MB 以內的 JPG、PNG 或 WebP')}
}
const sessions=ref<{current:string;devices:{id:string;user_agent:string;created_at:string;ip_address:string}[]}>()
async function devices(id=''){
 if(id&&!confirm('確認將這台裝置登出？'))return
 try{sessions.value=await apiRequest('/api/v1/me/devices'+(id?'/'+id:''),{method:id?'DELETE':'GET'})}
 catch{ux.notify('裝置資料無法更新')}
}
function reorder(i:number,j:number){
 const a=ux.prefs.order
 ;[a[i],a[j]]=[a[j],a[i]]
 void ux.save()
}
onMounted(()=>void devices())
</script>
<template>
<section class="panel space-y-5">
 <h2 id="pref-profile"><UserRound />個人資料</h2>
 <div class="profile-strip">
  <div class="pref-avatar">
   <img v-if="typeof ux.prefs.avatar==='string' && ux.prefs.avatar.startsWith('data:image/jpeg;base64,')" :src="ux.prefs.avatar" alt="">
   <template v-else>{{(ux.prefs.nickname||auth.user?.username||'').slice(0,1).toUpperCase()}}</template>
  </div>
  <div class="grow min-w-0"><strong>{{auth.user?.username}}</strong><p class="text-sm text-slate-500">{{auth.user?.email}}</p></div>
  <div class="flex gap-3 items-center"><label class="field cursor-pointer">更換頭像<input type="file" hidden accept="image/jpeg,image/png,image/webp" @change="avatar"></label><button v-if="ux.prefs.avatar" @click="ux.prefs.avatar='';ux.save()">移除</button></div>

 </div>
 <p class="text-sm text-slate-500">偏好變更會自動儲存至帳號</p>
 <fieldset :disabled="!ux.ready" class="grid gap-4 sm:grid-cols-2 text-sm" @change="ux.save()">

 <label>顯示名稱<input class="field" v-model="ux.prefs.nickname" maxlength="32" :placeholder="auth.user?.username"></label>
 <label>登入後開啟
  <select v-model="ux.prefs.start" class="field">
   <optgroup label="頁面">
    <option value="/">首頁</option>
    <option value="/drives">我的硬碟（總覽）</option>
   </optgroup>
   <optgroup v-if="auth.drives.length" label="指定硬碟">
    <option v-for="d in auth.drives" :key="d.id" :value="'/drives/'+d.id">硬碟：{{ d.name }}</option>
   </optgroup>
  </select>
 </label>
 <h2 id="pref-appearance"><Palette />外觀與介面</h2>
 <label>外觀<select v-model="ux.prefs.theme" class="field"><option value="default">預設</option><option value="light">淺色</option><option value="dark">深色</option><option value="system">跟隨系統</option></select></label>
 <label>最近使用筆數<select v-model="ux.prefs.recent" class="field"><option v-for="n in [4,8,12,20,30]" :key="n" :value="n">{{n}}</option></select></label>
 <label>預設檢視<select v-model="ux.prefs.view" class="field"><option v-for="v in ['清單','緊湊','詳細','網格','大型縮圖']" :key="v">{{v}}</option></select></label>
 <label>預設排序<select v-model="ux.prefs.sort" class="field"><option>名稱</option><option>大小</option><option>更新時間</option></select></label>
 <div class="switch-list">
 <label><input type="checkbox" v-model="ux.prefs.showDrives"> 首頁顯示硬碟</label>
 <label><input type="checkbox" v-model="ux.prefs.showPins"> 首頁顯示快速存取</label>
 <label><input type="checkbox" v-model="ux.prefs.showRecent"> 首頁顯示最近使用</label>
 </div>
 </fieldset>
 <div class="flex flex-wrap gap-2 items-center text-sm">首頁順序
 <div v-for="(s,i) in ux.prefs.order" :key="s" class="field flex gap-3"><button :disabled="i===0" @click="reorder(i,i-1)">←</button>{{s}}<button :disabled="i===2" @click="reorder(i,i+1)">→</button></div></div>
 <div class="flex gap-3 flex-wrap"><button class="field" @click="ux.prefs.history=[];ux.save()">清除搜尋紀錄</button><RouterLink to="/transfers" class="field">傳輸偏好</RouterLink><RouterLink to="/storage" class="field">儲存空間</RouterLink></div>

</section>
<section class="panel">
 <fieldset :disabled="!ux.ready" class="grid gap-4 sm:grid-cols-2 text-sm" @change="ux.save()">
 <h2 id="pref-region"><Globe />地區與時間</h2>
 <label>活動時間格式<select v-model="ux.prefs.locale" class="field"><option>zh-TW</option><option>en-US</option><option>ja-JP</option></select></label>
 <label>活動時區<select v-model="ux.prefs.zone" class="field"><option>Asia/Taipei</option><option>Asia/Hong_Kong</option><option>Asia/Tokyo</option><option>UTC</option><option>America/New_York</option></select></label>
 <h2 id="pref-notifications"><Bell />通知設定</h2>
 <div class="switch-list">
 <label><input type="checkbox" v-model="ux.prefs.audio"> 上傳完成提示音</label>
 <label><input type="checkbox" v-model="ux.prefs.alerts"> 未讀活動提醒</label>
 </div>
 <h2 id="pref-developer"><CodeXml />開發者模式</h2>
 <label class="developer-option sm:col-span-2">
  <span class="flex items-center gap-2 font-medium"><input type="checkbox" v-model="ux.prefs.developerMode"> 顯示開發者資訊</span>
  <small class="block mt-1 text-slate-500">開啟後，硬碟卡片、資料夾工具列、檔案詳細資料與右鍵選單會直接顯示硬碟 ID、資料夾 / 檔案 ID、WebDAV / S3 位址與 cURL 範例，點一下即可複製。範例使用 <code>$MYCLOUD_API_KEY</code> 佔位，不會帶出真實金鑰。</small>
 </label>

 </fieldset>
</section>
<section class="panel space-y-4">
 <h2 id="pref-account"><LockKeyhole />帳號安全</h2>
 <details><summary class="cursor-pointer font-semibold">修改電子郵件或密碼</summary>
 <form @submit.prevent="submitAccount" class="mt-3"><fieldset :disabled="saving" class="grid gap-3">
 <input v-model="email" class="field" type="email" autocomplete="email" required placeholder="電子郵件">
 <input v-model="password" class="field" type="password" autocomplete="current-password" required placeholder="目前密碼">
 <input v-model="newPassword" class="field" type="password" minlength="8" autocomplete="new-password" placeholder="新密碼（留空不修改）">
 <button :disabled="saving||(!newPassword&&email===auth.user?.email)" class="action">{{saving?'處理中…':'更新帳號資料'}}</button>
 </fieldset></form></details>
 <Teleport to="body">
  <dialog ref="challenge" aria-labelledby="otp-title" class="m-auto w-[min(92vw,380px)] rounded-3xl p-6 bg-white dark:bg-slate-900 text-slate-900 dark:text-slate-100 shadow-2xl backdrop:bg-slate-950/50 backdrop:backdrop-blur-sm" @cancel="saving && $event.preventDefault()" @close="resetChallenge">
   <form class="space-y-4" @submit.prevent="update">
    <ShieldCheck class="size-12 p-2.5 rounded-2xl text-blue-600 bg-blue-50 dark:bg-blue-950 dark:text-blue-300"/>
    <div><h2 id="otp-title" class="text-xl font-bold">雙因素驗證</h2>
    <p class="mt-2 text-sm text-slate-500 dark:text-slate-400">請輸入驗證器提供的 6 位數驗證碼，完成帳號更新。</p></div>
    <input ref="otp" v-model="code" autofocus required :readonly="saving" aria-label="6 位數驗證碼" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" placeholder="000000" class="w-full rounded-xl border border-slate-300 dark:border-slate-700 py-3 pl-2 bg-transparent font-mono text-center text-2xl tracking-[.35em] focus:outline-blue-500">
    <p v-if="verificationError" role="alert" class="text-sm text-red-500">{{verificationError}}</p>
    <div class="flex gap-3"><button type="button" class="field flex-1" :disabled="saving" @click="challenge?.close()">取消</button>
    <button class="action flex-[2]" :disabled="saving||code.length!==6">{{saving?'驗證中…':'驗證並更新'}}</button></div>
   </form>
  </dialog>
 </Teleport>
</section>
<section class="panel space-y-3">
 <h2 id="pref-devices"><Monitor />登入裝置</h2>
 <div v-for="d in sessions?.devices" :key="d.id" class="device-row text-sm flex items-center gap-4"><Monitor class="size-5 shrink-0 text-slate-500"/>
 <div class="min-w-0 flex-1"><p class="truncate" :title="d.user_agent">{{d.user_agent||'未知裝置'}}</p><small>{{d.ip_address}} · {{new Date(d.created_at).toLocaleString()}}</small></div>
 <span v-if="d.id===sessions?.current" class="device-current">目前裝置</span><button v-else class="field" @click="devices(d.id)">登出</button>
 </div>
</section>
</template>
<style scoped>label .field{display:block;width:100%;margin-top:6px}</style>
