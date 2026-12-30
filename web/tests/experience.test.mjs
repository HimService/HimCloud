import test from 'node:test'
import assert from 'node:assert/strict'
import {createServer} from 'vite'
import {createSSRApp,h} from 'vue'
import {renderToString} from '@vue/server-renderer'
import {createPinia} from 'pinia'
import {createMemoryHistory,createRouter} from 'vue-router'

test('使用者頁面使用相同的導覽和帳號狀態', async () => {
 const vite=await createServer({server:{middlewareMode:true,hmr:false,watch:null},optimizeDeps:{noDiscovery:true},appType:'custom'})
 globalThis.window={location:{origin:"http://localhost"},addEventListener(){}}
 globalThis.localStorage={getItem:()=>null,setItem(){}}
 globalThis.document={documentElement:{classList:{toggle(){}}}}
 const load=async path=>(await vite.ssrLoadModule('/src/'+path+'.vue')).default
 try{
  const bar=await load('components/UsageBar')
  for(const [value,max,pct,color] of [[0,5,0,'blue'],[1,1000,.1,'blue'],[80,100,80,'amber'],[95,100,95,'rose'],[101,100,100,'rose'],[0,0,0,'blue']]){
   const html=await renderToString(createSSRApp({render:()=>h(bar,{value,max,label:'容量',capacity:true})}))
   assert.ok(html.includes('aria-valuenow="'+pct+'"')&&html.includes('bg-'+color+'-'),html)
   assert.ok(!html.includes('<progress'))
  }
  const card=await load('components/DriveCard')
  const shared=await renderToString(createSSRApp({render:()=>h(card,{readonlyCard:true,currentUserId:'u',drive:{id:'d',owner_user_id:'other',owner_username:'admin',access_role:'viewer',name:'Test',quota_bytes:1024,used_bytes:512,member_count:2}})}))
  assert.ok(shared.includes('唯讀檢視')&&shared.includes('admin')&&shared.includes('剩餘')&&shared.includes('progressbar'))
  const layout=await load('layouts/AppLayout')
  const {useAuthStore}=await vite.ssrLoadModule('/src/stores/auth.ts')
  for(const [name,page,label] of [['home','Home','快速存取'],['drives','DriveBrowser','硬碟空間'],['shared','Library','共用硬碟'],['search','Library','搜尋結果'],['photos','Library','相片與影片'],['storage','Library','儲存空間'],['settings','Settings','登入裝置'],['transfers','Transfers','分塊重試設定'],['requests','SpecialFiles','檔案收集']]){
   const path=name==='home'?'/':'/'+name
   const router=createRouter({history:createMemoryHistory(),routes:[{path:'/:pathMatch(.*)*',component:{}},{path,name,component:await load('views/'+page+'View'),meta:{specialMode:'shares'}}]})
   const pinia=createPinia()
   const app=createSSRApp({render:()=>h(layout)}).use(pinia).use(router)
   const auth=useAuthStore(pinia)
   auth.user={id:'u',username:'Sample',role:'user'}
   auth.drives=[{id:'d',name:'Demo',quota_bytes:200,used_bytes:10,owner_user_id:'u'}]
   if(name==='transfers'){
    const {useTransferStore}=await vite.ssrLoadModule('/src/stores/transfers.ts')
    const queue=useTransferStore(pinia)
    for(const [count,speed] of [[2,5],[4,20],[8,100],[16,0],[7,13]]){
     auth.plan={name:'Demo',max_concurrency:count,max_upload_mbps:speed}
     queue.setMaxConcurrentFiles(99)
     queue.setUploadSpeedLimitMBps(0)
     assert.equal(queue.maxConcurrentFiles,count)
     assert.equal(queue.uploadSpeedLimitMBps,speed)
     if(speed)assert.equal(Math.max(...queue.speedOptions),speed)
    }
   }
   await router.push(path)
   const html=await renderToString(app)
   assert.ok(html.includes(label),name)
   if(name==='shared'||name==='home'){
    const active=(html.match(/<a[^>]*>/g)||[]).filter(a=>{const c=a.match(/class="([^"]+)"/)?.[1].split(/\s+/)||[];return c.includes("navitem")&&c.includes("active")})
    assert.equal(active.length,1)
    assert.ok(active[0].includes('href="'+path+'"'))
   }
   assert.ok(!html.includes('管理員面板'))
  }
 }finally{await vite.close()}
})
