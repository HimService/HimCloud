// Wails v2 Go 綁定與事件系統的型別安全封裝層，確保前端零硬編碼呼叫且易於單元測試。

export interface AppSettings {
  theme: 'system' | 'light' | 'dark'
  download_dir: string
  launch_at_startup: boolean
  start_minimized: boolean
  close_to_tray: boolean
  notify_on_sync: boolean
  notify_on_transfer: boolean
  max_concurrent_uploads: number
  max_concurrent_downloads: number
  upload_limit_kbps: number
  download_limit_kbps: number
  log_level: 'info' | 'debug' | 'warn' | 'error'
}

export interface AccountRecord {
  id: string
  label: string
  server_url: string
  username: string
  email: string
  role: string
  key_prefix: string
  is_active: boolean
  created_at: string
  updated_at: string
}

export interface ServerStatus {
  initialized: boolean
  app_name: string
  mode: string
  version: string
}

export interface LoginResult {
  requires_2fa: boolean
  challenge_token?: string
  username?: string
  key_prefix?: string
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

export interface SyncPairRecord {
  id: string
  account_id: string
  drive_id: string
  drive_name: string
  local_dir: string
  conflict_policy: 'keep-both' | 'local-wins' | 'remote-wins'
  watch_mode: boolean
  enabled: boolean
  status: 'idle' | 'syncing' | 'paused' | 'error' | 'conflict'
  last_error: string
  last_uploaded: number
  last_downloaded: number
  last_conflicts: number
  last_sync_at?: string
}

export interface SyncActivityRecord {
  id: string
  pair_id: string
  pair_name: string
  level: 'info' | 'warning' | 'error'
  message: string
  uploaded: number
  downloaded: number
  conflicts: number
  created_at: string
}

export interface TransferRecord {
  id: string
  account_id: string
  direction: 'upload' | 'download'
  drive_id: string
  parent_id: string
  file_id: string
  file_name: string
  local_path: string
  total_bytes: number
  done_bytes: number
  speed_bps: number
  status: 'queued' | 'running' | 'paused' | 'completed' | 'failed' | 'cancelled'
  instant_hit: boolean
  error_message: string
  created_at: string
  updated_at: string
}

export interface ZipEntry {
  name: string
  is_dir: boolean
  uncompressed_size: number
  compressed_size: number
  modified_at: string
}

export interface PreviewPayload {
  kind: 'image' | 'video' | 'audio' | 'pdf' | 'text' | 'zip' | 'unsupported'
  file: FileItem
  url?: string
  text?: string
  editable: boolean
  truncated?: boolean
  zip_entries?: ZipEntry[]
}

export interface WebDAVDiagnostics {
  webclient_running: boolean
  basic_auth_level: number
  supports_http: boolean
  summary: string
}

export interface BootstrapState {
  app_version: string
  settings: AppSettings
  accounts: AccountRecord[]
  active_account?: AccountRecord
  sync_pairs: SyncPairRecord[]
  sync_paused: boolean
  transfers: TransferRecord[]
  activities: SyncActivityRecord[]
}

declare global {
  interface Window {
    go?: {
      app?: {
        DesktopApp?: Record<string, (...args: any[]) => Promise<any>>
      }
    }
    runtime?: {
      EventsOn: (eventName: string, callback: (...data: any[]) => void) => () => void
      EventsOff: (...eventNames: string[]) => void
    }
  }
}

function invoke<T>(method: string, ...args: any[]): Promise<T> {
  const fn = window.go?.app?.DesktopApp?.[method]
  if (!fn) {
    return Promise.reject(new Error(`桌面後端方法尚未就緒：${method}`))
  }
  return fn(...args)
}

export const desktopAPI = {
  // 初始化與設定
  getBootstrapState: () => invoke<BootstrapState>('GetBootstrapState'),
  saveSettings: (settings: AppSettings) => invoke<AppSettings>('SaveSettings', settings),
  exportDiagnostics: () => invoke<string>('ExportDiagnostics'),

  // 視窗控制
  windowMinimize: () => invoke<void>('WindowMinimize'),
  windowToggleMaximize: () => invoke<void>('WindowToggleMaximize'),
  windowCloseOrHide: () => invoke<void>('WindowCloseOrHide'),
  quitApp: () => invoke<void>('QuitApp'),

  // 原生檔案對話框與檔案總管
  selectFolder: (title: string) => invoke<string>('SelectFolder', title),
  selectFiles: (title: string) => invoke<string[]>('SelectFiles', title),
  openInFileManager: (path: string) => invoke<void>('OpenInFileManager', path),
  openWithDefaultApp: (path: string) => invoke<void>('OpenWithDefaultApp', path),

  // 多伺服器與帳號管理
  checkServer: (rawURL: string) => invoke<ServerStatus>('CheckServer', rawURL),
  loginWithPassword: (rawURL: string, identifier: string, password: string, label: string) =>
    invoke<LoginResult>('LoginWithPassword', rawURL, identifier, password, label),
  complete2FA: (rawURL: string, challengeToken: string, totpCode: string, label: string) =>
    invoke<AccountRecord>('Complete2FA', rawURL, challengeToken, totpCode, label),
  connectWithAPIKey: (rawURL: string, apiKey: string, label: string) =>
    invoke<AccountRecord>('ConnectWithAPIKey', rawURL, apiKey, label),
  listAccounts: () => invoke<AccountRecord[]>('ListAccounts'),
  switchAccount: (accountID: string) => invoke<void>('SwitchAccount', accountID),
  removeAccount: (accountID: string) => invoke<void>('RemoveAccount', accountID),

  // 雲端硬碟與檔案總管
  listDrives: () => invoke<DriveInfo[]>('ListDrives'),
  listFiles: (driveID: string, parentID: string) => invoke<FileItem[]>('ListFiles', driveID, parentID),
  listSpecialFiles: (kind: string) => invoke<FileItem[]>('ListSpecialFiles', kind),
  searchFiles: (query: string) => invoke<FileItem[]>('SearchFiles', query),
  createFolder: (driveID: string, parentID: string, name: string) =>
    invoke<FileItem>('CreateFolder', driveID, parentID, name),
  renameFile: (fileID: string, newName: string) => invoke<void>('RenameFile', fileID, newName),
  toggleStar: (fileID: string, starred: boolean) => invoke<void>('ToggleStar', fileID, starred),
  deleteFile: (fileID: string, permanent: boolean) => invoke<void>('DeleteFile', fileID, permanent),
  restoreFile: (fileID: string) => invoke<void>('RestoreFile', fileID),
  getFilePreview: (item: FileItem) => invoke<PreviewPayload>('GetFilePreview', item),
  saveTextFileContent: (fileID: string, content: string) =>
    invoke<FileItem>('SaveTextFileContent', fileID, content),

  // 雙向同步中心
  listSyncPairs: () => invoke<SyncPairRecord[]>('ListSyncPairs'),
  addSyncPair: (
    driveID: string,
    driveName: string,
    localDir: string,
    conflictPolicy: string,
    watchMode: boolean,
  ) => invoke<SyncPairRecord>('AddSyncPair', driveID, driveName, localDir, conflictPolicy, watchMode),
  updateSyncPair: (pair: SyncPairRecord) => invoke<void>('UpdateSyncPair', pair),
  removeSyncPair: (pairID: string) => invoke<void>('RemoveSyncPair', pairID),
  syncPairNow: (pairID: string) => invoke<void>('SyncPairNow', pairID),
  syncAllNow: () => invoke<void>('SyncAllNow'),
  togglePauseAllSync: () => invoke<boolean>('TogglePauseAllSync'),
  getIgnoreRules: (localDir: string) => invoke<string>('GetIgnoreRules', localDir),
  saveIgnoreRules: (localDir: string, content: string) => invoke<void>('SaveIgnoreRules', localDir, content),
  listSyncActivities: () => invoke<SyncActivityRecord[]>('ListSyncActivities'),

  // 原生傳輸佇列
  listTransfers: () => invoke<TransferRecord[]>('ListTransfers'),
  enqueueUploadFiles: (driveID: string, parentID: string, localPaths: string[]) =>
    invoke<number>('EnqueueUploadFiles', driveID, parentID, localPaths),
  enqueueUploadFolder: (driveID: string, parentID: string, folderPath: string) =>
    invoke<number>('EnqueueUploadFolder', driveID, parentID, folderPath),
  enqueueDownloadFile: (driveID: string, fileID: string, fileName: string, totalBytes: number) =>
    invoke<TransferRecord>('EnqueueDownloadFile', driveID, fileID, fileName, totalBytes),
  cancelTransfer: (transferID: string) => invoke<void>('CancelTransfer', transferID),
  clearFinishedTransfers: () => invoke<void>('ClearFinishedTransfers'),

  // WebDAV 本機磁碟掛載
  mountDriveWebDAV: (driveID: string, driveLetter: string) =>
    invoke<void>('MountDriveWebDAV', driveID, driveLetter),
  unmountDriveWebDAV: (driveLetter: string) => invoke<void>('UnmountDriveWebDAV', driveLetter),
  listMountedDrives: () => invoke<string[]>('ListMountedDrives'),
  diagnoseWebDAV: () => invoke<WebDAVDiagnostics>('DiagnoseWebDAV'),
  enableHTTPWebDAV: () => invoke<void>('EnableHTTPWebDAV'),

  // 即時事件訂閱
  onEvent<T>(name: string, handler: (payload: T) => void): () => void {
    if (!window.runtime?.EventsOn) {
      return () => {}
    }
    return window.runtime.EventsOn(name, handler)
  },
}

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val.toFixed(val >= 100 || idx === 0 ? 0 : 1)} ${units[idx]}`
}
