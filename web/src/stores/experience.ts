import {ref,computed} from 'vue'
import {defineStore} from 'pinia'
import {apiRequest,type AuditLog} from '@/api/client'
import {useAuthStore} from './auth'
export interface Entry {
 id:string;name:string;drive_id:string;parent_id:string;is_dir:boolean;size_bytes:number;mime_type:string;updated_at:string;created_at?:string;sha256?:string;is_starred:boolean;version_count:number
}
const initial=()=>({avatar:'',nickname:'',start:'/',view:'清單',sort:'名稱',theme:'default',recent:8,showDrives:true,showRecent:true,showPins:true,pins:[] as Entry[],tags:{} as Record<string,string>,folders:{} as Record<string,string>,read:'',history:[] as string[],alerts:true,locale:'zh-TW',zone:'Asia/Taipei',order:['我的硬碟','快速存取','最近使用'],audio:false,dismissed:[] as string[],developerMode:false})
export const useExperience=defineStore('experience',()=>{
 const auth=useAuthStore()
 const prefs=ref(initial()), logs=ref<AuditLog[]>([]),ready=ref(false)
 const notices=ref<{id:string;message:string;link:string}[]>([])
 const toast=ref(''),undo=ref<null|(()=>Promise<void>)>(null)
 let timer=0, owner='',pending=Promise.resolve()
 function notify(message:string,action:(()=>Promise<void>)|null=null){
  toast.value=message;undo.value=action
  clearTimeout(timer)
  timer=window.setTimeout(()=>{toast.value='';undo.value=null},action?12000:4500)
 }
 async function revert(){
  const action=undo.value
  if(!action)return
  undo.value=null
  try{await action();notify('已復原')}catch{notify('復原失敗，請重新整理確認檔案狀態')}
 }
 async function refresh(){
  const id=auth.user?.id
  const res=await apiRequest<{logs:AuditLog[]}>('/api/v1/me/activity-logs')
  if(id!==auth.user?.id)return
  logs.value=res.logs||[]
  const [shares,drives]=await Promise.all([
   apiRequest<{shares:{id:string;expires_at:string;file_name:string;revoked:boolean;share_type:string}[]}>('/api/v1/shares'),
   apiRequest<{drives:{id:string;name:string;used_bytes:number;quota_bytes:number;trash_bytes:number;version_bytes:number}[]}>('/api/v1/drives')
  ])
  if(id!==auth.user?.id)return
  notices.value=[
   ...(drives.drives||[]).filter(d=>d.quota_bytes>0&&(d.used_bytes+(d.trash_bytes||0)+(d.version_bytes||0))/d.quota_bytes>=.9).map(d=>({id:d.id+'-'+new Date().toISOString().slice(0,10),message:d.name+' 已使用至少 90% 容量',link:'/storage'})),
   ...(shares.shares||[]).filter(s=>!s.revoked&&Date.parse(s.expires_at)>Date.now()&&Date.parse(s.expires_at)<Date.now()+604800000).map(s=>({id:s.id+s.expires_at,message:(s.file_name||'分享連結')+' 將於 '+new Date(s.expires_at).toLocaleDateString()+' 到期',link:s.share_type==='request'?'/requests':'/shares'}))
  ]
 }
 async function init(){
  const id=auth.user?.id||''
  if(id===owner&&ready.value)return
  owner=id;ready.value=false;prefs.value=initial();logs.value=[];notices.value=[];undo.value=null;toast.value=''
  try{
   const res=await apiRequest<Partial<ReturnType<typeof initial>>>('/api/v1/me/preferences')
   if(id!==auth.user?.id)return
   prefs.value={...initial(),...res}
   if(!Array.isArray(res.order))prefs.value.order=initial().order
   if(!Array.isArray(res.dismissed))prefs.value.dismissed=[]
   if(!Array.isArray(res.pins))prefs.value.pins=[]
   if(!Array.isArray(res.history))prefs.value.history=[]
   if(!['Asia/Taipei','Asia/Hong_Kong','Asia/Tokyo','UTC','America/New_York'].includes(prefs.value.zone))prefs.value.zone='Asia/Taipei'
   ready.value=true
  }catch{notify('無法載入帳號偏好，請確認 Panel 版本')}
 }
 function save(){
  if(!ready.value)return Promise.resolve()
  const body=JSON.stringify(prefs.value),id=owner
  pending=pending.then(async()=>{
   if(id===auth.user?.id)await apiRequest('/api/v1/me/preferences',{method:'PUT',body})
  }).catch(()=>notify('偏好儲存失敗，請確認連線及設定大小'))
  return pending
 }
 function pin(f:Entry){
  const p=prefs.value.pins
  prefs.value.pins=p.some(x=>x.id===f.id)?p.filter(x=>x.id!==f.id):[f,...p].slice(0,50)
  void save()
 }
 const unread=computed(()=>notices.value.filter(n=>!prefs.value.dismissed.includes(n.id)).length+logs.value.filter(x=>Date.parse(x.created_at)>(Date.parse(prefs.value.read)||0)).length)
 return {prefs,notices,ready,logs,unread,init,save,refresh,notify,toast,undo,revert,pin}
})
