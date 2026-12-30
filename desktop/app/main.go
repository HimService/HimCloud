package main

import (
	"embed"
	"fmt"
	"os"
	"strings"

	"github.com/mycloud/mycloud/desktop/app/internal/app"
	"github.com/mycloud/mycloud/desktop/app/internal/config"
	"github.com/mycloud/mycloud/desktop/app/internal/logging"
	"github.com/mycloud/mycloud/desktop/app/internal/platform"
	"github.com/mycloud/mycloud/desktop/app/internal/storage"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 1. 確保單一實例執行，避免多個同步背景行程同時寫入同一個本機同步目錄
	lock := platform.NewSingleInstanceLock("MyCloudDesktopSingleInstanceMutex")
	acquired, err := lock.Acquire()
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化單一實例鎖失敗: %v\n", err)
		os.Exit(1)
	}
	if !acquired {
		// 已有實例在背景運行時直接結束本次啟動
		os.Exit(0)
	}
	defer lock.Release()

	// 2. 解析應用程式資料目錄與啟動參數
	paths, err := config.ResolvePaths()
	if err != nil {
		fmt.Fprintf(os.Stderr, "無法建立應用程式資料目錄: %v\n", err)
		os.Exit(1)
	}
	startMinimized := false
	for _, arg := range os.Args[1:] {
		if strings.EqualFold(arg, "--minimized") {
			startMinimized = true
		}
	}

	// 3. 初始化本地 SQLite 儲存庫與結構化輪替日誌
	store, err := storage.Open(paths.DBPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "開啟本地資料庫失敗: %v\n", err)
		os.Exit(1)
	}
	settings, _ := store.GetSettings(paths.DefaultDown)
	logMgr, err := logging.New(paths.LogDir, settings.LogLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化日誌系統失敗: %v\n", err)
		os.Exit(1)
	}

	// 4. 依賴注入組裝桌面應用控制器
	desktopApp := app.NewDesktopApp(
		paths,
		store,
		platform.NewCredentialStore(),
		platform.NewPlatformShell(),
		platform.NewMountProvider(),
		platform.NewTrayController(),
		logMgr,
		startMinimized,
	)

	// 5. 啟動 Wails 原生無邊框視窗（支援高 DPI、深色 Mica/Acrylic 質感、本地打包 UI）
	err = wails.Run(&options.App{
		Title:            "MyCloud Desktop",
		Width:            1280,
		Height:           820,
		MinWidth:         960,
		MinHeight:        640,
		Frameless:        true,
		CSSDragProperty:  "--wails-draggable",
		CSSDragValue:     "drag",
		StartHidden:      startMinimized || settings.StartMinimized,
		BackgroundColour: &options.RGBA{R: 15, G: 23, B: 42, A: 255},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:     desktopApp.Startup,
		OnBeforeClose: desktopApp.BeforeClose,
		OnShutdown:    desktopApp.Shutdown,
		Bind: []any{
			desktopApp,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
			Theme:                windows.SystemDefault,
		},
	})
	if err != nil {
		logMgr.Logger().Error("Wails 應用程式執行失敗", "error", err)
		os.Exit(1)
	}
}
