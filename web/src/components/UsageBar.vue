<script setup lang="ts">
import {computed} from 'vue'
const props=defineProps<{value:number;max?:number;label:string;capacity?:boolean;pending?:boolean}>()
const percent=computed(()=>{
 const max=props.max??100
 return max>0&&Number.isFinite(props.value)?Math.max(0,Math.min(100,100*props.value/max)):0
})
const tone=computed(()=>props.capacity&&percent.value>=95?'bg-rose-500':props.capacity&&percent.value>=80?'bg-amber-500':'bg-blue-600')
</script>
<template>
 <div class="meter-track" role="progressbar" :aria-label="label" :aria-valuenow="pending?undefined:percent" aria-valuemin="0" aria-valuemax="100">
  <div :class="[tone,{'animate-pulse':pending}]" :style="{width:(pending?40:percent)+'%',minWidth:percent>0?'3px':'0'}"/>
 </div>
</template>
