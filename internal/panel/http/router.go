package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/node/preview"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/eventbus"
	"github.com/mycloud/mycloud/internal/panel/events"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/integrity"
	"github.com/mycloud/mycloud/internal/panel/interop"
	"github.com/mycloud/mycloud/internal/panel/mailer"
	"github.com/mycloud/mycloud/internal/panel/metrics"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	"github.com/mycloud/mycloud/internal/panel/notifier"
	"github.com/mycloud/mycloud/internal/panel/plugins"
	"github.com/mycloud/mycloud/internal/panel/redeem"
	"github.com/mycloud/mycloud/internal/panel/remotedl"
	"github.com/mycloud/mycloud/internal/panel/updater"
	"github.com/mycloud/mycloud/internal/panel/wopi"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/internal/shared/security"
	"github.com/mycloud/mycloud/internal/shared/version"
)

// PanelVersion 統一引用全域版本號，避免 Panel 與 README / Node 版本不一致。
var PanelVersion = version.Version

// Server 封裝 Panel 所有 HTTP 端點與選配的內建 Node 路由（All-in-One 模式）。
type Server struct {
	placementMu    sync.Mutex
	cfg            *config.Config
	store          domain.Store
	extStore       domain.ExtendedStore
	fullStore      domain.FullStore
	authSvc        *auth.Service
	nodeMgr        *nodes.Manager
	broker         *events.Broker
	signer         *security.TokenSigner
	autoSvc        *automation.Service
	featMgr        *features.Manager
	mailSender     mailer.Sender
	remoteDL       *remotedl.Service
	metricsCol     *metrics.Collector
	notifierSvc    *notifier.Service
	integritySvc   *integrity.Service
	redeemSvc      *redeem.Service
	oidcMgr        *auth.OIDCManager
	passkeyCh      *auth.PasskeyChallengeStore
	eventBus       *eventbus.Bus
	pluginMgr      *plugins.Manager
	updaterSvc     *updater.Service
	turnstile      security.TurnstileVerifier
	appAPILimiter  *appAPIRateLimiter
	localNodeSvc   *nodesvc.Service
	nodeRouter     chi.Router // 僅 All-in-One 模式不為 nil
	onFactoryReset func()
	logger         *slog.Logger
}

// SetFactoryResetHandler 註冊線上回復原廠回呼（關閉資料庫並徹底清除所有資料檔）。
func (s *Server) SetFactoryResetHandler(fn func()) {
	s.onFactoryReset = fn
}

// SetRestartHandler 註冊系統更新／回滾完成後的平滑重啟回呼。
func (s *Server) SetRestartHandler(fn func()) {
	if s.updaterSvc != nil {
		s.updaterSvc.SetRestartHandler(fn)
	}
}

// NewServer 建立 Panel HTTP 伺服器。
func NewServer(
	cfg *config.Config,
	store domain.FullStore,
	authSvc *auth.Service,
	nodeMgr *nodes.Manager,
	broker *events.Broker,
	signer *security.TokenSigner,
	autoSvc *automation.Service,
	localNodeSvc *nodesvc.Service,
	nodeRouter chi.Router,
	logger *slog.Logger,
) *Server {
	s := &Server{
		cfg:          cfg,
		store:        store,
		extStore:     store,
		fullStore:    store,
		authSvc:      authSvc,
		nodeMgr:      nodeMgr,
		broker:       broker,
		signer:       signer,
		autoSvc:      autoSvc,
		featMgr:      features.NewManager(store),
		mailSender:   mailer.NewSMTPSender(),
		turnstile:     security.NewTurnstileVerifier("", nil),
		appAPILimiter: newAppAPIRateLimiter(),
		localNodeSvc:  localNodeSvc,
		nodeRouter:   nodeRouter,
		logger:       logger,
	}
	s.metricsCol = metrics.NewCollector(store, s.featMgr)
	s.remoteDL = remotedl.NewService(store, s.featMgr, nodeMgr, signer, s.resolveNodeBaseURL, logger)
	s.notifierSvc = notifier.NewService(store, s.featMgr, s.mailSender, logger)
	s.integritySvc = integrity.NewService(store, s.featMgr, nodeMgr, s.notifierSvc, logger)
	s.redeemSvc = redeem.NewService(store, s.featMgr)
	s.oidcMgr = auth.NewOIDCManager()
	s.passkeyCh = auth.NewPasskeyChallengeStore(5 * time.Minute)
	s.eventBus = eventbus.New(logger)
	s.pluginMgr = plugins.NewManager(cfg.Plugins, store, s.eventBus, logger)
	s.updaterSvc = updater.NewService(store, cfg, logger)
	s.pluginMgr.SetHostServices(plugins.HostServices{
		IssueFileDownloadURL: s.issuePluginFileDownloadURL,
		SendNotification: func(ctx context.Context, req pluginrpc.HostNotifyParams) error {
			if s.notifierSvc == nil {
				return errors.New("通知服務未初始化")
			}
			evType := strings.TrimSpace(req.Type)
			if evType == "" {
				evType = "plugin"
			}
			return s.notifierSvc.Notify(ctx, notifier.Event{
				Type:     evType,
				Title:    req.Title,
				Message:  req.Message,
				UserID:   req.UserID,
				Email:    req.Email,
				Metadata: req.Metadata,
			})
		},
	})
	s.syncLocalNodeMediaSettings(context.Background())
	s.syncCloudflareProxySettings(context.Background())
	return s
}

// StartPlugins 啟動 Panel 插件子系統（掃描目錄並僅啟動管理員已核准之插件）。
func (s *Server) StartPlugins(ctx context.Context) error {
	if s.pluginMgr == nil {
		return nil
	}
	return s.pluginMgr.Start(ctx)
}

// RunRedeemExpiryWorker 定期檢查並自動收回已到期的限時空間加成與限時方案升級。
func (s *Server) RunRedeemExpiryWorker(ctx context.Context) {
	if s.redeemSvc == nil {
		return
	}
	if n, err := s.redeemSvc.RevertExpiredBenefits(ctx, time.Now().UTC()); err == nil && n > 0 && s.logger != nil {
		s.logger.Info("啟動時已自動收回過期兌換碼權益", "count", n)
	}
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n, err := s.redeemSvc.RevertExpiredBenefits(ctx, time.Now().UTC()); err != nil && s.logger != nil {
				s.logger.Warn("定期收回過期兌換碼權益失敗", "error", err)
			} else if n > 0 && s.logger != nil {
				s.logger.Info("已自動收回過期兌換碼權益", "count", n)
			}
		}
	}
}

