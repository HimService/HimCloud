package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/mycloud/mycloud/internal/app"
	"github.com/mycloud/mycloud/internal/shared/config"
)

func main() {
	configPath := flag.String("config", "", "Panel YAML 設定檔路徑（選填）")
	factoryReset := flag.Bool("factory-reset", false, "徹底回復原廠設定（刪除所有 Panel 資料庫與備份）")
	confirmYes := flag.Bool("yes", false, "搭配 -factory-reset 確認執行清除")
	flag.Parse()

	resolvedConfig := config.ResolveConfigPath(*configPath, config.ModePanel)
	cfg, err := config.Load(resolvedConfig, config.ModePanel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "載入 Panel 設定失敗: %v\n", err)
		os.Exit(1)
	}
	if *factoryReset {
		if !*confirmYes {
			fmt.Fprintln(os.Stderr, "警告：回復原廠設定將永久清除 Panel 所有資料！請加上 -yes 確認執行。")
			os.Exit(1)
		}
		removed, err := app.FactoryReset(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "回復原廠設定失敗: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("已完成 Panel 回復原廠設定，共清除 %d 個路徑。\n", len(removed))
		return
	}
	if err := app.RunWithOverlaySupervisor(cfg, os.Args[1:], app.Run); err != nil {
		if errors.Is(err, app.ErrRestartRequested) {
			os.Exit(app.ExitCodeRestart)
		}
		fmt.Fprintf(os.Stderr, "Panel 執行失敗: %v\n", err)
		os.Exit(1)
	}
}
