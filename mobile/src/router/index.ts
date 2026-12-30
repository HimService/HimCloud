import { createRouter, createWebHashHistory } from 'vue-router'
import { useSessionStore } from '@/stores/sessionStore'

// 使用 Hash History 確保在 Capacitor WebView 與離線靜態檔案模式下路由 100% 正常運作
const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    {
      path: '/connect',
      name: 'connect',
      component: () => import('@/views/ConnectView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      name: 'home',
      component: () => import('@/views/HomeView.vue'),
    },
    {
      path: '/files',
      name: 'files',
      component: () => import('@/views/FilesView.vue'),
    },
    {
      path: '/photos',
      name: 'photos',
      component: () => import('@/views/PhotosView.vue'),
    },
    {
      path: '/transfers',
      name: 'transfers',
      component: () => import('@/views/TransfersView.vue'),
    },
    {
      path: '/remote-downloads',
      name: 'remote-downloads',
      component: () => import('@/views/RemoteDownloadsView.vue'),
    },
    {
      path: '/shares',
      name: 'shares',
      component: () => import('@/views/SharesView.vue'),
    },
    {
      path: '/settings',
      name: 'settings',
      component: () => import('@/views/SettingsView.vue'),
    },
  ],
})

router.beforeEach(async (to) => {
  const session = useSessionStore()
  if (!session.initialized) {
    await session.hydrate()
  }
  if (!to.meta.public && !session.isAuthenticated) {
    return { name: 'connect' }
  }
  return true
})

export default router
