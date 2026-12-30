import { test } from 'node:test'
import assert from 'node:assert/strict'
import { build } from 'esbuild'
import { createPinia } from 'pinia'
import { reactive } from 'vue'
import { unlinkSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { setTimeout as sleep } from 'node:timers/promises'

const output = new URL('./.resume-test.mjs', import.meta.url)
const src = fileURLToPath(new URL('../src/', import.meta.url))
await build({
  entryPoints: [src + 'stores/transfers.ts'], outfile: fileURLToPath(output),
  bundle:true, format:'esm', external:['vue','pinia'], alias:{'@':src},
  plugins:[{name:'mock',setup(b){
    b.onResolve({filter:/^(\.\/auth|@\/api\/client)$/}, args=>({path:args.path,namespace:'mock'}))
    b.onLoad({filter:/.*/,namespace:'mock'},()=>({contents:
      'export const useAuthStore=()=>globalThis.account, apiRequest=(...args)=>globalThis.api(...args)'}))
  }}]
})
const { useTransferStore } = await import(output.href)
unlinkSync(output)

test('reopen, reject a different file, resume only missing chunks after reconnect',async()=>{
  const records = new Map()
  globalThis.indexedDB = { open(){
    const req = {result:{transaction(){
      const tx = {objectStore:()=>({
        getAll(){
          const result = {result:structuredClone([...records.values()])}
          queueMicrotask(()=>result.onsuccess())
          return result
        },
        put(r){ records.set(r.fingerprint,structuredClone(r)); queueMicrotask(()=>tx.oncomplete()) },
        delete(key){ records.delete(key); queueMicrotask(()=>tx.oncomplete()) }
      })}
      return tx
    }}}
    queueMicrotask(()=>req.onsuccess())
    return req
  }}
  globalThis.account = reactive({user:{id:'me'}})
  globalThis.localStorage = {getItem:()=>null}
  globalThis.EventSource = class {addEventListener(){} close(){}}
  Object.defineProperty(navigator,'onLine',{value:false,writable:true})
  const file = new File(['abcdef'],'demo.txt',{lastModified:1})
  const first = useTransferStore(createPinia())
  first.enqueueFiles('drive','',[file])
  await sleep(10)
  assert.equal(records.size,1)
  const record = [...records.values()][0]
  Object.assign(record,{uploadId:'abc',chunkSize:2,totalChunks:3,nodeBaseUrl:'https://node'})
  let done = false
  globalThis.api = async url=>url.endsWith('refresh-token') ? {upload_token:'token'} : {upload:{status:done?'completed':'uploading'}}
  globalThis.fetch = async url=>{
    if(url.endsWith('/complete')) done=true
    return Response.json({status:'uploading',chunk_size:2,total_bytes:6,completed_chunks:[0,2],uploaded_bytes:4})
  }
  const sent = []
  globalThis.XMLHttpRequest = class {
    upload={}; status=200
    open(){}
    setRequestHeader(k,v){if(k==='X-Chunk-Index') this.index=v}
    abort(){this.onabort()}
    send(blob){sent.push([this.index,blob]);if(sent.length>1)this.onload()}
  }
  navigator.onLine=true
  const store=useTransferStore(createPinia())
  await sleep(20)
  assert.equal(store.missingCount,1)
  assert.equal(store.tasks[0].uploadedBytes,4)
  globalThis.document={createElement:()=>({files:[new File(['xxxxxx'],'demo.txt',{lastModified:2})],click(){this.onchange()}})}
  store.resumeTask(store.tasks[0].id)
  assert.match(store.tasks[0].errorMessage,/不符/)
  store.enqueueFiles('drive','',[file])
  await sleep(30)
  assert.equal(sent.length,1)
  navigator.onLine=false
  store.networkChanged()
  await sleep(10)
  assert.equal(store.tasks[0].status,'paused')
  navigator.onLine=true
  store.networkChanged()
  await sleep(60)
  assert.deepEqual(sent.map(s=>s[0]),['1','1'])
  assert.equal(await sent[1][1].text(),'cd')
  assert.equal(store.tasks[0].status,'verifying')
  await sleep(850)
  assert.equal(records.size,0)
  assert.equal(store.tasks[0].status,'completed')
})