// ClosePlugins 安全關閉所有執行中的插件子行程與領域事件匯流排。
func (s *Server) ClosePlugins() {
	if s.pluginMgr != nil {
		s.pluginMgr.Close()
	}
	if s.eventBus != nil {
		s.eventBus.Close()
	}
}

// PluginManager 回傳目前 Panel 掛載的插件管理器（供整合測試或上層組裝使用）。
func (s *Server) PluginManager() *plugins.Manager {
	return s.pluginMgr
}

// syncLocalNodeMediaSettings 將 Panel 媒體設定（如 FFmpeg 影片縮圖外掛）同步至本機內建節點。
func (s *Server) syncLocalNodeMediaSettings(ctx context.Context) {
	if s.localNodeSvc == nil || s.featMgr == nil {
		return
	}
	media := s.featMgr.Get(ctx).Media
	s.localNodeSvc.SetFFmpegPlugin(preview.FFmpegPlugin{
		Enabled:    media.FFmpegEnabled,
		BinaryPath: media.FFmpegPath,
	})
}

// Router 組合統一的 Chi 路由器。
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.securityHeadersMiddleware)
	r.Use(s.requestLogMiddleware)

	// 基礎健康檢查與 Prometheus 監控端點（/metrics 由管理員後台開關與可選 Token 保護）
	r.Get("/health", s.handleHealth)
	r.Handle("/metrics", s.metricsCol)

	// 外部 Node 主動回連的 WSS 控制通道
	r.Get("/ws/node/v1", s.nodeMgr.HandleWS)

	// All-in-One 模式：共用同一 HTTP Server 掛載內建 Node 路由
	if s.nodeRouter != nil {
		r.Mount("/node/api/v1", s.nodeRouter)
	}

	// WebDAV 與 S3 相容介面（供檔案總管掛載與 Pterodactyl 備份整合）
	for _, m := range []string{"PROPFIND", "MKCOL", "MOVE", "COPY", "LOCK", "UNLOCK"} {
		chi.RegisterMethod(m)
	}
	webdavHandler := interop.NewWebDAVHandler(s.fullStore, s.signer, s.resolveNodeBaseURL)
	webdavHandler.SetNodeResolver(s.nodeMgr)
	webdavHandler.SetFeatureManager(s.featMgr)
	r.Handle("/webdav/{driveId}", webdavHandler)
	r.Handle("/webdav/{driveId}/*", webdavHandler)

	s3Handler := interop.NewS3Handler(s.fullStore, s.signer, s.nodeMgr, s.resolveNodeBaseURL)
	s3Handler.SetFeatureManager(s.featMgr)
	r.Handle("/s3/{bucket}", s3Handler)
	r.Handle("/s3/{bucket}/*", s3Handler)

	// WOPI Office 線上協作端點（受管理後台 wopi_enabled 開關控管）
	wopiHandler := wopi.NewHandler(s.fullStore, s.featMgr, s.cfg.Security.SigningSecret)
	s.bindOffice(r, wopiHandler)

	// 對外開發者 Application API（/api/application/v1/*，受後台開關與 mca_ 金鑰保護）
	s.mountApplicationAPI(r)

	// 插件壓縮包上傳端點（獨立 50 MiB 上限，避免放寬一般 REST API 的 6 MiB 防 DoS 限制）
	r.Group(func(plugInstall chi.Router) {
		plugInstall.Use(s.maxBodySizeMiddleware(pluginInstallMaxUploadBytes + (2 << 20)))
		plugInstall.Use(s.authSvc.RequireAuth)
		plugInstall.Use(s.authSvc.RequireSessionOnly)
		plugInstall.Use(s.authSvc.RequireAdmin)
		plugInstall.Post("/api/v1/admin/plugins/install", s.handleAdminInstallPlugin)
	})

	// Panel REST API v1（統一限制請求體上限為 6 MiB，涵蓋 4 MiB 品牌圖片與 5 MiB 線上編輯並阻擋超大 Body DoS）
	r.Route("/api/v1", func(api chi.Router) {
		api.Use(s.maxBodySizeMiddleware(6 << 20))
		// 初始化安裝精靈與健康檢查（公開）
		api.Get("/health", s.handleHealth)
		api.Get("/branding", s.getBranding)
		api.Get("/setup/status", s.handleSetupStatus)
		api.Post("/setup/initialize", s.handleSetupInitialize)

		// 認證與公開功能開關（公開）
		api.Get("/public/features", s.handlePublicFeatures)
		api.Post("/auth/login", s.handleLogin)
		api.Post("/auth/login/2fa", s.handleLogin2FA)
		api.Post("/auth/register", s.handleRegister)
		api.Post("/auth/forgot-password", s.handleForgotPassword)
		api.Post("/auth/reset-password", s.handleResetPassword)
		api.Get("/auth/oidc/login", s.handleOIDCLogin)
		api.Get("/auth/oidc/callback", s.handleOIDCCallback)
		api.Post("/auth/passkey/challenge", s.handlePasskeyChallenge)

		// 公開分享與檔案收集（無須登入）
		api.Get("/public/shares/{token}", s.handlePublicShareInfo)
		api.Post("/public/shares/{token}/unlock", s.handlePublicShareUnlock)
		api.Post("/public/shares/{token}/ticket", s.handlePublicShareTicket)
		api.Get("/public/requests/{token}", s.handlePublicRequestInfo)
		api.Post("/public/requests/{token}/uploads", s.handlePublicRequestCreateUpload)
		api.HandleFunc("/plugins/{id}/webhook/{hook}", s.handlePluginWebhook)

		// 需登入的端點（Session Cookie + 寫入型 CSRF 防護）
		api.Group(func(authed chi.Router) {
			authed.Use(s.authSvc.RequireAuth)

			authed.Post("/auth/logout", s.handleLogout)
			authed.Group(func(sessOnly chi.Router) {
				sessOnly.Use(s.authSvc.RequireSessionOnly)
				sessOnly.Post("/files/{id}/office", wopiHandler.Launch)
				sessOnly.Get("/auth/totp/status", s.handleTOTPStatus)
				sessOnly.Post("/auth/totp/setup", s.handleTOTPSetup)
				sessOnly.Post("/auth/totp/enable", s.handleTOTPEnable)
				sessOnly.Post("/auth/totp/disable", s.handleTOTPDisable)
				sessOnly.Post("/auth/totp/recovery-codes/regenerate", s.handleRegenerateTOTPRecoveryCodes)
				sessOnly.Put("/me/account", s.updateAccount)
				sessOnly.Get("/me/devices", s.devices)
				sessOnly.Delete("/me/devices/{id}", s.devices)
				sessOnly.Get("/api-keys", s.handleListAPIKeys)
				sessOnly.Post("/api-keys", s.handleCreateAPIKey)
				sessOnly.Delete("/api-keys/{id}", s.handleDeleteAPIKey)
				sessOnly.Get("/auth/passkey/credentials", s.handleListPasskeys)
				sessOnly.Post("/auth/passkey/register", s.handleRegisterPasskey)
				sessOnly.Delete("/auth/passkey/credentials/{id}", s.handleDeletePasskey)
			})

			authed.Get("/me/catalog", s.catalog)
			authed.Get("/remote-downloads", s.handleListRemoteDownloads)
			authed.Post("/remote-downloads", s.handleCreateRemoteDownload)
			authed.Post("/remote-downloads/batch", s.handleBatchRemoteDownloads)
			authed.Delete("/remote-downloads/{id}", s.handleDeleteRemoteDownload)
			authed.Get("/me/preferences", s.preferences)
			authed.Put("/me/preferences", s.preferences)
			authed.Get("/announcements", s.visibleAnnouncements)
			authed.Post("/announcements/{id}/dismiss", s.dismissAnnouncement)
			authed.With(s.authSvc.RequireSessionOnly).Get("/me/history", s.personalHistory)
			authed.With(s.authSvc.RequireSessionOnly).Post("/me/history", s.personalHistory)
			authed.Get("/me", s.handleMe)
			authed.Post("/redeem", s.handleUserRedeemCode)
			authed.Get("/me/redeem-summary", s.handleUserRedeemSummary)
			authed.Get("/me/activity-logs", s.handleMyActivityLogs)
			authed.Get("/drives", s.handleListDrives)
			authed.Get("/drives/shared", s.handleListSharedDrives)
			authed.Patch("/drives/{id}", s.handleUpdateDrive)
			authed.Get("/drives/{id}/files", s.handleListDriveFiles)
			authed.Post("/drives/{id}/files/check-conflicts", s.handleCheckFileConflicts)
			authed.Get("/drives/{id}/members", s.handleListDriveMembers)
			authed.Post("/drives/{id}/members", s.handleAddDriveMember)
			authed.Delete("/drives/{id}/members/{userId}", s.handleRemoveDriveMember)

			// V0.3 檔案與資料夾管理
			authed.Post("/folders", s.handleCreateFolder)
			authed.Post("/files/text", s.handleCreateTextFile)
			authed.Get("/files/recent", s.handleListSpecialFiles("recent"))
			authed.Get("/files/starred", s.handleListSpecialFiles("starred"))
			authed.Post("/files/batch-trash", s.batchTrash)
			authed.Get("/files/trash", s.handleListSpecialFiles("trash"))
			authed.Get("/files/search", s.handleListSpecialFiles("search"))
			authed.Get("/files/fts", s.handleFTSSearch)
			authed.Get("/tags", s.handleListMyTags)
			authed.Get("/files/{id}/tags", s.handleListFileTags)
			authed.Post("/files/{id}/tags", s.handleAddFileTag)
			authed.Delete("/files/{id}/tags/{tag}", s.handleRemoveFileTag)
			authed.Patch("/files/{id}", s.handleUpdateFile)
			authed.Post("/files/{id}/copy", s.handleCopyFile)
			authed.Delete("/files/{id}", s.handleDeleteFile)
			authed.Post("/files/{id}/restore", s.handleRestoreFile)
			authed.Post("/files/{id}/download-ticket", s.handleDownloadTicket)
			authed.Post("/files/download-archive-ticket", s.handleDownloadArchiveTicket)
			authed.Post("/files/{id}/aux-tickets", s.handleFileAuxTickets)
			authed.Put("/files/{id}/content", s.handleEditTextFileContent)
			authed.Get("/files/{id}/versions", s.handleListFileVersions)
			authed.Post("/files/{id}/versions/{versionId}/restore", s.handleRestoreFileVersion)
			authed.Delete("/files/{id}/versions/{versionId}", s.handleDeleteFileVersion)

			// 流量統計（API Key 管理已納入 RequireSessionOnly 群組）
			authed.Get("/usage/monthly", s.handleMonthlyUsage)

			// V0.2 分片上傳授權與進度查詢
			authed.Post("/uploads", s.handleCreateUpload)
			authed.Get("/uploads", s.handleListUploads)
			authed.Get("/uploads/{id}", s.handleGetUpload)
			authed.Post("/uploads/{id}/refresh-token", s.handleRefreshUploadToken)
			authed.Delete("/uploads/{id}", s.handleCancelUpload)

			// V0.6 分享管理
			authed.Get("/shares", s.handleListMyShares)
			authed.Post("/shares", s.handleCreateShare)
			authed.Delete("/shares/{id}", s.handleRevokeShare)

			// Panel 插件 UI 擴充槽、預覽器靜態資源與自訂動作呼叫
			authed.Get("/plugins/ui-manifest", s.handlePluginsUIManifest)
			authed.Get("/plugins/{id}/assets/*", s.handlePluginAsset)
			authed.Post("/plugins/{id}/actions/{actionId}", s.handleInvokePluginAction)

			authed.Get("/events", func(w http.ResponseWriter, r *http.Request) {
				u := auth.UserFromContext(r.Context())
				if u == nil {
					writeError(w, http.StatusUnauthorized, "請先登入系統")
					return
				}
				s.broker.ServeUserHTTP(w, r, u.ID, u.Role == domain.RoleAdmin)
			})

			// 管理員專屬 API（嚴格禁止透過個人 API Key 存取）
			authed.Route("/admin", func(adm chi.Router) {
				adm.Use(s.authSvc.RequireSessionOnly)
				adm.Use(s.authSvc.RequireAdmin)

				adm.Put("/branding", s.saveBranding)
				adm.Get("/features", s.handleAdminGetFeatures)
				adm.Put("/features", s.handleAdminSaveFeatures)
				adm.Get("/diagnostics/cloudflare", s.handleAdminCloudflareDiagnostics)
				adm.Post("/diagnostics/cloudflare", s.handleAdminCloudflareDiagnostics)
				adm.Post("/smtp/test", s.handleAdminTestSMTP)
				adm.Get("/invites", s.handleAdminListInvites)
				adm.Post("/invites", s.handleAdminCreateInvite)
				adm.Delete("/invites/{id}", s.handleAdminRevokeInvite)
				adm.Get("/redeem-codes", s.handleAdminListRedeemCodes)
				adm.Post("/redeem-codes", s.handleAdminCreateRedeemCode)
				adm.Delete("/redeem-codes/{id}", s.handleAdminRevokeRedeemCode)
				adm.Get("/redeem-records", s.handleAdminListRedeemRecords)
				adm.Get("/integrity/runs", s.handleAdminListIntegrityRuns)
				adm.Post("/integrity/scrub", s.handleAdminRunScrub)
				adm.Post("/integrity/orphan-gc", s.handleAdminRunOrphanGC)
				adm.Post("/notifications/test", s.handleAdminTestNotification)
				adm.Post("/notifications/check-quota", s.handleAdminCheckQuotaAlerts)
				adm.Get("/dashboard", s.handleAdminDashboard)
				adm.Get("/protection", s.handleProtection)
				adm.Post("/protection", s.handleProtection)
				adm.Get("/nodes", s.handleAdminListNodes)
				adm.Post("/nodes", s.handleAdminCreateNode)
				adm.Get("/nodes/{id}", s.handleAdminGetNode)
				adm.Patch("/nodes/{id}", s.handleAdminUpdateNode)
				adm.Delete("/nodes/{id}", s.handleAdminDeleteNode)
				adm.Get("/nodes/{id}/metrics", s.handleAdminGetNodeMetrics)
				adm.Post("/nodes/{id}/maintenance", s.handleAdminToggleNodeMaintenance)
				adm.Post("/nodes/{id}/drain", s.handleAdminDrainNode)
				adm.Post("/nodes/{id}/rotate-token", s.handleAdminRotateNodeToken)
				adm.Post("/cloudflare/tunnel", s.handleAdminProvisionCloudflareTunnel)

				adm.Get("/users", s.handleAdminListUsers)
				adm.Post("/users", s.handleAdminCreateUser)
				adm.Patch("/users/{id}", s.handleAdminUpdateUser)
				adm.Get("/users/{id}/drives", s.handleAdminListUserDrives)

				adm.Get("/node-labels", s.nodeLabels)
				adm.Put("/node-labels", s.nodeLabels)
				adm.Get("/announcements", s.manageAnnouncements)
				adm.Post("/announcements", s.manageAnnouncements)
				adm.Put("/announcements/{id}", s.manageAnnouncements)
				adm.Delete("/announcements/{id}", s.manageAnnouncements)
				adm.Get("/plans", s.handleAdminListPlans)
				adm.Post("/plans", s.handleAdminCreatePlan)
				adm.Patch("/plans/{id}", s.handleAdminUpdatePlan)
				adm.Delete("/plans/{id}", s.handleAdminDeletePlan)

				adm.Get("/drives", s.handleAdminListDrives)
				adm.Post("/drives", s.handleAdminCreateDrive)
				adm.Patch("/drives/{id}", s.handleAdminUpdateDrive)
				adm.Delete("/drives/{id}", s.handleAdminDeleteDrive)
				adm.Post("/drives/{id}/migrate", s.handleAdminMigrateDrive)
				adm.Post("/backups/run", s.handleAdminRunBackup)
				adm.Get("/backups", s.handleAdminListBackups)
				adm.Post("/backups/full", s.handleAdminRunFullBackup)
				adm.Put("/backups/policy", s.handleAdminUpdateBackupPolicy)
				adm.Get("/backups/{id}", s.handleAdminGetBackupDetail)
				adm.Post("/backups/{id}/verify", s.handleAdminVerifyBackup)
				adm.Post("/backups/{id}/restore", s.handleAdminRestoreBackup)
				adm.Delete("/backups/{id}", s.handleAdminDeleteBackup)
				adm.Get("/jobs", s.handleAdminListJobs)
				adm.Put("/settings/webhook", s.handleAdminSetWebhook)
				adm.Get("/audit-logs", s.handleAdminListAuditLogs)
				adm.Post("/factory-reset", s.handleAdminFactoryReset)

				// 系統更新中心（檢查 GitHub Releases、一鍵下載實裝、回滾與外部 Webhook 觸發）
				adm.Get("/updates/status", s.handleAdminUpdateStatus)
				adm.Put("/updates/settings", s.handleAdminSaveUpdateSettings)
				adm.Post("/updates/check", s.handleAdminCheckUpdates)
				adm.Post("/updates/apply", s.handleAdminApplyUpdate)
				adm.Post("/updates/rollback", s.handleAdminRollbackUpdate)
				adm.Post("/updates/webhook", s.handleAdminTriggerUpdateWebhook)
				adm.Delete("/updates/installed/{tag}", s.handleAdminDeleteInstalledRelease)
				adm.Post("/updates/installed/prune", s.handleAdminPruneInstalledReleases)

				// Panel 插件管理中心（新插件預設停用，須管理員審閱權限後手動啟用）
				adm.Get("/plugins", s.handleAdminListPlugins)
				adm.Post("/plugins/rescan", s.handleAdminRescanPlugins)
				adm.Post("/plugins/{id}/enable", s.handleAdminEnablePlugin)
				adm.Post("/plugins/{id}/disable", s.handleAdminDisablePlugin)
				adm.Put("/plugins/{id}/config", s.handleAdminUpdatePluginConfig)
				adm.Post("/plugins/{id}/reload", s.handleAdminReloadPlugin)
				adm.Get("/plugins/{id}/logs", s.handleAdminPluginLogs)
				adm.Post("/plugins/{id}/ping", s.handleAdminPingPlugin)
				adm.Delete("/plugins/{id}", s.handleAdminUninstallPlugin)

				// 對外開發者 Application API 開關與金鑰管理
				adm.Get("/application-api/settings", s.handleAdminGetApplicationAPISettings)
				adm.Put("/application-api/settings", s.handleAdminSaveApplicationAPISettings)
				adm.Get("/application-api/keys", s.handleAdminListApplicationAPIKeys)
				adm.Post("/application-api/keys", s.handleAdminCreateApplicationAPIKey)
				adm.Patch("/application-api/keys/{id}", s.handleAdminUpdateApplicationAPIKey)
				adm.Delete("/application-api/keys/{id}", s.handleAdminDeleteApplicationAPIKey)
			})
		})
	})

	// Vue 3 前端 SPA 靜態檔案服務（包含 /s/{token} 與 /request/{token} 前端路由）
	s.mountSPA(r)

	return r
}

