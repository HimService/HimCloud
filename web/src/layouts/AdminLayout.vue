<script setup lang="ts">
import {useRoute} from 'vue-router'
import AnnouncementBar from "@/components/AnnouncementBar.vue"
import {ArrowLeft,Cloud,LayoutDashboard,Server,Users,Layers,Megaphone,Palette,Puzzle,SlidersHorizontal,RefreshCw,Terminal} from 'lucide-vue-next'
import {brand} from '@/branding'
const route = useRoute()
const links=[
  {to:'/admin',title:'系統總覽',icon:LayoutDashboard,exact:true},
  {to:'/admin/nodes',title:'節點管理',icon:Server},
  {to:'/admin/users',title:'使用者管理',icon:Users},
  {to:'/admin/plans',title:'方案管理',icon:Layers},
  {to:'/admin/features',title:'功能與限制',icon:SlidersHorizontal},
  {to:'/admin/application-api',title:'開發者 API',icon:Terminal},
  {to:'/admin/plugins',title:'插件管理',icon:Puzzle},
  {to:'/admin/announcements',title:'公告管理',icon:Megaphone},
  {to:'/admin/branding',title:'品牌與外觀',icon:Palette},
  {to:'/admin/updates',title:'系統更新',icon:RefreshCw},
]
function isLinkActive(link:{to:string;exact?:boolean}):boolean{
  if(link.exact)return route.path===link.to
  return route.path===link.to||route.path.startsWith(`${link.to}/`)
}
</script>
<template>
  <div class="min-h-screen lg:flex">
    <aside class="bg-slate-950 text-slate-300 lg:sticky lg:top-0 lg:h-screen lg:w-60 shrink-0 flex flex-col p-4 gap-4">
      <div class="flex gap-3 px-2 items-center lg:py-3">
        <img v-if="brand.logo" :src="brand.logo" alt="" class="size-10 object-contain"/>
        <Cloud v-else class="size-10 p-2 bg-blue-600 rounded-xl text-white"/>
        <div class="min-w-0"><div class="font-bold truncate text-white">{{ brand.name }}</div><div class="text-xs text-slate-400">管理員面板</div></div>
      </div>
      <nav class="flex lg:flex-col overflow-auto gap-1">
        <RouterLink v-for="link in links" :key="link.to" :to="link.to" :class="isLinkActive(link) ? 'bg-blue-600 text-white' : 'hover:bg-white/10'" class="flex shrink-0 gap-3 items-center text-sm rounded-lg p-3">
          <component :is="link.icon" class="size-4"/>{{ link.title }}
        </RouterLink>
      </nav>
      <RouterLink to="/" class="mt-auto border-t border-white/10 px-3 pt-4 flex items-center gap-3 text-sm hover:text-white"><ArrowLeft class="size-4"/>返回硬碟</RouterLink>
    </aside>
    <main class="min-w-0 flex-1 p-4 lg:p-8"><AnnouncementBar/><RouterView /></main>
  </div>
</template>
