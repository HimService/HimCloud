package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mycloud/mycloud/internal/shared/version"
	"github.com/mycloud/mycloud/internal/syncclient"
)

// MyCloud Sync 跨平台雙向同步客戶端（支援 Windows / Linux / macOS，零 CGO）。
// 透過個人 API Key 定期遞迴掃描本機同步資料夾（含子資料夾），並具備三向狀態追蹤與衝突副本保護機制。
func syncFolder() string {
	if v := os.Getenv("MYCLOUD_SYNC_DIR"); v != "" {
		return v
	}
	return "./MyCloudSync"
}
func main() {
	panelURL := flag.String("panel", os.Getenv("MYCLOUD_PANEL_URL"), "MyCloud Panel 網址（例如 https://drive.example.com）")
	apiKey := flag.String("key", os.Getenv("MYCLOUD_API_KEY"), "個人 API Key (mc_...)")
	driveID := flag.String("drive", os.Getenv("MYCLOUD_DRIVE_ID"), "目標雲端硬碟 ID")
	syncDir := flag.String("dir", syncFolder(), "本機同步資料夾路徑")
	intervalSec := flag.Int("interval", 15, "自動同步輪詢間隔（秒）")
	conflict := flag.String("conflict", string(syncclient.ConflictKeepBoth), "衝突處理策略：keep-both（預設保留兩者）| local-wins | remote-wins")
	once := flag.Bool("once", false, "僅執行單次雙向同步後結束")
	watchMode := flag.Bool("watch", false, "啟用即時檔案變更監聽模式（含 .mycloudignore 與防抖動觸發）")
	showVersion := flag.Bool("version", false, "顯示版本號並結束")
	flag.Parse()

	if *showVersion {
		fmt.Printf("MyCloud Sync v%s\n", version.Version)
		return
	}

	client, err := syncclient.New(syncclient.Config{
		PanelURL:       *panelURL,
		APIKey:         *apiKey,
		DriveID:        *driveID,
		SyncDir:        *syncDir,
		ConflictPolicy: syncclient.ConflictPolicy(*conflict),
	})
	if err != nil {
		log.Fatalf("[MyCloud Sync] 初始化失敗: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("[MyCloud Sync v%s] 啟動雙向同步：本機=%s <-> 硬碟=%s（衝突策略=%s，watch=%v）", version.Version, *syncDir, *driveID, *conflict, *watchMode)

	if *watchMode && !*once {
		err := client.Watch(ctx, syncclient.WatchOptions{
			PollInterval:     2 * time.Second,
			DebounceDuration: 1 * time.Second,
			FullSyncInterval: time.Duration(*intervalSec) * time.Second,
		})
		if err != nil && err != context.Canceled {
			log.Printf("[MyCloud Sync] 監聽模式結束: %v", err)
		}
		return
	}

	for {
		summary, err := client.SyncOnce(ctx)
		if err != nil {
			log.Printf("[MyCloud Sync] 同步週期發生錯誤: %v", err)
		} else if *once || summary.Uploaded > 0 || summary.Downloaded > 0 || summary.FoldersCreated > 0 || summary.Conflicts > 0 {
			log.Printf("[MyCloud Sync] 同步完成：上傳=%d 下載=%d 建立資料夾=%d 衝突保護=%d 略過=%d",
				summary.Uploaded, summary.Downloaded, summary.FoldersCreated, summary.Conflicts, summary.Skipped)
		}
		if *once {
			if err != nil {
				os.Exit(1)
			}
			return
		}
		select {
		case <-ctx.Done():
			log.Println("[MyCloud Sync] 收到中斷訊號，已安全結束")
			return
		case <-time.After(time.Duration(*intervalSec) * time.Second):
		}
	}
}
