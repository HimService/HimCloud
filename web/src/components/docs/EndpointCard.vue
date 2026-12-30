<template>
  <article
    class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4"
  >
    <!-- 端點標題與方法標籤 -->
    <div class="space-y-2">
      <div class="flex flex-wrap items-center gap-2.5">
        <span
          class="px-2.5 py-0.5 rounded-md text-xs font-bold font-mono tracking-wide"
          :class="methodBadgeClass"
        >
          {{ endpoint.method }}
        </span>
        <code class="text-sm font-mono font-semibold text-slate-900 dark:text-slate-100 break-all">
          {{ endpoint.path }}
        </code>
      </div>
      <div>
        <h3 class="text-base font-semibold text-slate-900 dark:text-slate-100">{{ endpoint.title }}</h3>
        <p class="text-sm text-slate-600 dark:text-slate-400 mt-1">{{ endpoint.summary }}</p>
      </div>
      <div class="text-xs text-slate-500 dark:text-slate-400">
        認證方式：<code class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800">{{ endpoint.authNote }}</code>
      </div>
    </div>

    <!-- 參數列表 -->
    <div v-if="endpoint.params && endpoint.params.length > 0" class="overflow-x-auto">
      <table class="w-full text-left text-xs border-collapse">
        <thead>
          <tr class="border-b border-slate-200 dark:border-slate-800 text-slate-500">
            <th class="py-2 pr-3 font-semibold">參數名稱</th>
            <th class="py-2 pr-3 font-semibold">位置</th>
            <th class="py-2 pr-3 font-semibold">必填</th>
            <th class="py-2 font-semibold">說明</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-slate-800/70">
          <tr v-for="param in endpoint.params" :key="`${param.location}-${param.name}`">
            <td class="py-2 pr-3 font-mono font-medium text-slate-800 dark:text-slate-200">{{ param.name }}</td>
            <td class="py-2 pr-3">
              <span class="px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-800 text-slate-600 dark:text-slate-300 font-mono">
                {{ param.location }}
              </span>
            </td>
            <td class="py-2 pr-3">
              <span
                class="text-xs font-medium"
                :class="param.required ? 'text-rose-600 dark:text-rose-400' : 'text-slate-400'"
              >
                {{ param.required ? '必填' : '選填' }}
              </span>
            </td>
            <td class="py-2 text-slate-600 dark:text-slate-400">{{ param.description }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Request / Response JSON 範例 -->
    <div
      v-if="endpoint.requestExample || endpoint.responseExample"
      class="grid grid-cols-1 lg:grid-cols-2 gap-3"
    >
      <div v-if="endpoint.requestExample" class="space-y-1.5">
        <div class="text-xs font-semibold text-slate-500">Request Body 範例 (JSON)</div>
        <pre class="p-3 rounded-xl bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 text-xs font-mono overflow-x-auto"><code>{{ endpoint.requestExample }}</code></pre>
      </div>
      <div v-if="endpoint.responseExample" class="space-y-1.5" :class="{ 'lg:col-span-2': !endpoint.requestExample }">
        <div class="text-xs font-semibold text-slate-500">Response 範例 (JSON)</div>
        <pre class="p-3 rounded-xl bg-slate-50 dark:bg-slate-950 border border-slate-200 dark:border-slate-800 text-xs font-mono overflow-x-auto"><code>{{ endpoint.responseExample }}</code></pre>
      </div>
    </div>

    <!-- 多語言請求範例 -->
    <CodeSnippetBlock :tabs="endpoint.snippets" />
  </article>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ApiEndpointDoc } from '@/data/apiDocs'
import CodeSnippetBlock from '@/components/docs/CodeSnippetBlock.vue'

const props = defineProps<{
  endpoint: ApiEndpointDoc
}>()

const METHOD_STYLES: Record<string, string> = {
  GET: 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300',
  POST: 'bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300',
  PUT: 'bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300',
  PATCH: 'bg-violet-100 text-violet-700 dark:bg-violet-950 dark:text-violet-300',
  DELETE: 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300',
  PROPFIND: 'bg-cyan-100 text-cyan-700 dark:bg-cyan-950 dark:text-cyan-300',
  MKCOL: 'bg-indigo-100 text-indigo-700 dark:bg-indigo-950 dark:text-indigo-300',
  HEAD: 'bg-slate-200 text-slate-700 dark:bg-slate-800 dark:text-slate-300',
}

const methodBadgeClass = computed(() => METHOD_STYLES[props.endpoint.method] || METHOD_STYLES.HEAD)
</script>