func (s *Server) maxBodySizeMiddleware(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; media-src 'self' blob: https:; font-src 'self' data:; connect-src 'self' https: http://localhost:* http://127.0.0.1:*; frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		if s.cfg.Security.CookieSecure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requestLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.metricsCol.RecordHTTPRequest(ww.Status())

		// 遮蔽查詢字串中的敏感憑證，避免存取日誌洩漏 Token
		safeURL := logging.RedactURLQuery(r.URL.RequestURI())
		s.logger.Info("http_request",
			"method", r.Method,
			"path", safeURL,
			"status", ww.Status(),
			"duration_ms", time.Since(start).Milliseconds(),
			"ip", s.authSvc.ClientIP(r),
		)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"service":       "mycloud",
		"mode":          s.cfg.App.Mode,
		"transfer_mode": s.cfg.Transfer.Mode,
		"version":       PanelVersion,
	})
}

func (s *Server) handleSetupStatus(w http.ResponseWriter, r *http.Request) {
	initialized, err := s.authSvc.IsInitialized(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "無法查詢系統初始化狀態")
		return
	}
	siteName := s.brandName(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":            initialized,
		"app_name":               siteName,
		"mode":                   s.cfg.App.Mode,
		"transfer_mode":          s.cfg.Transfer.Mode,
		"transfer_chunk_size_mb": s.cfg.Transfer.ChunkSizeMB,
		"transfer_concurrency":   s.cfg.Transfer.Concurrency,
		"locale":                 s.cfg.App.Locale,
		"version":                PanelVersion,
	})
}

