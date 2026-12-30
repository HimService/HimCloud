<script setup lang="ts">
import {computed} from 'vue'
const props=defineProps<{text:string;markdown:boolean}>()
const lines=computed(()=>{
 let code=false
 return props.text.split('\n').slice(0,3000).map((line,i)=>{
  if(props.markdown&&line.startsWith('```')){code=!code;return {i,style:'hidden',parts:[]}}
  const heading=props.markdown&&!code?line.match(/^(#{1,4}) /):null
  const content=heading?line.slice(heading[0].length):line
  const parts=props.markdown&&!code?content.split(/(\*\*[^*]+\*\*|`[^`]+`)/g):content.split(/(\/\/.*|#[^\n]*|"[^"]*"|'[^']*'|\b(?:const|let|if|else|func|return|function|for|import|from|var|type|true|false|null|def|class|local|end|then|do|while|async|await)\b|\b\d+\b)/g)
  return {i,style:heading?'font-bold mt-5 mb-2 '+(heading[1].length===1?'text-2xl':'text-lg'):code?'bg-slate-800 font-mono':props.markdown?'':'font-mono',parts:parts.map((p,j)=>{
   if(!(j%2))return {p,style:''}
   if(props.markdown&&!code)return p.startsWith('*')?{p:p.slice(2,-2),style:'font-bold'}:{p:p.slice(1,-1),style:'font-mono text-amber-300'}
   return {p,style:/^(\/\/|#)/.test(p)?'text-slate-400':/^['"]/.test(p)?'text-emerald-300':/^\d/.test(p)?'text-orange-300':'text-sky-300'}
  })}
 })
})
</script>
<template>
<div class="bg-slate-950 text-slate-100 h-[60vh] overflow-auto rounded-xl p-4 whitespace-pre-wrap break-words leading-relaxed">
<div v-for="l in lines" :key="l.i" :class="l.style" class="min-h-5"><span v-if="!markdown" class="inline-block w-12 text-slate-500 select-none">{{l.i+1}}</span><span v-for="(part,i) in l.parts" :key="i" :class="part.style">{{part.p}}</span></div>
<p v-if="lines.length>=3000">格式化預覽最多顯示 3,000 行，切回原文可繼續閱讀。</p>
</div>
</template>