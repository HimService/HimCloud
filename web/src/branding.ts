import { reactive } from 'vue'
import { apiRequest } from '@/api/client'

export const defaults = {name:'MyCloud', color:'#2563eb', welcome:'登入您的雲端硬碟', footer:'', theme:'light', logo:'', icon:'', background:''}
export type Branding = typeof defaults
export const brand = reactive({...defaults})
export const brandReady = reactive({loaded:false})
export function readable(color:string){
  const rgb=[1,3,5].map(i=>parseInt(color.slice(i,i+2),16)/255)
    .map(v=>v<=0.04045?v/12.92:((v+0.055)/1.055)**2.4)
  return rgb[0]*0.2126+rgb[1]*0.7152+rgb[2]*0.0722 <= 0.1833
}
const safeColorRe = /^#[0-9a-fA-F]{6}$/
const safeBrandImage = (v: string) => /^data:image\/(?:png|jpeg);base64,[A-Za-z0-9+/=]+$/.test(v) ? v : ''

export function applyBrand(b: Branding) {
  if(!b.name || !b.color) return
  const safeColor = safeColorRe.test(b.color) ? b.color : defaults.color
  const sanitized: Branding = {
    ...b,
    color: safeColor,
    logo: safeBrandImage(b.logo || ''),
    icon: safeBrandImage(b.icon || ''),
    background: safeBrandImage(b.background || ''),
  }
  brandReady.loaded=true
  Object.assign(brand,sanitized)
  document.title=sanitized.name
  const root=document.documentElement
  const theme=localStorage.getItem('mycloud_theme') || sanitized.theme
  root.classList.toggle('dark',theme==='dark'||(theme==='system' && matchMedia('(prefers-color-scheme: dark)').matches))
  for(const [level,amount] of Object.entries({50:95,100:90,200:78,300:60,400:38,500:15,600:0,700:-18,800:-35,900:-52,950:-72})){
    root.style.setProperty('--color-blue-'+level, 'color-mix(in srgb, '+safeColor+', '+(amount<0?'black':'white')+' '+Math.abs(amount)+'%)')
  }
  document.getElementById('brand-icon')?.remove()
  if(sanitized.icon || sanitized.logo){
    const link=document.createElement('link')
    link.id='brand-icon'
    link.rel='icon'
    link.href=sanitized.icon || sanitized.logo
    document.head.append(link)
  }
}
export const loadBrand=()=>apiRequest<Branding>('/api/v1/branding',{signal:AbortSignal.timeout(8000)}).then(applyBrand)
