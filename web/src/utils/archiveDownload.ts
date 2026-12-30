import { apiRequest } from '@/api/client'

export interface ArchiveDownloadTicket {
  url: string
  status_url?: string
  archive_id: string
  file_name: string
  file_count: number
  entry_count: number
  total_bytes: number
  expires_in: number
}

/**
 * 向 Panel 申請多檔／資料夾即時串流 ZIP 封存下載憑證。
 */
export async function requestArchiveDownloadTicket(
  fileIds: string[],
  archiveName?: string,
): Promise<ArchiveDownloadTicket> {
  return apiRequest<ArchiveDownloadTicket>('/api/v1/files/download-archive-ticket', {
    method: 'POST',
    body: JSON.stringify({
      file_ids: fileIds,
      archive_name: archiveName || undefined,
    }),
  })
}

/**
 * 以隱藏 <a> 標籤觸發瀏覽器原生下載，避免 window.open 遭彈出視窗封鎖或殘留空白分頁。
 */
export function triggerBrowserDownload(downloadUrl: string, fileName?: string): void {
  const link = document.createElement('a')
  link.href = downloadUrl
  if (fileName) {
    link.download = fileName
  }
  link.rel = 'noopener noreferrer'
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
}

/**
 * 將指定的檔案與／或資料夾 IDs 打包為 ZIP 並立即啟動瀏覽器串流下載。
 */
export async function downloadItemsAsZip(
  fileIds: string[],
  archiveName?: string,
): Promise<ArchiveDownloadTicket> {
  const ticket = await requestArchiveDownloadTicket(fileIds, archiveName)
  triggerBrowserDownload(ticket.url, ticket.file_name)
  return ticket
}
