import { Capacitor, registerPlugin } from '@capacitor/core'

export interface NativeUploadChunkOptions {
  url: string
  token: string
  chunkSha256: string
  dataBase64: string
}

export interface NativeUploadChunkResult {
  status: number
  body: string
}

export interface NativeFetchDataUrlOptions {
  url: string
  maxBytes?: number
  mimeType?: string
}

export interface NativeFetchDataUrlResult {
  dataUrl: string
  mimeType: string
  sizeBytes: number
}

export interface NativeDownloadOptions {
  url: string
  fileName: string
  mimeType?: string
}

export interface NativeDownloadResult {
  downloadId: number
  fileName: string
}

export interface NativeOpenExternalOptions {
  url: string
  mimeType?: string
}

interface NativeTransferPluginContract {
  uploadChunk(options: NativeUploadChunkOptions): Promise<NativeUploadChunkResult>
  fetchDataUrl(options: NativeFetchDataUrlOptions): Promise<NativeFetchDataUrlResult>
  downloadFile(options: NativeDownloadOptions): Promise<NativeDownloadResult>
  playVideoInApp(options: { url: string; title?: string }): Promise<void>
  openExternalUrl(options: NativeOpenExternalOptions): Promise<void>
}

const NativeTransferRaw = registerPlugin<NativeTransferPluginContract>('NativeTransfer')

/**
 * 將 ArrayBuffer 安全分塊轉換為 Base64（避免大陣列展開造成呼叫堆疊溢位）。
 */
export function arrayBufferToBase64(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer)
  if (bytes.length === 0) return ''
  const chunkSize = 0x8000 // 32 KiB
  const parts: string[] = []
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const sub = bytes.subarray(i, Math.min(i + chunkSize, bytes.length))
    parts.push(String.fromCharCode.apply(null, Array.from(sub)))
  }
  return btoa(parts.join(''))
}

/**
 * 行動端原生傳輸與檔案開啟封裝（自動判斷是否處於 Capacitor 原生環境）。
 */
export const nativeTransfer = {
  isAvailable(): boolean {
    return Capacitor.isNativePlatform()
  },

  async uploadChunk(
    url: string,
    token: string,
    chunkSha256: string,
    chunkBuffer: ArrayBuffer,
  ): Promise<NativeUploadChunkResult> {
    return NativeTransferRaw.uploadChunk({
      url,
      token,
      chunkSha256,
      dataBase64: arrayBufferToBase64(chunkBuffer),
    })
  },

  async fetchDataUrl(url: string, mimeType?: string, maxBytes?: number): Promise<NativeFetchDataUrlResult> {
    return NativeTransferRaw.fetchDataUrl({ url, mimeType, maxBytes })
  },

  async downloadFile(url: string, fileName: string, mimeType?: string): Promise<'native' | 'browser'> {
    if (Capacitor.isNativePlatform()) {
      await NativeTransferRaw.downloadFile({ url, fileName, mimeType })
      return 'native'
    }
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = fileName
    anchor.target = '_blank'
    anchor.rel = 'noopener'
    document.body.appendChild(anchor)
    anchor.click()
    document.body.removeChild(anchor)
    return 'browser'
  },

  async playVideoInApp(url: string, title?: string): Promise<boolean> {
    if (Capacitor.isNativePlatform()) {
      await NativeTransferRaw.playVideoInApp({ url, title })
      return true
    }
    return false
  },

  async openExternalUrl(url: string, mimeType?: string): Promise<void> {
    if (Capacitor.isNativePlatform()) {
      await NativeTransferRaw.openExternalUrl({ url, mimeType })
      return
    }
    window.open(url, '_blank', 'noopener')
  },
}
