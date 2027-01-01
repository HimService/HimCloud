import {loadBrand} from './branding'
import { useTransferStore } from './stores/transfers'
import { createApp, watch } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import './styles/main.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
loadBrand().catch(() => {}).finally(() => app.mount('#app'))

if (navigator.userAgent.includes('MyCloudDesktop/')) {
  window.addEventListener('mycloud:navigate', (event) => {
    const path = (event as CustomEvent).detail
    if (path !== '/drives' && path !== '/transfers') return
    event.preventDefault()
    void router.push(path)
  })
  const bridge = (window as Window & {chrome?: {webview?: {postMessage(value:boolean):void}}}).chrome?.webview
  const transfers = useTransferStore()
  watch(() => transfers.activeCount + transfers.queuedCount > 0, busy => bridge?.postMessage(busy), {immediate:true})
}

// 將 Service Worker 註冊移至外部模組腳本，避免正式環境嚴格 CSP (script-src 'self') 阻擋 index.html 行內腳本
if ('serviceWorker' in navigator && window.isSecureContext) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('/sw.js').catch(() => {})
  })
}
