import { defineStore } from 'pinia'
import {
  desktopAPI,
  type AccountRecord,
  type AppSettings,
  type DriveInfo,
  type FileItem,
  type SyncActivityRecord,
  type SyncPairRecord,
  type TransferRecord,
} from '../api/bridge'

export type NavSection = 'drives' | 'recent' | 'starred' | 'trash' | 'search' | 'sync' | 'transfers' | 'mount' | 'settings'

export const useDesktopStore = defineStore('desktop', {
  state: () => ({
    initialized: false,
    appVersion: '2.0.0',
    section: 'drives' as NavSection,
    settings: {
      theme: 'system',
      download_dir: '',
      launch_at_startup: false,
      start_minimized: false,
      close_to_tray: true,
      notify_on_sync: true,
      notify_on_transfer: true,
      max_concurrent_uploads: 3,
      max_concurrent_downloads: 3,
      upload_limit_kbps: 0,
      download_limit_kbps: 0,
      log_level: 'info',
    } as AppSettings,
    accounts: [] as AccountRecord[],
    activeAccount: null as AccountRecord | null,
    drives: [] as DriveInfo[],
    selectedDriveId: '',
    breadcrumbs: [] as { id: string; name: string }[],
    files: [] as FileItem[],
    filesLoading: false,
    filesError: '',
    searchQuery: '',
    syncPairs: [] as SyncPairRecord[],
    syncPaused: false,
    activities: [] as SyncActivityRecord[],
    transfers: [] as TransferRecord[],
    mountedDrives: [] as string[],
    showAddAccountModal: false,
    toastMessage: '',
    toastKind: 'info' as 'info' | 'success' | 'error',
  }),

  getters: {
    activeDrive(state): DriveInfo | undefined {
      return state.drives.find((d) => d.id === state.selectedDriveId) ?? state.drives[0]
    },
    currentParentId(state): string {
      return state.breadcrumbs.length > 0 ? state.breadcrumbs[state.breadcrumbs.length - 1].id : ''
    },
    activeTransferCount(state): number {
      return state.transfers.filter((t) => t.status === 'running' || t.status === 'queued').length
    },
    syncSummaryStatus(state): 'paused' | 'syncing' | 'error' | 'conflict' | 'idle' {
      if (state.syncPaused) return 'paused'
      if (state.syncPairs.some((p) => p.status === 'syncing')) return 'syncing'
      if (state.syncPairs.some((p) => p.status === 'error')) return 'error'
      if (state.syncPairs.some((p) => p.status === 'conflict')) return 'conflict'
      return 'idle'
    },
  },

  actions: {
    notify(message: string, kind: 'info' | 'success' | 'error' = 'info') {
      this.toastMessage = message
      this.toastKind = kind
      setTimeout(() => {
        if (this.toastMessage === message) {
          this.toastMessage = ''
        }
      }, 3600)
    },

    applyTheme(theme: AppSettings['theme']) {
      const root = document.documentElement
      const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches
      const isDark = theme === 'dark' || (theme === 'system' && prefersDark)
      root.classList.toggle('dark', isDark)
    },

    async bootstrap() {
      const state = await desktopAPI.getBootstrapState()
      this.appVersion = state.app_version
      this.settings = state.settings
      this.accounts = state.accounts ?? []
      this.activeAccount = state.active_account ?? null
      this.syncPairs = state.sync_pairs ?? []
      this.syncPaused = state.sync_paused
      this.transfers = state.transfers ?? []
      this.activities = state.activities ?? []
      this.applyTheme(this.settings.theme)
      this.initialized = true

      // 訂閱 Go 後端即時推送事件
      desktopAPI.onEvent<SyncPairRecord[]>('sync:pairs', (pairs) => {
        this.syncPairs = pairs ?? []
      })
      desktopAPI.onEvent<SyncActivityRecord>('sync:activity', (act) => {
        this.activities = [act, ...this.activities].slice(0, 60)
      })
      desktopAPI.onEvent<boolean>('sync:paused', (paused) => {
        this.syncPaused = paused
      })
      desktopAPI.onEvent<TransferRecord>('transfer:update', (rec) => {
        const idx = this.transfers.findIndex((t) => t.id === rec.id)
        if (idx >= 0) {
          this.transfers[idx] = rec
        } else {
          this.transfers.unshift(rec)
        }
      })
      desktopAPI.onEvent<TransferRecord[]>('transfer:list', (list) => {
        this.transfers = list ?? []
      })

      if (this.activeAccount) {
        await this.refreshDrives()
        await this.refreshMountedDrives()
      }
    },

    async refreshAccounts() {
      this.accounts = (await desktopAPI.listAccounts()) ?? []
      this.activeAccount = this.accounts.find((a) => a.is_active) ?? this.accounts[0] ?? null
      if (this.activeAccount) {
        await this.refreshDrives()
      } else {
        this.drives = []
        this.files = []
      }
    },

    async switchAccount(accountID: string) {
      await desktopAPI.switchAccount(accountID)
      await this.refreshAccounts()
      this.breadcrumbs = []
      this.notify('已切換伺服器帳號', 'success')
    },

    async refreshDrives() {
      try {
        this.drives = (await desktopAPI.listDrives()) ?? []
        if (this.drives.length > 0 && !this.drives.some((d) => d.id === this.selectedDriveId)) {
          this.selectedDriveId = this.drives[0].id
        }
        if (this.section === 'drives' && this.selectedDriveId) {
          await this.loadCurrentFiles()
        }
      } catch (err: any) {
        this.filesError = err?.message || String(err)
      }
    },

    async selectDrive(driveId: string) {
      this.section = 'drives'
      this.selectedDriveId = driveId
      this.breadcrumbs = []
      await this.loadCurrentFiles()
    },

    async openSection(section: NavSection) {
      this.section = section
      if (section === 'drives' || section === 'recent' || section === 'starred' || section === 'trash') {
        await this.loadCurrentFiles()
      } else if (section === 'mount') {
        await this.refreshMountedDrives()
      } else if (section === 'sync') {
        this.syncPairs = (await desktopAPI.listSyncPairs()) ?? []
        this.activities = (await desktopAPI.listSyncActivities()) ?? []
      } else if (section === 'transfers') {
        this.transfers = (await desktopAPI.listTransfers()) ?? []
      }
    },

    async runGlobalSearch(q: string) {
      this.searchQuery = q.trim()
      if (!this.searchQuery) return
      this.section = 'search'
      await this.loadCurrentFiles()
    },

    async enterFolder(folder: FileItem) {
      if (!folder.is_dir) return
      if (this.section !== 'drives') {
        this.section = 'drives'
        this.selectedDriveId = folder.drive_id
        this.breadcrumbs = [{ id: folder.id, name: folder.name }]
      } else {
        this.breadcrumbs.push({ id: folder.id, name: folder.name })
      }
      await this.loadCurrentFiles()
    },

    async navigateBreadcrumb(index: number) {
      if (index < 0) {
        this.breadcrumbs = []
      } else {
        this.breadcrumbs = this.breadcrumbs.slice(0, index + 1)
      }
      await this.loadCurrentFiles()
    },

    async loadCurrentFiles() {
      if (!this.activeAccount) return
      this.filesLoading = true
      this.filesError = ''
      try {
        if (this.section === 'drives') {
          if (!this.selectedDriveId) {
            this.files = []
            return
          }
          this.files = (await desktopAPI.listFiles(this.selectedDriveId, this.currentParentId)) ?? []
        } else if (this.section === 'recent' || this.section === 'starred' || this.section === 'trash') {
          this.files = (await desktopAPI.listSpecialFiles(this.section)) ?? []
        } else if (this.section === 'search') {
          this.files = (await desktopAPI.searchFiles(this.searchQuery)) ?? []
        }
      } catch (err: any) {
        this.filesError = err?.message || String(err)
      } finally {
        this.filesLoading = false
      }
    },

    async refreshMountedDrives() {
      try {
        this.mountedDrives = (await desktopAPI.listMountedDrives()) ?? []
      } catch {
        this.mountedDrives = []
      }
    },
  },
})
