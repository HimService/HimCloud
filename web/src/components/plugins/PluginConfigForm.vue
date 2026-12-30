<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { Save, X } from 'lucide-vue-next'
import type { PluginView } from '@/api/plugins'

interface SchemaProp {
  key: string
  type: string
  title: string
  description?: string
  default?: unknown
  enum?: unknown[]
  required: boolean
}

const props = defineProps<{
  plugin: PluginView | null
  saving: boolean
}>()

const emit = defineEmits<{
  close: []
  save: [config: Record<string, unknown>]
}>()

const formValues = reactive<Record<string, unknown>>({})
const rawJsonText = ref('{}')
const parseError = ref('')

const schemaFields = computed<SchemaProp[]>(() => {
  const schema = props.plugin?.config_schema
  if (!schema || typeof schema !== 'object') return []
  const rawProps = (schema as Record<string, unknown>).properties
  if (!rawProps || typeof rawProps !== 'object') return []
  const requiredList = Array.isArray((schema as Record<string, unknown>).required)
    ? ((schema as Record<string, unknown>).required as string[])
    : []
  const reqSet = new Set(requiredList)

  return Object.entries(rawProps as Record<string, Record<string, unknown>>).map(([key, def]) => ({
    key,
    type: String(def?.type || 'string'),
    title: String(def?.title || key),
    description: def?.description ? String(def.description) : undefined,
    default: def?.default,
    enum: Array.isArray(def?.enum) ? def.enum : undefined,
    required: reqSet.has(key),
  }))
})

watch(
  () => props.plugin,
  (p) => {
    parseError.value = ''
    Object.keys(formValues).forEach((k) => delete formValues[k])
    if (!p) return
    const current = p.config || {}
    if (schemaFields.value.length > 0) {
      for (const field of schemaFields.value) {
        if (current[field.key] !== undefined) {
          formValues[field.key] = current[field.key]
        } else if (field.default !== undefined) {
          formValues[field.key] = field.default
        } else if (field.type === 'boolean') {
          formValues[field.key] = false
        } else if (field.type === 'number' || field.type === 'integer') {
          formValues[field.key] = 0
        } else {
          formValues[field.key] = ''
        }
      }
    } else {
      rawJsonText.value = JSON.stringify(current, null, 2)
    }
  },
  { immediate: true },
)

function handleSubmit() {
  parseError.value = ''
  if (schemaFields.value.length > 0) {
    const out: Record<string, unknown> = {}
    for (const field of schemaFields.value) {
      const val = formValues[field.key]
      if (field.type === 'number' || field.type === 'integer') {
        const n = Number(val)
        if (Number.isNaN(n)) {
          parseError.value = `欄位「${field.title}」必須為有效數字`
          return
        }
        out[field.key] = field.type === 'integer' ? Math.trunc(n) : n
      } else if (field.type === 'boolean') {
        out[field.key] = Boolean(val)
      } else {
        out[field.key] = val ?? ''
      }
    }
    emit('save', out)
    return
  }

  try {
    const parsed = JSON.parse(rawJsonText.value || '{}')
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      parseError.value = '設定內容必須為 JSON 物件（例如 {"key": "value"}）'
      return
    }
    emit('save', parsed as Record<string, unknown>)
  } catch (err) {
    parseError.value = 'JSON 格式錯誤：' + (err instanceof Error ? err.message : String(err))
  }
}
</script>

<template>
  <div
    v-if="plugin"
    class="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div class="w-full max-w-lg rounded-2xl bg-white shadow-2xl border border-slate-200 overflow-hidden">
      <div class="flex items-center justify-between border-b border-slate-200 px-6 py-4">
        <div>
          <h3 class="font-semibold text-slate-900">插件設定</h3>
          <p class="text-xs text-slate-500">{{ plugin.name }} ({{ plugin.id }})</p>
        </div>
        <button
          type="button"
          class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600"
          @click="emit('close')"
        >
          <X class="size-4" />
        </button>
      </div>

      <form class="max-h-[65vh] overflow-y-auto px-6 py-5 space-y-4" @submit.prevent="handleSubmit">
        <div v-if="parseError" class="rounded-lg border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-sm text-rose-700">
          {{ parseError }}
        </div>

        <template v-if="schemaFields.length > 0">
          <div v-for="field in schemaFields" :key="field.key" class="space-y-1.5">
            <label v-if="field.type !== 'boolean'" class="block text-sm font-medium text-slate-700">
              {{ field.title }}
              <span v-if="field.required" class="text-rose-500">*</span>
            </label>

            <label v-if="field.type === 'boolean'" class="flex items-center gap-2.5 cursor-pointer select-none">
              <input
                v-model="formValues[field.key]"
                type="checkbox"
                class="size-4 rounded border-slate-300 text-blue-600 focus:ring-blue-500"
              />
              <span class="text-sm font-medium text-slate-700">{{ field.title }}</span>
            </label>

            <select
              v-else-if="field.enum && field.enum.length > 0"
              v-model="formValues[field.key]"
              class="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-blue-500 focus:outline-none"
            >
              <option v-for="opt in field.enum" :key="String(opt)" :value="opt">{{ opt }}</option>
            </select>

            <input
              v-else-if="field.type === 'number' || field.type === 'integer'"
              v-model.number="formValues[field.key]"
              type="number"
              :step="field.type === 'integer' ? 1 : 'any'"
              :required="field.required"
              class="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-blue-500 focus:outline-none"
            />

            <input
              v-else
              v-model="formValues[field.key]"
              type="text"
              :required="field.required"
              class="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-blue-500 focus:outline-none"
            />

            <p v-if="field.description" class="text-xs text-slate-500">{{ field.description }}</p>
          </div>
        </template>

        <div v-else class="space-y-1.5">
          <label class="block text-sm font-medium text-slate-700">JSON 設定內容</label>
          <textarea
            v-model="rawJsonText"
            rows="8"
            class="w-full rounded-lg border border-slate-300 p-3 font-mono text-xs focus:border-blue-500 focus:outline-none"
          />
          <p class="text-xs text-slate-500">此插件未提供 config_schema，請直接以 JSON 物件編輯設定。</p>
        </div>

        <div class="flex items-center justify-end gap-2.5 pt-2">
          <button
            type="button"
            class="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="emit('close')"
          >
            取消
          </button>
          <button
            type="submit"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 disabled:opacity-50"
          >
            <Save class="size-4" />
            {{ saving ? '儲存中…' : '儲存並套用' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>
