package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/mycloud/mycloud/internal/node/control"
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/automation"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/panel/scheduler"
	"github.com/mycloud/mycloud/internal/panel/updater"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

// ErrRestartRequested 表示系統更新或回滾已套用完成，請求外層主程式以 ExitCodeRestart 結束並由啟動器無縫拉起新版本。
var ErrRestartRequested = errors.New("restart requested by system updater")

// ExitCodeRestart 為通知容器入口腳本進行無縫重啟的專用結束碼。
const ExitCodeRestart = updater.ExitCodeRestart

// Run 依據設定啟動 MyCloud（all-in-one / panel / node），並處理 SIGINT/SIGTERM 安全關機。
func Run(cfg *config.Config) error {
	logger := logging.New(cfg.Log.Level, cfg.Log.Format)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("啟動 MyCloud",
		"mode", cfg.App.Mode,
		"listen", cfg.ListenAddr(),
		"transfer_mode", cfg.Transfer.Mode,
		"locale", cfg.App.Locale,
	)

	switch cfg.App.Mode {
	case config.ModeAllInOne:
		return runPanelFamily(ctx, cfg, logger, true)
	case config.ModePanel:
		return runPanelFamily(ctx, cfg, logger, false)
	case config.ModeNode:
		return runStandaloneNode(ctx, cfg, logger)
	default:
		return fmt.Errorf("不支援的執行模式: %s", cfg.App.Mode)
	}
}

func runPanelFamily(ctx context.Context, cfg *config.Config, logger *slog.Logger, withLocalNode bool) error {
	// 1. 開啟 Panel 獨立資料庫 (panel.db)
	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, cfg.Database.BusyTimeoutM)
	if err != nil {
		return fmt.Errorf("開啟 Panel 資料庫失敗: %w", err)
	}
	defer panelStore.Close()

	signingSecret, err := ensureSigningSecret(ctx, cfg, panelStore)
	if err != nil {
		return err
	}
	signer, err := security.NewTokenSigner(signingSecret)
	if err != nil {
		return err
	}

	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, signingSecret, logger)
	nodeMgr.SetGlobalTransferMode(cfg.Transfer.Mode)
	autoSvc := automation.NewService(panelStore, cfg.Database.PanelDBPath, filepath.Join(cfg.App.DataDir, "backups"), logger)
	autoSvc.RecoverInterruptedBackups(ctx)
	nodeMgr.SetAlertHandler(autoSvc.NotifyDiscord)

	var localNodeRouter chi.Router
	var localSvc *nodesvc.Service
	if withLocalNode {
		// All-in-One 模式下仍維持獨立的 node.db，確保日後拆分節點無需重構資料表
		nodeStore, err := nodedb.Open(ctx, cfg.Node.DBPath, cfg.Database.BusyTimeoutM)
		if err != nil {
			return fmt.Errorf("開啟內建 Node 資料庫失敗: %w", err)
		}
		defer nodeStore.Close()

		storageMgr, err := storage.NewManager(cfg.Node.StoragePath, cfg.Node.StorageLimitGB, cfg.Node.StorageReservedGB)
		if err != nil {
			return fmt.Errorf("初始化本機儲存空間失敗: %w", err)
		}
		defer storageMgr.Close()

		localSvc = nodesvc.New("", cfg.Node.Name, cfg.Node.Region, nodeStore, storageMgr, logger)
		localNode, err := nodeMgr.RegisterLocalNode(
			ctx,
			cfg.Node.Name,
			cfg.Node.Region,
			cfg.App.PublicURL,
			cfg.Node.StorageLimitGB,
			localSvc,
		)
		if err != nil {
			return err
		}
		localSvc.SetNodeID(localNode.ID)
		localSvc.SetSigner(signer.ForNode(localNode.ID))
		localSvc.SetAllowedOrigins(buildNodeAllowedOrigins(cfg.Security.AllowedOrigins, cfg.App.PublicURL))
		localSvc.ApplyConfig(nodeMgr.BuildConfigSnapshot(localNode), cfg.Node.StorageReservedGB*1024*1024*1024)
		localNodeRouter = localSvc.Router()

		logger.Info("已掛載 All-in-One 內建儲存節點",
			"node_id", localNode.ID,
			"name", localNode.Name,
			"storage_path", storageMgr.RootPath(),
		)
	}

	go nodeMgr.StartMonitor(ctx)

	// 啟動背景排程器（自動回收過期暫存檔與預留空間、清理過期垃圾桶、執行跨節點遷移與定時備份）
	sched := scheduler.NewRunner(panelStore, nodeMgr, signer, autoSvc, logger)
	go sched.Start(ctx)

	cfg.Security.SigningSecret = signingSecret
	apiServer := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, autoSvc, localSvc, localNodeRouter, logger)

	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	go apiServer.RunProtection(runCtx)
	go apiServer.RunRedeemExpiryWorker(runCtx)
	if err := apiServer.StartPlugins(runCtx); err != nil {
		logger.Warn("初始化 Panel 插件子系統時發生警告", "error", err)
	}
	var resetRequested bool
	var restartRequested bool
	apiServer.SetFactoryResetHandler(func() {
		resetRequested = true
		cancelRun()
	})
	apiServer.SetRestartHandler(func() {
		restartRequested = true
		cancelRun()
	})

	// 串接本機與遠端 Node 背景校驗完成回呼至 Panel
	nodeMgr.SetUploadCompletedHandler(apiServer.HandleNodeUploadCompleted)
	if localSvc != nil {
		localSvc.SetCallbacks(apiServer.HandleNodeUploadCompleted, func(uploadID string, bytesVerified, totalBytes int64, status string) {
			ownerID := ""
			if u, uErr := panelStore.GetUploadByID(context.Background(), uploadID); uErr == nil && u != nil {
				ownerID = u.UserID
			}
			broker.PublishToUser(ownerID, "upload.progress", map[string]any{
				"upload_id":      uploadID,
				"bytes_verified": bytesVerified,
				"total_bytes":    totalBytes,
				"status":         status,
			})
		})
		localSvc.RecoverPendingVerifications(runCtx)
	}

	err = serveHTTP(runCtx, cfg.ListenAddr(), apiServer.Router(), logger, apiServer.ClosePlugins, broker.Close, nodeMgr.CloseAll)
	if resetRequested {
		// 先明確關閉 SQLite 連線，避免 Windows 檔案鎖定導致殘留
		_ = panelStore.Close()
		if localSvc != nil && localSvc.Store() != nil {
			_ = localSvc.Store().Close()
		}
		removed, rErr := FactoryReset(cfg)
		if rErr != nil {
			logger.Error("執行回復原廠設定失敗", "error", rErr)
			return rErr
		}
		logger.Info("已徹底完成回復原廠設定，請重新啟動 MyCloud", "removed_paths", removed)
		return nil
	}
	if restartRequested {
		logger.Info("系統更新已套用，正在平滑結束舊行程以重新啟動新版本")
		return ErrRestartRequested
	}
	return err
}