func (s *Server) handleSetupInitialize(w http.ResponseWriter, r *http.Request) {
	var req auth.SetupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	ip := s.authSvc.ClientIP(r)
	user, err := s.authSvc.Initialize(r.Context(), req, ip)
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "系統已完成初始化，無法重複執行")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// 初始化完成後自動登入管理員
	_, rawToken, csrfToken, err := s.authSvc.Login(r.Context(), user.Username, req.Password, ip, r.UserAgent())
	if err == nil {
		s.authSvc.SetAuthCookies(w, rawToken, csrfToken)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"message":    "系統初始化完成",
		"user":       user,
		"csrf_token": csrfToken,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Identifier     string `json:"identifier"`
		Password       string `json:"password"`
		TurnstileToken string `json:"turnstile_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的登入請求格式")
		return
	}
	if ok, msg := s.verifyTurnstileIfRequired(r, "login", req.TurnstileToken); !ok {
		writeError(w, http.StatusForbidden, msg)
		return
	}

	ip := s.authSvc.ClientIP(r)
	// 先驗證帳號密碼與限流，避免未驗證密碼即洩漏帳號是否啟用 2FA
	user, err := s.authSvc.VerifyCredentials(r.Context(), req.Identifier, req.Password, ip)
	if err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			writeError(w, http.StatusUnauthorized, "帳號或密碼錯誤")
			return
		}
		if errors.Is(err, auth.ErrAccountDisabled) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusTooManyRequests, err.Error())
		return
	}

	// 檢查帳號是否已啟用 TOTP 2FA（強制走兩階段挑戰流程，避免單階段旁路繞過 2FA 限流）
	if totp, err := s.extStore.GetUserTOTP(r.Context(), user.ID); err == nil && totp.Enabled {
		challengeToken, expiresAt, err := s.authSvc.CreateTwoFactorChallenge(user, ip, r.UserAgent())
		if err != nil {
			writeError(w, http.StatusInternalServerError, "建立雙因素驗證工作階段失敗")
			return
		}
		expiresIn := int(time.Until(expiresAt).Seconds())
		if expiresIn < 1 {
			expiresIn = int(auth.DefaultTwoFactorChallengeTTL.Seconds())
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"totp_required":   true,
			"challenge_token": challengeToken,
			"expires_in":      expiresIn,
			"username":        user.Username,
		})
		return
	}

	rawToken, csrfToken, err := s.authSvc.IssueSession(r.Context(), user, ip, r.UserAgent(), "使用者登入成功")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "建立登入工作階段失敗")
		return
	}

	s.authSvc.SetAuthCookies(w, rawToken, csrfToken)
	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicUserLoggedIn,
			ActorID:    user.ID,
			ResourceID: user.ID,
			Payload: map[string]any{
				"username": user.Username,
				"role":     user.Role,
				"ip":       ip,
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"csrf_token": csrfToken,
	})
}

func (s *Server) handleLogin2FA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChallengeToken string `json:"challenge_token"`
		TOTPCode       string `json:"totp_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的驗證請求格式")
		return
	}
	if strings.TrimSpace(req.ChallengeToken) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"error":             auth.ErrChallengeInvalid.Error(),
			"challenge_expired": true,
		})
		return
	}
	if strings.TrimSpace(req.TOTPCode) == "" {
		writeError(w, http.StatusBadRequest, "請輸入 6 位數驗證碼")
		return
	}

	user, rawToken, csrfToken, remaining, err := s.authSvc.CompleteTwoFactorLogin(
		r.Context(),
		req.ChallengeToken,
		req.TOTPCode,
		s.authSvc.ClientIP(r),
		r.UserAgent(),
	)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrChallengeInvalid):
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":             err.Error(),
				"challenge_expired": true,
			})
		case errors.Is(err, auth.ErrChallengeLocked):
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error":             err.Error(),
				"challenge_expired": true,
			})
		case errors.Is(err, auth.ErrInvalidTOTPCode):
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":              fmt.Sprintf("雙因素驗證碼錯誤（還可嘗試 %d 次）", remaining),
				"remaining_attempts": remaining,
			})
		default:
			writeError(w, http.StatusUnauthorized, err.Error())
		}
		return
	}

	s.authSvc.SetAuthCookies(w, rawToken, csrfToken)
	if s.eventBus != nil {
		s.eventBus.PublishAsync(eventbus.Event{
			Topic:      eventbus.TopicUserLoggedIn,
			ActorID:    user.ID,
			ResourceID: user.ID,
			Payload: map[string]any{
				"username": user.Username,
				"role":     user.Role,
				"ip":       s.authSvc.ClientIP(r),
			},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"csrf_token": csrfToken,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil {
		_ = s.authSvc.Logout(r.Context(), c.Value)
	}
	s.authSvc.ClearAuthCookies(w)
	writeJSON(w, http.StatusOK, map[string]any{"message": "已成功登出"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	drives, _ := s.store.ListDrivesByUser(r.Context(), user.ID)
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.Drive, 0, len(drives))
		for _, d := range drives {
			if key.AllowsDrive(d.ID) {
				filtered = append(filtered, d)
			}
		}
		drives = filtered
	}
	plan, _ := s.store.GetPlanByID(r.Context(), user.PlanID)
	csrfToken := ""
	if c, err := r.Cookie(auth.CSRFCookieName); err == nil {
		csrfToken = c.Value
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":       user,
		"drives":     drives,
		"plan":       plan,
		"csrf_token": csrfToken,
	})
}

func (s *Server) handleListDrives(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	drives, err := s.store.ListDrivesByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "無法載入硬碟列表")
		return
	}
	if key := auth.APIKeyFromContext(r.Context()); key != nil && key.DriveID != "" {
		filtered := make([]domain.Drive, 0, len(drives))
		for _, d := range drives {
			if key.AllowsDrive(d.ID) {
				filtered = append(filtered, d)
			}
		}
		drives = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"drives": drives})
}

