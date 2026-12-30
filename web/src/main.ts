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
