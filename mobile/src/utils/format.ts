import type { PreviewKind } from '@/domain/models'

/**
 * 格式化檔案位元組為人類易讀字串（例如 12.4 MiB）。
 */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const exponent = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const value = bytes / Math.pow(1024, exponent)
  return `${value >= 100 || exponent === 0 ? value.toFixed(0) : value.toFixed(1)} ${units[exponent]}`
}

/**
 * 格式化 ISO 時間字串為繁體中文簡潔時間。
 */
export function formatDateTime(iso: string): string {
  if (!iso) return '-'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return new Intl.DateTimeFormat('zh-TW', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).format(date)
}

/**
 * 規範化伺服器網址（補齊協定、移除尾端斜線、阻擋明顯無效格式）。
 */
export function normalizeServerUrl(raw: string): string {
  const trimmed = raw.trim().replace(/\/+$/, '')
  if (!trimmed) {
    throw new Error('請輸入 MyCloud 伺服器網址')
  }
  const hasExplicitScheme = /^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(trimmed)
  if (hasExplicitScheme && !/^https?:\/\//i.test(trimmed)) {
    throw new Error('僅支援 http:// 或 https:// 連線協定')
  }
  const withScheme = hasExplicitScheme ? trimmed : `https://${trimmed}`
  let parsed: URL
  try {
    parsed = new URL(withScheme)
  } catch {
    throw new Error('伺服器網址格式不正確，請輸入例如 https://cloud.example.com')
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
    throw new Error('僅支援 http:// 或 https:// 連線協定')
  }
  return parsed.toString().replace(/\/+$/, '')
}

/**
 * 依副檔名與 MIME 類型判斷行動端預覽模式（與桌面端規則一致）。
 */
export function detectPreviewKind(fileName: string, mimeType = ''): PreviewKind {
  const lowerName = fileName.toLowerCase()
  const extIndex = lowerName.lastIndexOf('.')
  const ext = extIndex >= 0 ? lowerName.slice(extIndex) : ''
  const mime = mimeType.toLowerCase().trim()

  if (['.jpg', '.jpeg', '.png', '.gif', '.webp', '.bmp', '.svg', '.avif', '.heic'].includes(ext)) return 'image'
  if (['.mp4', '.webm', '.mov', '.m4v', '.mkv', '.ogv'].includes(ext)) return 'video'
  if (['.mp3', '.wav', '.ogg', '.m4a', '.flac', '.aac', '.opus'].includes(ext)) return 'audio'
  if (ext === '.pdf') return 'pdf'
  if (ext === '.zip') return 'zip'
  if (
    [
      '.txt', '.md', '.markdown', '.json', '.yaml', '.yml', '.toml', '.xml', '.csv', '.log',
      '.ini', '.conf', '.go', '.ts', '.tsx', '.js', '.jsx', '.vue', '.html', '.css', '.py', '.sql', '.sh',
    ].includes(ext)
  ) {
    return 'text'
  }

  if (mime.startsWith('image/')) return 'image'
  if (mime.startsWith('video/')) return 'video'
  if (mime.startsWith('audio/')) return 'audio'
  if (mime === 'application/pdf') return 'pdf'
  if (mime === 'application/zip' || mime === 'application/x-zip-compressed') return 'zip'
  if (mime.startsWith('text/') || mime.includes('json') || mime.includes('xml')) return 'text'
  return 'unsupported'
}

/**
 * 計算二進位資料的 SHA-256 十六進位字串（優先使用 Web Crypto 硬體加速，不支援時降級為純 JS 實作）。
 */
export async function sha256Hex(buffer: ArrayBuffer): Promise<string> {
  if (typeof crypto !== 'undefined' && crypto.subtle) {
    const digest = await crypto.subtle.digest('SHA-256', buffer)
    return bytesToHex(new Uint8Array(digest))
  }
  return pureJsSha256Hex(new Uint8Array(buffer))
}

/**
 * 串流計算 Blob/File 的整檔 SHA-256（行動端安全降級：在支援 Web Crypto 時直接計算）。
 */
export async function computeBlobSha256(blob: Blob): Promise<string> {
  const buf = await blob.arrayBuffer()
  return sha256Hex(buf)
}

function bytesToHex(bytes: Uint8Array): string {
  let out = ''
  for (let i = 0; i < bytes.length; i++) {
    out += bytes[i].toString(16).padStart(2, '0')
  }
  return out
}

/**
 * 純 JS SHA-256 降級實作（供非 HTTPS 內網開發環境或受限 WebView 使用）。
 */
function pureJsSha256Hex(data: Uint8Array): string {
  const K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ])
  let h0 = 0x6a09e667
  let h1 = 0xbb67ae85
  let h2 = 0x3c6ef372
  let h3 = 0xa54ff53a
  let h4 = 0x510e527f
  let h5 = 0x9b05688c
  let h6 = 0x1f83d9ab
  let h7 = 0x5be0cd19

  const bitLen = data.length * 8
  const paddedLen = Math.ceil((data.length + 9) / 64) * 64
  const padded = new Uint8Array(paddedLen)
  padded.set(data)
  padded[data.length] = 0x80
  const view = new DataView(padded.buffer)
  view.setUint32(paddedLen - 8, Math.floor(bitLen / 0x100000000), false)
  view.setUint32(paddedLen - 4, bitLen >>> 0, false)

  const w = new Uint32Array(64)
  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let i = 0; i < 16; i++) {
      w[i] = view.getUint32(offset + i * 4, false)
    }
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3)
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10)
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0
    }
    let a = h0, b = h1, c = h2, d = h3, e = h4, f = h5, g = h6, h = h7
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25)
      const ch = (e & f) ^ (~e & g)
      const temp1 = (h + S1 + ch + K[i] + w[i]) >>> 0
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22)
      const maj = (a & b) ^ (a & c) ^ (b & c)
      const temp2 = (S0 + maj) >>> 0
      h = g
      g = f
      f = e
      e = (d + temp1) >>> 0
      d = c
      c = b
      b = a
      a = (temp1 + temp2) >>> 0
    }
    h0 = (h0 + a) >>> 0
    h1 = (h1 + b) >>> 0
    h2 = (h2 + c) >>> 0
    h3 = (h3 + d) >>> 0
    h4 = (h4 + e) >>> 0
    h5 = (h5 + f) >>> 0
    h6 = (h6 + g) >>> 0
    h7 = (h7 + h) >>> 0
  }
  const out = new Uint8Array(32)
  const outView = new DataView(out.buffer)
  ;[h0, h1, h2, h3, h4, h5, h6, h7].forEach((val, idx) => outView.setUint32(idx * 4, val, false))
  return bytesToHex(out)
}

function rotr(value: number, bits: number): number {
  return (value >>> bits) | (value << (32 - bits))
}
