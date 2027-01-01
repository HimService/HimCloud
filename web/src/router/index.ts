import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '@/stores/auth'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/setup',
      name: 'setup',
      component: () => import('@/views/SetupView.vue'),
      meta: { public: true },
    },
    {
      path: '/login',
      name: 'login',
      component: () => import('@/views/LoginView.vue'),
      meta: { public: true },
    },
    {
      path: '/login/2fa',
      name: 'login-2fa',
      component: () => import('@/views/TwoFactorView.vue'),
      meta: { public: true },
    },
    {
      path: '/register',
      name: 'register',
      component: () => import('@/views/RegisterView.vue'),
      meta: { public: true },
    },
    {
      path: '/forgot-password',
      name: 'forgot-password',
      component: () => import('@/views/ForgotPasswordView.vue'),
      meta: { public: true },
    },
    {
      path: '/s/:token',
      name: 'public-share',
      component: () => import('@/views/PublicShareView.vue'),
      meta: { public: true },
    },
    {
      path: '/request/:token',
      name: 'public-request',
      component: () => import('@/views/PublicRequestView.vue'),
      meta: { public: true },
    },
    {
      path: '/docs/developer',
      name: 'developer-docs',
      component: () => import('@/views/DeveloperDocsView.vue'),
      meta: { public: true },
    },
    {
      path: '/',
      component: () => import('@/layouts/AppLayout.vue'),
      children: [
        {
          path: '',
          name: 'home',
          component: () => import('@/views/HomeView.vue'),
        },
        ...['storage','photos','search','notifications','shared'].map(path=>({path,name:path,component:()=>import('@/views/LibraryView.vue')})),
        {path:'requests',name:'requests',component:()=>import('@/views/SpecialFilesView.vue'),meta:{specialMode:'shares'}},
        {
          path:'drives',
          name:'drives',
          component: () => import('@/views/DriveBrowserView.vue'),
        },
        {
          path: 'drives/:driveId',
          name: 'drive-detail',
          component: () => import('@/views/DriveBrowserView.vue'),
        },
        {
          path: 'recent',
          name: 'recent',
          component: () => import('@/views/SpecialFilesView.vue'),
          meta: { specialMode: 'recent' },
        },
        {
          path: 'starred',
          name: 'starred',
          component: () => import('@/views/SpecialFilesView.vue'),
          meta: { specialMode: 'starred' },
        },
        {
          path: 'shares',
          name: 'shares',
          component: () => import('@/views/SpecialFilesView.vue'),
          meta: { specialMode: 'shares' },
        },
        {
          path: 'transfers',
          name: 'transfers',
          component: () => import('@/views/TransfersView.vue'),
        },
        {
          path: 'remote-downloads',
          name: 'remote-downloads',
          component: () => import('@/views/RemoteDownloadsView.vue'),
        },
        {
          path: 'trash',
          name: 'trash',
          component: () => import('@/views/SpecialFilesView.vue'),
          meta: { specialMode: 'trash' },
        },
        {
          path: 'settings',
          name: 'settings',
          component: () => import('@/views/SettingsView.vue'),
        },
        {
          path: 'benefits',
          name: 'benefits',
          component: () => import('@/views/BenefitsView.vue'),
        },
        {
          path: 'docs/api',
          name: 'api-docs',
          component: () => import('@/views/ApiDocsView.vue'),
        },
        {
          path: 'docs/cloudflare',
          name: 'cloudflare-docs',
          component: () => import('@/views/CloudflareDocsView.vue'),
          meta: { requiresAdmin: true },
        },
      ],
    },
    {
      path: '/admin',
      component: () => import('@/layouts/AdminLayout.vue'),
      meta: { requiresAdmin: true },
      children: [
        {
          path: 'branding',
          name: 'admin-branding',
          component: () => import('@/views/admin/BrandingView.vue'),
        },
        {
          path: '',
          name: 'admin-dashboard',
          component: () => import('@/views/admin/AdminDashboardView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'nodes',
          name: 'admin-nodes',
          component: () => import('@/views/admin/AdminNodesView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'users',
          name: 'admin-users',
          component: () => import('@/views/admin/AdminUsersView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path:'announcements',name:'admin-announcements',component:()=>import('@/views/admin/AnnouncementsView.vue'),meta:{requiresAdmin:true},
        },
        {
          path: 'plans',
          name: 'admin-plans',
          component: () => import('@/views/admin/AdminPlansView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'features',
          name: 'admin-features',
          component: () => import('@/views/admin/AdminFeaturesView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'features/:featureKey',
          name: 'admin-feature-detail',
          component: () => import('@/views/admin/AdminFeatureDetailView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'application-api',
          name: 'admin-application-api',
          component: () => import('@/views/admin/AdminApplicationApiView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'plugins',
          name: 'admin-plugins',
          component: () => import('@/views/admin/AdminPluginsView.vue'),
          meta: { requiresAdmin: true },
        },
        {
          path: 'updates',
          name: 'admin-updates',
          component: () => import('@/views/admin/AdminUpdatesView.vue'),
          meta: { requiresAdmin: true },
        },
      ],
    },
  ],
})

router.beforeEach(async (to) => {
  if (to.name === 'public-share' || to.name === 'public-request') {
    return true
  }

  const auth = useAuthStore()
  if (!auth.loaded) {
    await auth.bootstrap()
  }

  if (auth.setupStatus && !auth.setupStatus.initialized) {
    if (to.name !== 'setup') {
      return { name: 'setup' }
    }
    return true
  }

  if (to.name === 'setup') {
    return { name: auth.isAuthenticated ? 'home' : 'login' }
  }

  if (!to.meta.public && !auth.isAuthenticated) {
    return { name: 'login' }
  }

  if ((to.name === 'login' || to.name === 'login-2fa') && auth.isAuthenticated) {
    return { name: 'home' }
  }

  if (to.name === 'login-2fa' && !auth.hasPendingTwoFactor) {
    return { name: 'login' }
  }

  if (to.meta.requiresAdmin && !auth.isAdmin) {
    return { name: 'home' }
  }

  if(to.name==='home' && (router.currentRoute.value.name==='login'||router.currentRoute.value.name==='login-2fa')){
    const ux=(await import('@/stores/experience')).useExperience()
    await ux.init()
    if(ux.prefs.start==='/drives'||auth.drives.some(d=>ux.prefs.start==='/drives/'+d.id))return ux.prefs.start
  }
  return true
})

export default router