func (s *Server) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取使用者資料失敗")
		return
	}
	nodeList, err := s.store.ListNodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取節點資料失敗")
		return
	}
	nodeList = s.nodeMgr.EnrichNodes(r.Context(), nodeList)
	auditLogs, _ := s.store.ListAuditLogs(r.Context(), 10)

	var totalPhysical, totalUsed, totalAllocated int64
	onlineNodes, offlineNodes := 0, 0
	dedicated := map[string]bool{}
	if ps, ok := s.store.(domain.ProtectionStore); ok {
		pairs, e := ps.ProtectionList(r.Context())
		if e != nil {
			writeError(w, 500, "備援容量讀取失敗")
			return
		}
		for _, p := range pairs {
			dedicated[p.Target] = true
		}
	}
	for _, n := range nodeList {
		if !dedicated[n.ID] {
			totalPhysical += n.StorageLimitBytes
			totalUsed += n.StorageUsedBytes
			totalAllocated += n.StorageAllocBytes
		}
		if n.Status == domain.NodeStatusOnline {
			onlineNodes++
		} else {
			offlineNodes++
		}
	}

	discordWebhookURL, _, _ := s.store.GetSetting(r.Context(), "discord_webhook_url")

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"total_users":           len(users),
			"total_nodes":           len(nodeList),
			"online_nodes":          onlineNodes,
			"offline_nodes":         offlineNodes,
			"total_physical_bytes":  totalPhysical,
			"total_used_bytes":      totalUsed,
			"total_allocated_bytes": totalAllocated,
			"mode":                  s.cfg.App.Mode,
			"transfer_mode":         s.cfg.Transfer.Mode,
			"version":               PanelVersion,
		},
		"nodes":               nodeList,
		"audit_logs":          auditLogs,
		"discord_webhook_url": discordWebhookURL,
	})
}

