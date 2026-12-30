<template>
  <div
    v-if="file"
    class="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4"
    @click.self="close"
  >
    <div class="bg-white dark:bg-slate-900 rounded-2xl max-w-4xl w-full max-h-[88vh] flex flex-col overflow-hidden shadow-2xl">
      <div class="px-5 py-3.5 border-b border-slate-200 dark:border-slate-800 flex items-center justify-between gap-2">
        <div class="font-semibold truncate">{{ file.name }}</div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="kind === 'text' && allowEdit && !truncated"
            type="button"
            :disabled="saving"
            class="text-xs px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-700 disabled:opacity-50 text-white"
            @click="saveText"
          >
            {{ saving ? '儲存中...' : '儲存為新版本' }}
          </button>
          <button v-if="kind==='audio'" class="field" @click="player.add(file);close()">加入播放清單</button>
          <button type="button" class="text-xs px-3 py-1.5 rounded-lg bg-blue-600 hover:bg-blue-700 text-white" @click="downloadOriginal">
            下載原檔
          </button>
          <button type="button" class="text-xs px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700" @click="close">
            關閉
          </button>
        </div>
      </div>

      <!-- 內嵌操作錯誤條（不覆蓋編輯器或預覽內容，避免編輯心血遺失） -->
      <div
        v-if="actionError"
        role="alert"
        class="px-5 py-2.5 bg-rose-50 dark:bg-rose-950/60 border-b border-rose-200 dark:border-rose-900 flex items-center justify-between gap-3 text-xs text-rose-700 dark:text-rose-200"
      >
        <span>{{ actionError }}</span>
        <button
          type="button"
          class="px-2 py-0.5 rounded border border-rose-300 dark:border-rose-700 hover:bg-rose-100 dark:hover:bg-rose-900/50 shrink-0"
          @click="actionError = ''"
        >
          關閉
        </button>
      </div>

      <div class="p-4 overflow-auto flex-1 flex items-center justify-center bg-slate-950/5 dark:bg-slate-950 min-h-[260px]">
        <div v-if="loading" class="text-sm text-slate-500">正在載入預覽內容...</div>
        <div v-else-if="errorMsg" class="text-sm text-rose-500">{{ errorMsg }}</div>
        <div v-else-if="kind==='image'" ref="stage" class="relative overflow-hidden grid place-items-center w-full h-[65vh] touch-none" @wheel.prevent="zoom($event.deltaY<0?0.2:-0.2)" @pointerdown="begin" @pointermove="pan" @pointerup="points.delete($event.pointerId)" @pointercancel="points.clear()">
          <img :src="previewUrl" draggable="false" class="max-h-[63vh] max-w-full select-none" :style="{transform:'translate('+dx+'px,'+dy+'px) rotate('+rotation+'deg) scale('+scale+')'}">
          <div class="absolute bottom-2 flex gap-4 text-white bg-slate-950/80 rounded-xl py-2 px-4" @pointerdown.stop>
          <button @click="zoom(-.25)">−</button><button @click="reset">{{Math.round(scale*100)}}%</button><button @click="zoom(.25)">＋</button><button @click="rotation+=90">旋轉</button><button @click="fullscreen">全螢幕</button>
          </div>
        </div>
        <div v-else-if="kind==='video'" class="w-full">
          <video ref="video" :src="previewUrl" controls @loadedmetadata="resume" @timeupdate="remember" @volumechange="volume" class="max-h-[62vh] w-full rounded-lg"><track v-if="captions" :src="captions" kind="subtitles" label="字幕" default></video>
          <div class="flex gap-2 flex-wrap mt-2 text-sm"><button class="field" @click="seek(-10)">−10 秒</button><button class="field" @click="seek(10)">＋10 秒</button>
          <select class="field" @change="video&&(video.playbackRate=Number(($event.target as HTMLSelectElement).value))"><option v-for="n in [.5,.75,1,1.25,1.5,2]" :value="n" :selected="n===1" :key="n">{{n}}×</option></select>
          <button v-if="pip" class="field" @click="video?.requestPictureInPicture()">子母畫面</button><label class="field cursor-pointer">載入字幕<input hidden type="file" accept=".vtt,.srt" @change="subtitle"></label></div>
        </div>
        <audio v-else-if="kind === 'audio'" :src="previewUrl" controls @loadedmetadata="resume" @timeupdate="remember" @volumechange="volume" class="w-full" />
        <iframe v-else-if="kind === 'pdf'" :src="previewUrl" referrerpolicy="no-referrer" class="w-full h-[72vh] rounded-lg bg-white" />
        <div v-else-if="kind === 'zip'" class="w-full max-h-[70vh] overflow-auto bg-white dark:bg-slate-900 rounded-xl p-4 text-xs">
          <div class="font-semibold mb-2">ZIP 壓縮檔內容清單（共 {{ zipEntries.length }} 項）</div>
          <p class="my-2">顯示前 500 項，單檔解壓上限 64 MB。</p>
          <div v-for="(e,i) in zipEntries" :key="i" class="py-1 border-b border-slate-100 dark:border-slate-800 flex justify-between">
            <span class="font-mono break-all">{{ e.name }}</span>
            <div v-if="!e.is_dir&&e.uncompressed_size<=67108864" class="flex gap-2 shrink-0 text-blue-500">
             <button @click="entry(i,false)">下載</button><button v-if="allowEdit" @click="entry(i,true)">解壓至目前資料夾</button>
            </div>
            <span class="text-slate-400">{{ e.is_dir ? '資料夾' : formatBytes(e.uncompressed_size) }}</span>
          </div>
        </div>
        <div v-else-if="kind==='text'" class="w-full">
          <div class="flex flex-wrap gap-2 mb-2"><button class="field" @click="formatted=!formatted">{{formatted?'回到原文':file.name.endsWith('.md')?'Markdown 預覽':'語法及行號'}}</button><input v-model="find" placeholder="搜尋" class="field w-28"><button class="field" @click="locate">下一筆</button>
          <template v-if="allowEdit&&!truncated"><input v-model="replacement" class="field w-28" placeholder="取代"><button class="field" @click="find&&(textContent=textContent.split(find).join(replacement))">全部取代</button></template>
          <input type="range" v-model.number="font" min="11" max="24" aria-label="字體大小">
          <span class="text-xs">{{textContent.split('\n').length}} 行</span></div>
          <p v-if="truncated" class="text-amber-600 text-sm">僅預覽前 50 萬字，為保護完整內容已停用編輯。</p>
        <TextReader v-if="formatted" :text="textContent" :markdown="file.name.endsWith('.md')" :style="{fontSize:font+'px'}"/>
        <textarea v-else ref="editor" :style="{fontSize:font+'px'}"
          v-model="textContent"
          :readonly="!allowEdit||truncated"
          class="w-full h-[68vh] text-xs font-mono p-4 bg-slate-900 text-slate-100 rounded-xl focus:outline-none"
        />
        </div>
        <div v-else-if="kind === 'e2ee'" class="w-full max-w-md mx-auto bg-white dark:bg-slate-900 rounded-2xl border border-slate-200 dark:border-slate-800 p-6 space-y-4 shadow-sm">
          <div class="space-y-1">
            <div class="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-xs font-semibold bg-slate-100 dark:bg-slate-800 text-slate-700 dark:text-slate-200">
              端對端加密檔案（AES-GCM-256）
            </div>
            <h4 class="font-bold text-base text-slate-900 dark:text-slate-100 break-all">{{ file.name }}</h4>
            <p class="text-xs text-slate-500 dark:text-slate-400">
              此檔案於瀏覽器端加密儲存，伺服器無法讀取內容。請輸入上傳時設定的加密密碼，系統將於本機解密並還原為
              <code class="font-mono text-slate-700 dark:text-slate-200">{{ stripE2EEExtension(file.name) }}</code>。
            </p>
          </div>
          <form class="space-y-3" @submit.prevent="decryptAndDownload">
            <div class="relative">
              <input
                v-model="e2eePassword"
                :type="showE2eePassword ? 'text' : 'password'"
                required
                autocomplete="off"
                placeholder="請輸入 E2EE 解密密碼"
                class="w-full px-3.5 py-2.5 pr-16 text-sm rounded-xl border border-slate-300 dark:border-slate-700 bg-transparent focus:outline-none focus:ring-2 focus:ring-blue-500"
              />
              <button
                type="button"
                class="absolute right-2.5 top-1/2 -translate-y-1/2 text-xs text-slate-500 hover:text-slate-700 dark:hover:text-slate-200 px-1.5 py-0.5"
                @click="showE2eePassword = !showE2eePassword"
              >
                {{ showE2eePassword ? '隱藏' : '顯示' }}
              </button>
            </div>
            <button
              type="submit"
              :disabled="decrypting || !e2eePassword"
              class="w-full py-2.5 px-4 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-50 text-white text-sm font-medium"
            >
              {{ decrypting ? '正在於瀏覽器端解密...' : '解密並下載原檔' }}
            </button>
          </form>
        </div>
        <PluginSandboxFrame
          v-else-if="kind === 'plugin' && activePluginPreviewer"
          :previewer="activePluginPreviewer"
          :file="file"
          :preview-url="previewUrl"
        />
        <div v-else class="text-sm text-slate-500 py-10">此檔案格式暫不支援線上預覽，請點擊右上角「下載原檔」。</div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, watch,onMounted,onUnmounted } from 'vue'
