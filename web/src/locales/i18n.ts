import { computed, ref } from 'vue'
import { zhTW } from './zh-TW'
import { enUS } from './en-US'

export type LocaleCode = 'zh-TW' | 'en-US'

const STORAGE_KEY = 'mycloud_locale'
const messages = {
  'zh-TW': zhTW,
  'en-US': enUS,
} as const

function detectInitialLocale(): LocaleCode {
  if (typeof window === 'undefined') return 'zh-TW'
  const saved = window.localStorage.getItem(STORAGE_KEY)
  if (saved === 'zh-TW' || saved === 'en-US') return saved
  return navigator.language.toLowerCase().startsWith('en') ? 'en-US' : 'zh-TW'
}

const currentLocale = ref<LocaleCode>(detectInitialLocale())

export function useI18n() {
  const locale = computed({
    get: () => currentLocale.value,
    set: (val: LocaleCode) => {
      currentLocale.value = val
      if (typeof window !== 'undefined') {
        window.localStorage.setItem(STORAGE_KEY, val)
        document.documentElement.lang = val === 'en-US' ? 'en' : 'zh-Hant-TW'
      }
    },
  })

  const dict = computed(() => messages[currentLocale.value])

  function setLocale(val: LocaleCode) {
    locale.value = val
  }

  return {
    locale,
    dict,
    setLocale,
  }
}
