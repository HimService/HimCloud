import { describe, expect, it } from 'vitest'
import { detectPreviewKind, formatBytes, normalizeServerUrl, sha256Hex } from '@/utils/format'

describe('format 工具函式', () => {
  it('能正確格式化檔案大小與邊界值', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(-10)).toBe('0 B')
    expect(formatBytes(512)).toBe('512 B')
    expect(formatBytes(1024)).toBe('1.0 KB')
    expect(formatBytes(15 * 1024 * 1024)).toBe('15.0 MB')
  })

  it('能規範化伺服器網址並拒絕不合法輸入', () => {
    expect(normalizeServerUrl('cloud.example.com/')).toBe('https://cloud.example.com')
    expect(normalizeServerUrl('http://127.0.0.1:8080///')).toBe('http://127.0.0.1:8080')
    expect(() => normalizeServerUrl('')).toThrow()
    expect(() => normalizeServerUrl('ftp://example.com')).toThrow()
  })

  it('能正確辨識行動端檔案預覽類型', () => {
    expect(detectPreviewKind('photo.HEIC')).toBe('image')
    expect(detectPreviewKind('clip.mp4')).toBe('video')
    expect(detectPreviewKind('song.flac')).toBe('audio')
    expect(detectPreviewKind('report.pdf')).toBe('pdf')
    expect(detectPreviewKind('archive.zip')).toBe('zip')
    expect(detectPreviewKind('main.go')).toBe('text')
    expect(detectPreviewKind('unknown.bin')).toBe('unsupported')
  })

  it('能計算正確的 SHA-256 雜湊值', async () => {
    const encoded = new TextEncoder().encode('hello')
    const hash = await sha256Hex(encoded.buffer)
    expect(hash).toBe('2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824')
  })
})