import TextReader from './TextReader.vue'
import PluginSandboxFrame from './plugins/PluginSandboxFrame.vue'
import { getPluginsUIManifest, matchesPreviewer, type UIPreviewer } from '@/api/plugins'
const formatted=ref(false)
import {onBeforeRouteLeave} from 'vue-router'
import {usePlayer} from '@/stores/player'
const player=usePlayer()
import { useConfirm } from '@/composables/useConfirm'
import { decryptBuffer, isE2EEFileName, MAX_E2EE_FILE_BYTES, stripE2EEExtension } from '@/utils/e2ee'
import { triggerBrowserDownload } from '@/utils/archiveDownload'
import { apiRequest, formatBytes } from '@/api/client'
const { confirm: confirmDialog } = useConfirm()

export interface PreviewFileInput {
  id: string
  name: string
  mime_type?: string
}

const props = withDefaults(
  defineProps<{
    file: PreviewFileInput | null
    allowEdit?: boolean
  }>(),
  { allowEdit: false },
)

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'saved'): void
  (e:'extract',file:File):void
}>()

const video=ref<HTMLVideoElement>(),captions=ref(''),pip=typeof document!=='undefined'&&document.pictureInPictureEnabled
function seek(n:number){if(video.value)video.value.currentTime=Math.max(0,video.value.currentTime+n)}
async function subtitle(e:Event){
 const f=(e.target as HTMLInputElement).files?.[0]
 if(!f||f.size>5000000)return
 let text=await f.text()
 if(f.name.toLowerCase().endsWith('.srt'))text='WEBVTT\n\n'+text.replace(/(\d{2}:\d{2}:\d{2}),(\d{3})/g,'$1.$2')
 URL.revokeObjectURL(captions.value)
 captions.value=URL.createObjectURL(new Blob([text],{type:'text/vtt'}))
}
onUnmounted(()=>URL.revokeObjectURL(captions.value))
const scale=ref(1),rotation=ref(0),dx=ref(0),dy=ref(0),stage=ref<HTMLElement>()
const original=ref(''),find=ref(''),replacement=ref(''),font=ref(14),editor=ref<HTMLTextAreaElement>(),truncated=ref(false)
const points=new Map<number,[number,number]>()
function begin(e:PointerEvent){stage.value?.setPointerCapture(e.pointerId);points.set(e.pointerId,[e.clientX,e.clientY])}
function pan(e:PointerEvent){
 const a=points.get(e.pointerId)
 if(!a)return
 const b=[...points].find(([id])=>id!==e.pointerId)?.[1]
 if(b)zoom((Math.hypot(e.clientX-b[0],e.clientY-b[1])-Math.hypot(a[0]-b[0],a[1]-b[1]))/140)
 else{dx.value+=e.clientX-a[0];dy.value+=e.clientY-a[1]}
 points.set(e.pointerId,[e.clientX,e.clientY])
}
function fullscreen(){if(document.fullscreenElement)void document.exitFullscreen();else void stage.value?.requestFullscreen()}
function zoom(n:number){scale.value=Math.min(8,Math.max(.2,scale.value+n))}
function reset(){scale.value=1;rotation.value=dx.value=dy.value=0;points.clear()}
async function close(){
 if(saving.value)return
 if(original.value===textContent.value){emit('close');return}
 const ok=await confirmDialog({
  title:'放棄尚未儲存的變更？',
  message:'您對此文字檔案所做的修改尚未儲存，關閉預覽將會遺失這些變更。',
  confirmText:'放棄變更並關閉',
  cancelText:'繼續編輯',
  severity:'warning',
 })
 if(ok)emit('close')
}
function esc(e:KeyboardEvent){
 if(!props.file)return
 if(kind.value==='text'&&props.allowEdit&&!truncated.value&&(e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='s'){
  e.preventDefault()
  void saveText()
  return
 }
 if(e.key==='Escape'&&!document.fullscreenElement)void close()
}
onBeforeRouteLeave(()=>!props.file||original.value===textContent.value||confirm('離開將放棄尚未儲存的變更，確定離開？'))
function unload(e:BeforeUnloadEvent){if(props.file&&original.value!==textContent.value)e.preventDefault()}
onMounted(()=>{window.addEventListener('keydown',esc);window.addEventListener('beforeunload',unload)})
onUnmounted(()=>{window.removeEventListener('keydown',esc);window.removeEventListener('beforeunload',unload)})
function locate(){
 const el=editor.value
 if(!el||!find.value)return
 let pos=textContent.value.indexOf(find.value,el.selectionEnd)
 if(pos<0)pos=textContent.value.indexOf(find.value)
 if(pos<0)return
 el.focus();el.setSelectionRange(pos,pos+find.value.length)
 el.scrollTop=(textContent.value.slice(0,pos).split('\n').length-1)*parseFloat(getComputedStyle(el).lineHeight)
}
function resume(e:Event){
 const m=e.target as HTMLMediaElement
 const t=Number(localStorage.getItem('position:'+props.file?.id))
 if(t>0&&t<m.duration-3)m.currentTime=t
 m.volume=Math.min(1,Math.max(0,Number(localStorage.getItem('mediaVolume')??1)))
}
function remember(e:Event){if(props.file)localStorage.setItem('position:'+props.file.id,String((e.target as HTMLMediaElement).currentTime))}
function volume(e:Event){localStorage.setItem('mediaVolume',String((e.target as HTMLMediaElement).volume))}
const loading = ref(false)
const saving = ref(false)
const errorMsg = ref('')
const actionError = ref('')
const e2eePassword = ref('')
const showE2eePassword = ref(false)
const decrypting = ref(false)
const kind = ref<'image' | 'video' | 'audio' | 'pdf' | 'zip' | 'text' | 'e2ee' | 'plugin' | 'other'>('other')
const activePluginPreviewer = ref<UIPreviewer | null>(null)
const pluginPreviewers = ref<UIPreviewer[]>([])
let pluginPreviewersLoaded = false
const previewUrl = ref('')
const textContent = ref('')
const zipEntries = ref<{ name: string; is_dir: boolean; uncompressed_size: number }[]>([])

watch(
  () => props.file,
  async (f) => {
    URL.revokeObjectURL(captions.value);captions.value=""
    if (!f) return
    formatted.value=false;reset();original.value='';truncated.value=false
    loading.value = true
    errorMsg.value = ''
    actionError.value = ''
    e2eePassword.value = ''
    showE2eePassword.value = false
    decrypting.value = false
    previewUrl.value = ''
    textContent.value = ''
    zipEntries.value = []

    try {
      const mime = f.mime_type || ''
      let detected: typeof kind.value = 'other'
      let purpose = 'download'

      if (isE2EEFileName(f.name)) {
        detected = 'e2ee'
        purpose = 'download'
      } else if (mime.startsWith('image/') || /\.(png|jpe?g|webp|gif|avif|svg)$/i.test(f.name)) {
        detected = 'image'
        purpose = 'preview_image'
      } else if (mime.startsWith('video/') || /\.(mp4|webm|mov|mkv)$/i.test(f.name)) {
        detected = 'video'
        purpose = 'preview_media'
      } else if (mime.startsWith('audio/') || /\.(mp3|wav|ogg|flac|m4a)$/i.test(f.name)) {
        detected = 'audio'
        purpose = 'preview_media'
      } else if (mime === 'application/pdf' || /\.pdf$/i.test(f.name)) {
        detected = 'pdf'
        purpose = 'preview_image'
      } else if (/\.zip$/i.test(f.name)) {
        detected = 'zip'
      } else if (
        mime.startsWith('text/') ||
        /\.(txt|md|json|ya?ml|toml|js|ts|go|py|lua|php|css|html|xml|log|properties|cfg|ini|sh|bat)$/i.test(f.name)
      ) {
        detected = 'text'
        purpose = 'preview_image'
      }

      activePluginPreviewer.value = null
      if (detected === 'other') {
        if (!pluginPreviewersLoaded) {
          pluginPreviewersLoaded = true
          try {
            const manifest = await getPluginsUIManifest()
            pluginPreviewers.value = manifest.previewers || []
          } catch {
            pluginPreviewers.value = []
          }
        }
        const matched = pluginPreviewers.value.find((pv) => matchesPreviewer(f, pv))
        if (matched) {
          detected = 'plugin'
          activePluginPreviewer.value = matched
          purpose = 'download'
        }
      }

      kind.value = detected

      if (detected === 'e2ee') {
        // E2EE 加密檔案待使用者輸入密碼後再取得下載憑證並於瀏覽器端解密
      } else if (detected === 'zip') {
        const aux = await apiRequest<{ zip_list_url: string }>(`/api/v1/files/${f.id}/aux-tickets`, { method: 'POST' })
        const zipRes=await fetch(aux.zip_list_url)
        if(!zipRes.ok)throw Error('無法讀取 ZIP 目錄')
        const zRes = await zipRes.json()
        if(props.file!==f)return
        zipEntries.value = zRes.entries || []
      } else if (detected !== 'other') {
        const res = await apiRequest<{ url: string }>(`/api/v1/files/${f.id}/download-ticket`, {
          method: 'POST',
          body: JSON.stringify({ purpose }),
        })
        if(props.file!==f)return
        previewUrl.value = res.url
        if (detected === 'text') {
          const response=await fetch(res.url)
          if(!response.ok)throw Error('文字檔案讀取失敗')
          const txt=await response.text()
          if(props.file!==f)return
          truncated.value=txt.length>500000
          original.value=txt.slice(0,500000)
          textContent.value = txt.slice(0, 500_000)
        }
      }
    } catch (err) {
      if(props.file===f)errorMsg.value = err instanceof Error ? err.message : '無法載入預覽內容'
    } finally {
      if(props.file===f)loading.value = false
    }
  },
  { immediate: true },
)

async function entry(i:number,extract:boolean){
 if(!props.file)return
 const item=zipEntries.value[i],id=props.file.id
 try{
 const ticket=await apiRequest<{url:string}>('/api/v1/files/'+id+'/download-ticket',{method:'POST',body:JSON.stringify({purpose:'download'})})
 const url=new URL(ticket.url,location.href)
 url.searchParams.set('zip_entry',String(i))
 const response=await fetch(url)
 if(!response.ok||response.headers.get('content-type')!=='application/octet-stream'||Number(response.headers.get('content-length'))!==item.uncompressed_size)throw Error('請確認節點已更新且壓縮檔未加密')
 const blob=await response.blob()
 if(blob.size!==item.uncompressed_size||props.file?.id!==id)throw Error('無法解壓縮')
 const name=item.name.replaceAll('\\','/').split('/').pop()
 if(!name||name==='.'||name==='..')throw Error('檔名無效')
 if(extract){emit('extract',new File([blob],name));emit('close')}
 else{const a=document.createElement('a');a.href=URL.createObjectURL(blob);a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(a.href),60000)}
 }catch(e){actionError.value=e instanceof Error?e.message:String(e)}
}