func (s *Server) handleAdminListNodes(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListNodes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "無法取得節點列表")
		return
	}
	list = s.nodeMgr.EnrichNodes(r.Context(), list)
	writeJSON(w, http.StatusOK, map[string]any{"nodes": list})
}

const defaultNodeEnrollmentTTL = 30 * time.Minute

func normalizeNodeTransferMode(raw string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return "inherit", true
	}
	switch v {
	case "inherit", string(config.TransferModeCloudflare), string(config.TransferModeDirect), string(config.TransferModeCustom):
		return v, true
	default:
		return "", false
	}
}

func (s *Server) effectiveNodeTransferMode(node *domain.Node) config.TransferMode {
	if node != nil && node.TransferMode != "" && node.TransferMode != "inherit" {
		return config.TransferMode(node.TransferMode)
	}
	return s.cfg.Transfer.Mode
}

func (s *Server) handleAdminCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name              string `json:"name"`
		Region            string `json:"region"`
		PublicURL         string `json:"public_url"`
		TransferMode      string `json:"transfer_mode"`
		StorageLimitGB    int64  `json:"storage_limit_gb"`
		StorageReservedGB int64  `json:"storage_reserved_gb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Region = strings.TrimSpace(req.Region)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "節點名稱不得為空")
		return
	}
	if req.Region == "" {
		req.Region = "Default"
	}
	if req.StorageLimitGB <= 0 {
		req.StorageLimitGB = 100
	}
	if req.StorageReservedGB < 0 {
		req.StorageReservedGB = 0
	}
	cleanPublicURL, err := validateNodePublicURL(req.PublicURL, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	transferMode, ok := normalizeNodeTransferMode(req.TransferMode)
	if !ok {
		writeError(w, http.StatusBadRequest, "無效的傳輸模式，必須為 inherit、cloudflare、direct 或 custom")
		return
	}

	enrollmentToken, err := security.GenerateRandomHex(24)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "產生節點註冊憑證失敗")
		return
	}

	now := time.Now().UTC()
	exp := now.Add(defaultNodeEnrollmentTTL)
	node := &domain.Node{
		ID:                   uuid.NewString(),
		Name:                 req.Name,
		Region:               req.Region,
		IsLocal:              false,
		PublicURL:            cleanPublicURL,
		TransferMode:         transferMode,
		Status:               domain.NodeStatusPending,
		AllowNewDrives:       true,
		MaintenanceMode:      false,
		StorageLimitBytes:    req.StorageLimitGB * 1024 * 1024 * 1024,
		StorageReservedBytes: req.StorageReservedGB * 1024 * 1024 * 1024,
		ConfigVersion:        1,
		EnrollmentTokenHash:  security.SHA256Hex(enrollmentToken),
		EnrollmentExpiresAt:  &exp,
		CreatedAt:            now,
		UpdatedAt:            now,
	}

	if err := s.store.CreateNode(r.Context(), node); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "節點名稱已存在")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立節點失敗")
		return
	}

	actor := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     actor.ID,
		Username:   actor.Username,
		Action:     "node.create",
		TargetType: "node",
		TargetID:   node.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     "建立外部節點 " + node.Name,
		CreatedAt:  now,
	})

	bootstrap := s.buildNodeBootstrap(r, node, enrollmentToken)
	writeJSON(w, http.StatusCreated, map[string]any{
		"node":                  node,
		"enrollment_token":      enrollmentToken, // 僅建立當下顯示一次，供外部 Node 首次註冊
		"enrollment_expires_at": exp,
		"panel_url":             bootstrap.PanelURL,
		"bootstrap":             bootstrap,
	})
}

func (s *Server) handleAdminGetNode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定節點")
			return
		}
		writeError(w, http.StatusInternalServerError, "查詢節點失敗")
		return
	}
	enriched := s.nodeMgr.EnrichNodes(r.Context(), []domain.Node{*node})
	writeJSON(w, http.StatusOK, map[string]any{"node": enriched[0]})
}

func (s *Server) handleAdminUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定節點")
		return
	}

	var req struct {
		Name              *string `json:"name"`
		Region            *string `json:"region"`
		PublicURL         *string `json:"public_url"`
		TransferMode      *string `json:"transfer_mode"`
		AllowNewDrives    *bool   `json:"allow_new_drives"`
		MaintenanceMode   *bool   `json:"maintenance_mode"`
		Disabled          *bool   `json:"disabled"`
		StorageLimitGB    *int64  `json:"storage_limit_gb"`
		StorageReservedGB *int64  `json:"storage_reserved_gb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		node.Name = strings.TrimSpace(*req.Name)
	}
	if req.Region != nil && strings.TrimSpace(*req.Region) != "" {
		node.Region = strings.TrimSpace(*req.Region)
	}
	if req.PublicURL != nil {
		cleanPublicURL, vErr := validateNodePublicURL(*req.PublicURL, !node.IsLocal)
		if vErr != nil {
			writeError(w, http.StatusBadRequest, vErr.Error())
			return
		}
		node.PublicURL = cleanPublicURL
	}
	if req.TransferMode != nil {
		tm, ok := normalizeNodeTransferMode(*req.TransferMode)
		if !ok {
			writeError(w, http.StatusBadRequest, "無效的傳輸模式，必須為 inherit、cloudflare、direct 或 custom")
			return
		}
		node.TransferMode = tm
	}
	if req.AllowNewDrives != nil {
		node.AllowNewDrives = *req.AllowNewDrives
	}
	if req.MaintenanceMode != nil {
		node.MaintenanceMode = *req.MaintenanceMode
		if node.MaintenanceMode {
			node.Status = domain.NodeStatusMaintenance
		} else if node.IsLocal {
			node.Status = domain.NodeStatusOnline
		}
	}
	if req.Disabled != nil {
		if *req.Disabled {
			node.Status = domain.NodeStatusDisabled
		} else if node.MaintenanceMode {
			node.Status = domain.NodeStatusMaintenance
		} else if node.IsLocal {
			node.Status = domain.NodeStatusOnline
		} else {
			node.Status = domain.NodeStatusOffline
		}
	}
	if req.StorageLimitGB != nil && *req.StorageLimitGB > 0 {
		if *req.StorageLimitGB >= 1<<33 {
			writeError(w, 400, "容量超出範圍")
			return
		}
		node.StorageLimitBytes = *req.StorageLimitGB * 1024 * 1024 * 1024
	}
	if req.StorageReservedGB != nil && *req.StorageReservedGB >= 0 {
		if *req.StorageReservedGB >= 1<<33 {
			writeError(w, 400, "容量超出範圍")
			return
		}
		node.StorageReservedBytes = *req.StorageReservedGB * 1024 * 1024 * 1024
	}
	node.ConfigVersion++

	if err := s.store.UpdateNode(r.Context(), node); err != nil {
		if strings.Contains(err.Error(), "protection:") {
			writeError(w, 409, "備援容量不足或專屬節點禁止分配")
			return
		}
		writeError(w, http.StatusInternalServerError, "更新節點失敗")
		return
	}

	// 即時同步或強制中斷：停用外部節點立即踢除連線；其餘變更即時熱推送至目標節點
	if node.Status == domain.NodeStatusDisabled && !node.IsLocal {
		s.nodeMgr.DisconnectNode(node.ID)
	} else if node.IsLocal && s.localNodeSvc != nil {
		s.localNodeSvc.ApplyConfig(s.nodeMgr.BuildConfigSnapshot(node), s.cfg.Node.StorageReservedGB*1024*1024*1024)
	} else if !node.IsLocal {
		nodeCopy := *node
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = s.nodeMgr.SyncNodeConfig(ctx, &nodeCopy)
		}()
	}

	actor := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     actor.ID,
		Username:   actor.Username,
		Action:     "node.update",
		TargetType: "node",
		TargetID:   node.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     "更新節點設定 " + node.Name,
		CreatedAt:  time.Now().UTC(),
	})

	enriched := s.nodeMgr.EnrichNodes(r.Context(), []domain.Node{*node})
	writeJSON(w, http.StatusOK, map[string]any{"node": enriched[0]})
}

