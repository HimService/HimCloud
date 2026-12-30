/**
 * MyCloud 行動端核心領域模型（與 Panel REST API v1 契約對齊）
 */

export interface ServerStatus {
  initialized: boolean
  app_name: string
  mode: string
  version: string
}

export interface UserInfo {
  id: string
  username: string
  email: string
  role: string
  storage_limit_gb: number
  storage_used_bytes: number
}

export interface DriveInfo {
  id: string
  owner_user_id: string
  owner_username?: string
  node_id: string
  node_name?: string
  name: string
  is_shared: boolean
  access_role?: string
  quota_bytes: number
  used_bytes: number
  reserved_bytes: number
}

export interface FileItem {
  id: string
  drive_id: string
  parent_id: string
  name: string
  path?: string
  is_dir: boolean
  mime_type: string
  size_bytes: number
  sha256?: string
  version_count: number
  is_starred: boolean
  is_trashed: boolean
  updated_at: string
}

export interface ShareRecord {
  id: string
  token: string
  file_id: string
  file_name?: string
  has_password?: boolean
  expires_at?: string | null
  max_downloads?: number
  download_count?: number
  created_at: string
}

export interface ServerProfile {
  id: string
  name: string
  baseUrl: string
  apiKey: string
  username: string
  email: string
  role: string
  version?: string
  addedAt: string
}

export type LoginOutcome =
  | {
      requires2FA: true
      challengeToken: string
      username: string
    }
  | {
      requires2FA: false
      user: UserInfo
      apiKey: string
      keyPrefix: string
    }

export type PreviewKind = 'image' | 'video' | 'audio' | 'pdf' | 'text' | 'zip' | 'unsupported'

export interface ZipEntry {
  name: string
  is_dir: boolean
  uncompressed_size: number
  compressed_size: number
  modified_at: string
}

export interface PreviewPayload {
  kind: PreviewKind
  file: FileItem
  url?: string
  text?: string
  editable: boolean
  truncated?: boolean
  zipEntries?: ZipEntry[]
}

export type TransferStatus = 'queued' | 'hashing' | 'uploading' | 'verifying' | 'done' | 'error' | 'canceled'

export interface TransferTask {
  id: string
  fileName: string
  driveId: string
  parentId: string
  totalBytes: number
  uploadedBytes: number
  status: TransferStatus
  instantHit?: boolean
  errorMessage?: string
  createdAt: string
  finishedAt?: string
}

export interface BackupLedgerEntry {
  fingerprint: string
  sha256: string
  fileName: string
  sizeBytes: number
  driveId: string
  remoteFileId: string
  backedUpAt: string
}

export interface MobileSettings {
  theme: 'system' | 'light' | 'dark'
  photoBackupWifiOnly: boolean
  photoBackupDriveId: string
  photoBackupFolderName: string
  chunkSizeBytes: number
}

export interface NetworkSnapshot {
  connected: boolean
  connectionType: 'wifi' | 'cellular' | 'none' | 'unknown'
}

export interface FileVersion {
  id: string
  file_id: string
  version_number: number
  size_bytes: number
  sha256?: string
  created_by?: string
  created_at: string
}

export interface RemoteDownloadTask {
  id: string
  drive_id: string
  parent_id?: string
  url: string
  file_name: string
  status: string
  downloaded_bytes: number
  total_bytes: number
  error_message?: string
  created_at: string
  updated_at?: string
}

export interface AnnouncementItem {
  id: string
  title: string
  body: string
  kind: 'notice' | 'maintenance' | 'emergency' | 'release' | string
  revision: number
  dismissible?: boolean
}

export interface ActivityLogItem {
  id: string
  action: string
  target_type?: string
  target_id?: string
  ip_address?: string
  detail?: string
  created_at: string
}

export interface MonthlyUsage {
  upload_bytes: number
  download_bytes: number
  total_bytes: number
  limit_bytes?: number
}