async function decryptAndDownload() {
  if (!props.file || decrypting.value || !e2eePassword.value) return
  actionError.value = ''
  decrypting.value = true
  try {
    const res = await apiRequest<{ url: string }>(`/api/v1/files/${props.file.id}/download-ticket`, {
      method: 'POST',
      body: JSON.stringify({ purpose: 'download' }),
    })
    const resp = await fetch(res.url)
    if (!resp.ok) {
      throw new Error(`無法下載加密檔案（HTTP ${resp.status}）`)
    }
    const contentLength = Number(resp.headers.get('content-length') || 0)
    if (contentLength > MAX_E2EE_FILE_BYTES) {
      throw new Error('加密檔案超過瀏覽器解密上限（256 MiB）')
    }
    const encryptedBuf = await resp.arrayBuffer()
    let plainBuf: ArrayBuffer
    try {
      plainBuf = await decryptBuffer(encryptedBuf, e2eePassword.value)
    } catch {
      throw new Error('解密失敗：密碼不正確或檔案已損毀')
    }
    const blob = new Blob([plainBuf], { type: 'application/octet-stream' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = stripE2EEExtension(props.file.name)
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    setTimeout(() => URL.revokeObjectURL(url), 60_000)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '解密下載失敗'
  } finally {
    decrypting.value = false
  }
}

async function downloadOriginal() {
  if (!props.file) return
  actionError.value = ''
  try {
    const res = await apiRequest<{ url: string }>(`/api/v1/files/${props.file.id}/download-ticket`, {
      method: 'POST',
      body: JSON.stringify({ purpose: 'download' }),
    })
    triggerBrowserDownload(res.url, props.file.name)
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '取得下載連結失敗'
  }
}

async function saveText() {
  if (!props.file) return
  if(truncated.value||!props.allowEdit||saving.value)return
  actionError.value = ''
  saving.value = true
  try {
    const csrf = document.cookie.match(/(?:^|; )mycloud_csrf=([^;]*)/)?.[1] || ''
    const res = await fetch(`/api/v1/files/${props.file.id}/content`, {
      method: 'PUT',
      headers: {
        'Content-Type': 'text/plain; charset=utf-8',
        'X-CSRF-Token': decodeURIComponent(csrf),
      },
      body: textContent.value,
    })
    if (!res.ok) {
      let errText = `儲存失敗（HTTP ${res.status}）`
      try {
        const parsed = await res.json()
        if (parsed?.error) errText = parsed.error
      } catch {
        // 保留預設狀態碼錯誤
      }
      throw new Error(errText)
    }
    original.value = textContent.value
    emit('saved')
    emit('close')
  } catch (err) {
    actionError.value = err instanceof Error ? err.message : '儲存失敗，您的編輯內容仍保留於編輯器中，請稍後重試'
  } finally {
    saving.value = false
  }
}
</script>
