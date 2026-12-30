import {ref} from 'vue'
import {defineStore} from 'pinia'
import {apiRequest} from '@/api/client'
export const usePlayer=defineStore('player',()=>{
 const queue=ref<{id:string;name:string}[]>([]),index=ref(-1),url=ref(''),repeat=ref(false),shuffle=ref(false),error=ref('')
 let serial=0
 async function play(n:number){
  if(!queue.value.length)return
  const token=++serial
  index.value=(n+queue.value.length)%queue.value.length
  error.value=''
  url.value=''
  try{
   const res=await apiRequest<{url:string}>('/api/v1/files/'+queue.value[index.value].id+'/download-ticket',{method:'POST',body:JSON.stringify({purpose:'preview_media'})})
   if(serial===token)url.value=res.url
  }catch{if(serial===token)error.value='播放失敗'}
 }
 function add(f:{id:string;name:string}){
  if(!queue.value.some(x=>x.id===f.id))queue.value.push({id:f.id,name:f.name})
  if(index.value<0)void play(0)
 }
 function next(){void play(shuffle.value?Math.floor(Math.random()*queue.value.length):index.value+1)}
 function stop(){serial++;queue.value=[];url.value='';index.value=-1}
 return {queue,index,url,repeat,shuffle,error,play,add,next,stop}
})
