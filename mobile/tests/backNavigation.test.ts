import { describe, expect, it } from 'vitest'
import { BackNavigationController } from '@/platform/backNavigation'

describe('BackNavigationController 多層級返回鍵控制器', () => {
  it('應依 LIFO 順序優先由最上層攔截器消費（例如關閉預覽／彈窗／回上層資料夾）', async () => {
    const ctrl = new BackNavigationController(2000)
    const order: string[] = []
    let modalOpen = true

    const unregFolder = ctrl.register(() => {
      order.push('folder')
      return true
    })
    const unregModal = ctrl.register(() => {
      order.push('modal')
      if (modalOpen) {
        modalOpen = false
        return true
      }
      return false
    })

    const baseParams = {
      currentRouteName: 'files',
      canGoBack: true,
      goBack: () => order.push('router.back'),
      goHome: () => order.push('goHome'),
      onPromptExit: () => order.push('prompt'),
      onExitApp: () => order.push('exit'),
    }

    expect(await ctrl.handleBack(baseParams)).toBe('handled')
    expect(order).toEqual(['modal'])

    // 第二次按返回鍵時彈窗已關，改由資料夾攔截器消費
    expect(await ctrl.handleBack(baseParams)).toBe('handled')
    expect(order).toEqual(['modal', 'modal', 'folder'])

    unregModal()
    unregFolder()
  })

  it('在非首頁且無局部攔截器時應返回上一頁，而非退出 App', async () => {
    const ctrl = new BackNavigationController(2000)
    let wentBack = false
    let exited = false

    const res = await ctrl.handleBack({
      currentRouteName: 'remote-downloads',
      canGoBack: true,
      goBack: () => {
        wentBack = true
      },
      goHome: () => {},
      onPromptExit: () => {},
      onExitApp: () => {
        exited = true
      },
    })

    expect(res).toBe('navigated')
    expect(wentBack).toBe(true)
    expect(exited).toBe(false)
  })

  it('在首頁時第一次提示再按一次退出，2 秒內再按才真正退出', async () => {
    const ctrl = new BackNavigationController(2000)
    let prompts = 0
    let exits = 0

    const first = await ctrl.handleBack({
      currentRouteName: 'home',
      canGoBack: false,
      goBack: () => {},
      goHome: () => {},
      onPromptExit: () => {
        prompts++
      },
      onExitApp: () => {
        exits++
      },
      now: 1000,
    })
    expect(first).toBe('prompt_exit')
    expect(prompts).toBe(1)
    expect(exits).toBe(0)

    const second = await ctrl.handleBack({
      currentRouteName: 'home',
      canGoBack: false,
      goBack: () => {},
      goHome: () => {},
      onPromptExit: () => {
        prompts++
      },
      onExitApp: () => {
        exits++
      },
      now: 2500,
    })
    expect(second).toBe('exit')
    expect(exits).toBe(1)
  })
})
