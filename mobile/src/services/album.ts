import { Capacitor, registerPlugin } from '@capacitor/core'
export const isAndroid = Capacitor.getPlatform() === 'android'
export const album = registerPlugin<{
  enable(options: { server: string; base: string; key: string; drive: string; parent: string; wifi: boolean }): Promise<void>
  disable(): Promise<void>
  status(): Promise<{ server: string; status: string }>
}>('Album')