func (s *Server) handleAdminDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	node, err := s.store.GetNodeByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeError(w, http.StatusNotFound, "找不到指定節點")
			return
		}
		writeError(w, http.StatusInternalServerError, "查詢節點失敗")
		return
	}

	if err := s.store.DeleteNode(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(w, http.StatusNotFound, "找不到指定節點")
		case errors.Is(err, domain.ErrForbidden):
			writeError(w, http.StatusForbidden, strings.TrimPrefix(err.Error(), domain.ErrForbidden.Error()+": "))
		case errors.Is(err, domain.ErrConflict):
			writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), domain.ErrConflict.Error()+": "))
		default:
			writeError(w, http.StatusInternalServerError, "刪除節點失敗: "+err.Error())
		}
		return
	}

	// 立即中斷該外部節點的 WSS 控制通道連線（若仍連線中）
	s.nodeMgr.DisconnectNode(id)

	actor := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     actor.ID,
		Username:   actor.Username,
		Action:     "node.delete",
		TargetType: "node",
		TargetID:   node.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     "刪除外部節點 " + node.Name,
		CreatedAt:  time.Now().UTC(),
	})

	writeJSON(w, http.StatusOK, map[string]any{
		"message": "已刪除節點 " + node.Name,
		"node_id": node.ID,
	})
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "無法載入使用者清單")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username       string      `json:"username"`
		Email          string      `json:"email"`
		Password       string      `json:"password"`
		Role           domain.Role `json:"role"`
		PlanID         string      `json:"plan_id"`
		StorageLimitGB int64       `json:"storage_limit_gb"`
		NodeID         string      `json:"node_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)
	if len(req.Username) < 3 || !strings.Contains(req.Email, "@") {
		writeError(w, http.StatusBadRequest, "請輸入有效的帳號（至少 3 字元）與電子郵件")
		return
	}

	hash, err := security.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.Role != domain.RoleAdmin && req.Role != domain.RoleUser {
		req.Role = domain.RoleUser
	}
	if req.PlanID == "" {
		req.PlanID = "plan-basic"
	}
	if req.StorageLimitGB <= 0 {
		if plan, err := s.store.GetPlanByID(r.Context(), req.PlanID); err == nil {
			req.StorageLimitGB = plan.StorageLimitGB
		} else {
			req.StorageLimitGB = s.cfg.Security.DefaultQuotaGB
		}
	}

	now := time.Now().UTC()
	u := &domain.User{
		ID:             uuid.NewString(),
		Username:       req.Username,
		Email:          strings.ToLower(req.Email),
		PasswordHash:   hash,
		Role:           req.Role,
		PlanID:         req.PlanID,
		StorageLimitGB: req.StorageLimitGB,
		IsActive:       true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	s.placementMu.Lock()
	defer s.placementMu.Unlock()
	target := s.place(r.Context(), u.PlanID, strings.TrimSpace(req.NodeID), u.StorageLimitGB)
	if target == "" {
		writeError(w, 409, "沒有符合方案的可用節點，請檢查地區、節點狀態及剩餘容量")
		return
	}
	drive := &domain.Drive{ID: uuid.NewString(), OwnerUserID: u.ID, NodeID: target, Name: "我的硬碟", QuotaBytes: u.StorageLimitGB << 30, CreatedAt: now, UpdatedAt: now}
	if err := s.store.Provision(r.Context(), u, drive); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeError(w, http.StatusConflict, "帳號名稱或電子郵件已被使用")
			return
		}
		writeError(w, http.StatusInternalServerError, "建立使用者失敗")
		return
	}

	actor := auth.UserFromContext(r.Context())
	_ = s.store.CreateAuditLog(r.Context(), &domain.AuditLog{
		ID:         uuid.NewString(),
		UserID:     actor.ID,
		Username:   actor.Username,
		Action:     "user.create",
		TargetType: "user",
		TargetID:   u.ID,
		IPAddress:  s.authSvc.ClientIP(r),
		Detail:     "建立使用者 " + u.Username,
		CreatedAt:  now,
	})

	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	user, err := s.store.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "找不到指定使用者")
		return
	}

	var req struct {
		Username       *string      `json:"username"`
		Email          *string      `json:"email"`
		Password       *string      `json:"password"`
		Role           *domain.Role `json:"role"`
		PlanID         *string      `json:"plan_id"`
		StorageLimitGB *int64       `json:"storage_limit_gb"`
		IsActive       *bool        `json:"is_active"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "無效的請求格式")
		return
	}

	if req.Username != nil && len(strings.TrimSpace(*req.Username)) >= 3 {
		user.Username = strings.TrimSpace(*req.Username)
	}
	if req.Email != nil && strings.Contains(*req.Email, "@") {
		user.Email = strings.ToLower(strings.TrimSpace(*req.Email))
	}
	passwordChanged := false
	if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
		hash, err := security.HashPassword(*req.Password)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		user.PasswordHash = hash
		passwordChanged = true
	}
	if req.Role != nil && (*req.Role == domain.RoleAdmin || *req.Role == domain.RoleUser) {
		user.Role = *req.Role
	}
	if req.PlanID != nil && *req.PlanID != "" {
		user.PlanID = *req.PlanID
	}
	if req.StorageLimitGB != nil && *req.StorageLimitGB > 0 {
		user.StorageLimitGB = *req.StorageLimitGB
	}
	if req.IsActive != nil {
		user.IsActive = *req.IsActive
	}

	if err := s.fullStore.UpdateUserFull(r.Context(), user); err != nil {
		s.logger.Error("管理員更新使用者失敗", "user_id", user.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "更新使用者失敗，請確認帳號或信箱是否重複")
		return
	}
	// 重設密碼或停權時立即撤銷該使用者的所有既有工作階段
	if passwordChanged || !user.IsActive {
		_ = s.authSvc.RevokeUserSessions(r.Context(), user.ID, "")
	}

	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleAdminListPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.store.ListPlans(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取儲存方案失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (s *Server) handleAdminListAuditLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := s.store.ListAuditLogs(r.Context(), 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "讀取稽核日誌失敗")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_logs": logs})
}

