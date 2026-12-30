import { onMounted, onUnmounted, ref } from 'vue'

export interface SectionPosition {
  id: string
  /** 該章節頂部相對於視窗頂部的距離（getBoundingClientRect().top） */
  top: number
}

export interface ScrollSpyOptions {
  /** 判定章節進入閱讀區的視窗頂部偏移量（px），預設 120 */
  offset?: number
}

/**
 * 純函式：根據各章節目前與視窗頂部的距離，計算最符合目前閱讀位置的章節 ID。
 * 規則：選擇最後一個 `top <= offset` 的章節；若所有章節皆在 offset 下方，回傳第一個章節。
 */
export function resolveActiveSectionId(
  positions: SectionPosition[],
  offset = 120,
  isAtBottom = false
): string {
  if (positions.length === 0) return ''
  if (isAtBottom) {
    return positions[positions.length - 1].id
  }

  let currentId = positions[0].id
  for (const item of positions) {
    if (item.top <= offset) {
      currentId = item.id
    } else {
      break
    }
  }
  return currentId
}

/**
 * 捲動追蹤 Composable：
 * 當頁面滾動時自動更新目前閱讀中的章節 ID，並提供平滑捲動至指定章節的方法。
 */
export function useScrollSpy(sectionIds: string[], options: ScrollSpyOptions = {}) {
  const offset = options.offset ?? 120
  const activeSection = ref(sectionIds[0] ?? '')
  let rafId: number | null = null

  function updateActiveSection() {
    rafId = null
    const positions: SectionPosition[] = []
    for (const id of sectionIds) {
      const el = document.getElementById(id)
      if (!el) continue
      positions.push({
        id,
        top: el.getBoundingClientRect().top,
      })
    }
    if (positions.length === 0) return

    // 判斷是否已捲動至頁面底部，確保最後一個較短的章節也能正確高亮
    const docEl = document.documentElement
    const isAtBottom =
      window.innerHeight + window.scrollY >= docEl.scrollHeight - 24 && window.scrollY > 0

    activeSection.value = resolveActiveSectionId(positions, offset, isAtBottom)
  }

  function onScroll() {
    if (rafId !== null) return
    rafId = window.requestAnimationFrame(updateActiveSection)
  }

  function scrollToSection(id: string) {
    const el = document.getElementById(id)
    if (!el) return
    activeSection.value = id
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
    if (window.history?.replaceState) {
      window.history.replaceState(null, '', `#${id}`)
    }
  }

  onMounted(() => {
    // 若網址已帶有 hash，初始化時捲動並同步高亮
    const hashId = window.location.hash.replace(/^#/, '')
    if (hashId && sectionIds.includes(hashId)) {
      activeSection.value = hashId
    } else {
      updateActiveSection()
    }
    window.addEventListener('scroll', onScroll, { passive: true })
    window.addEventListener('resize', onScroll, { passive: true })
  })

  onUnmounted(() => {
    window.removeEventListener('scroll', onScroll)
    window.removeEventListener('resize', onScroll)
    if (rafId !== null) {
      window.cancelAnimationFrame(rafId)
      rafId = null
    }
  })

  return {
    activeSection,
    scrollToSection,
  }
}
