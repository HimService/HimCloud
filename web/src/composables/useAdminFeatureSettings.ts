import { computed, ref } from 'vue'
import { apiRequest } from '@/api/client'
import type { FeatureSectionKey, FeatureSettings } from '@/types/adminFeatures'
import {
  cloneFeatureSettings,
  createDefaultFeatureSettings,
  hasFeatureSliceChanges,
  mergeFeatureSlice,
  normalizeFeatureSettings,
} from '@/utils/adminFeatures'

/**
 * 管理員功能設定的載入與獨立切片保存 Composable。
 * 每個 `/admin/features/:featureKey` 子頁皆可獨立使用，保存時僅更新自己所屬的設定區塊。
 */
export function useAdminFeatureSettings(getSectionKeys: () => readonly FeatureSectionKey[]) {
  const form = ref<FeatureSettings>(createDefaultFeatureSettings())
  const savedSnapshot = ref<FeatureSettings>(createDefaultFeatureSettings())
  const loading = ref(false)
  const saving = ref(false)
  const notice = ref('')
  const errorMsg = ref('')

  const isDirty = computed(() =>
    hasFeatureSliceChanges(savedSnapshot.value, form.value, getSectionKeys()),
  )

  function clearFeedback() {
    notice.value = ''
    errorMsg.value = ''
  }

  async function load(): Promise<FeatureSettings | null> {
    loading.value = true
    errorMsg.value = ''
    try {
      const res = await apiRequest<{ features: FeatureSettings }>('/api/v1/admin/features')
      const normalized = normalizeFeatureSettings(res.features)
      form.value = cloneFeatureSettings(normalized)
      savedSnapshot.value = cloneFeatureSettings(normalized)
      return normalized
    } catch (err) {
      errorMsg.value = err instanceof Error ? err.message : '讀取功能設定失敗'
      return null
    } finally {
      loading.value = false
    }
  }

  /**
   * 僅保存當前功能頁面負責的設定區塊。
   * 為了避免覆蓋其他分頁同時修改的設定，先讀取最新伺服器狀態再合併當前切片送出。
   */
  async function saveSlice(beforeMerge?: (draft: FeatureSettings) => void): Promise<boolean> {
    saving.value = true
    clearFeedback()
    try {
      if (beforeMerge) {
        beforeMerge(form.value)
      }
      const sectionKeys = getSectionKeys()
      const latestRes = await apiRequest<{ features: FeatureSettings }>('/api/v1/admin/features')
      const mergedPayload = mergeFeatureSlice(latestRes.features, form.value, sectionKeys)

      const res = await apiRequest<{ features: FeatureSettings; message?: string }>(
        '/api/v1/admin/features',
        {
          method: 'PUT',
          body: JSON.stringify({ features: mergedPayload }),
        },
      )
      const normalized = normalizeFeatureSettings(res.features)
      form.value = cloneFeatureSettings(normalized)
      savedSnapshot.value = cloneFeatureSettings(normalized)
      notice.value = res.message || '此功能設定已儲存並即時生效'
      return true
    } catch (err) {
      errorMsg.value = err instanceof Error ? err.message : '儲存設定失敗'
      return false
    } finally {
      saving.value = false
    }
  }

  function resetDraft() {
    form.value = cloneFeatureSettings(savedSnapshot.value)
    clearFeedback()
  }

  return {
    form,
    savedSnapshot,
    loading,
    saving,
    notice,
    errorMsg,
    isDirty,
    load,
    saveSlice,
    resetDraft,
    clearFeedback,
  }
}