func runStandaloneNode(ctx context.Context, cfg *config.Config, logger *slog.Logger) error {
	for _, warn := range config.CheckPanelConnectionWarnings(cfg.Node.PanelURL, cfg.Node.PanelTLSInsecure) {
		logger.Warn(warn)
	}

	nodeStore, err := nodedb.Open(ctx, cfg.Node.DBPath, cfg.Database.BusyTimeoutM)
	if err != nil {
		return fmt.Errorf("開啟 Node 資料庫失敗: %w", err)
	}
	defer nodeStore.Close()

	storageMgr, err := storage.NewManager(cfg.Node.StoragePath, cfg.Node.StorageLimitGB, cfg.Node.StorageReservedGB)
	if err != nil {
		return fmt.Errorf("初始化 Node 儲存目錄失敗: %w", err)
	}
	defer storageMgr.Close()

	nodeSvc := nodesvc.New(cfg.Node.ID, cfg.Node.Name, cfg.Node.Region, nodeStore, storageMgr, logger)
	nodeSvc.SetAllowedOrigins(buildNodeAllowedOrigins(cfg.Security.AllowedOrigins, cfg.Node.PanelURL))
	if cfg.Transfer.Mode != config.TransferModeCloudflare {
		nodeSvc.SetMaxChunkBytes(0)
	}

	// Offline-First：啟動時先載入 node.db 中快取的節點身分、專屬簽章金鑰與設定快照
	if cachedID, cachedVer := nodeSvc.LoadCachedConfig(ctx, cfg.Node.StorageReservedGB*1024*1024*1024); cachedID != "" {
		logger.Info("已從 node.db 載入快取的節點設定", "node_id", cachedID, "config_version", cachedVer)
	}
	nodeSvc.RecoverPendingVerifications(ctx)

	// 啟動背景 WSS 主動回連 Panel 控制通道
	wsClient := control.NewClient(cfg.Node, nodeSvc, logger)
	go wsClient.Run(ctx)

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		enrolled := nodeSvc.NodeID() != "" && nodeSvc.HasSigner()
		connected := wsClient.IsConnected()
		_, _ = fmt.Fprintf(w, `{"status":"ok","service":"mycloud-node","version":"%s","enrolled":%t,"connected":%t}`, nodesvc.AppVersion, enrolled, connected)
	})
	r.Mount("/node/api/v1", nodeSvc.Router())

	return serveHTTP(ctx, cfg.ListenAddr(), r, logger)
}

func buildNodeAllowedOrigins(configured []string, extraURLs ...string) []string {
	seen := make(map[string]struct{}, len(configured)+len(extraURLs))
	out := make([]string, 0, len(configured)+len(extraURLs))
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if _, ok := seen[raw]; !ok {
			seen[raw] = struct{}{}
			out = append(out, raw)
		}
	}
	for _, item := range configured {
		add(item)
	}
	for _, u := range extraURLs {
		add(u)
	}
	return out
}

const (
	httpReadHeaderTimeout = 15 * time.Second
	httpShutdownTimeout   = 10 * time.Second
)

func serveHTTP(ctx context.Context, addr string, handler http.Handler, logger *slog.Logger, onShutdown ...func()) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
	}
	// 註冊關機鉤子（如結束 SSE 串流與關閉節點 WebSocket 連線），確保 srv.Shutdown 不被長連線阻塞
	for _, fn := range onShutdown {
		if fn != nil {
			srv.RegisterOnShutdown(fn)
		}
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("HTTP 伺服器已開始監聽", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("收到停止訊號，正在安全關閉伺服器...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Warn("伺服器安全關閉逾時，將強制中斷殘留連線", "error", err)
			_ = srv.Close()
			return err
		}
		logger.Info("MyCloud 已安全關閉")
		return nil
	}
}

func ensureSigningSecret(ctx context.Context, cfg *config.Config, store domain.Store) (string, error) {
	if len(cfg.Security.SigningSecret) >= 16 {
		return cfg.Security.SigningSecret, nil
	}
	if saved, ok, err := store.GetSetting(ctx, "signing_secret"); err == nil && ok && len(saved) >= 16 {
		return saved, nil
	}
	generated, err := security.GenerateRandomHex(32)
	if err != nil {
		return "", fmt.Errorf("產生系統簽章密鑰失敗: %w", err)
	}
	if err := store.SetSetting(ctx, "signing_secret", generated); err != nil {
		return "", fmt.Errorf("保存系統簽章密鑰失敗: %w", err)
	}
	return generated, nil
}