func (s *Server) mountSPA(r chi.Router) {
	distDir := s.cfg.App.WebDistDir
	if distDir == "" {
		return
	}
	indexPath := filepath.Join(distDir, "index.html")
	fileServer := http.FileServer(http.Dir(distDir))

	absDist, _ := filepath.Abs(distDir)

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") || strings.HasPrefix(req.URL.Path, "/node/") || strings.HasPrefix(req.URL.Path, "/ws/") {
			writeError(w, http.StatusNotFound, "找不到指定的 API 端點")
			return
		}
		if _, err := os.Stat(indexPath); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"service": "MyCloud",
				"message": "後端服務運作中，前端尚未建置（請於 web/ 目錄執行 pnpm build）",
			})
			return
		}
		cleanRel := strings.TrimLeft(strings.ReplaceAll(req.URL.Path, "\\", "/"), "/")
		candidate := filepath.Join(distDir, filepath.FromSlash(cleanRel))
		if absCand, err := filepath.Abs(candidate); err == nil && absDist != "" {
			if rel, rErr := filepath.Rel(absDist, absCand); rErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				if info, err := os.Stat(absCand); err == nil && !info.IsDir() {
					fileServer.ServeHTTP(w, req)
					return
				}
			}
		}
		http.ServeFile(w, req, indexPath)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
