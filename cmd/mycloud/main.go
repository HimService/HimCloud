package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/mycloud/mycloud/internal/app"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/version"
)

func main() {
	if _, err := os.Stat(".mycloud-incomplete"); err == nil {
		fmt.Fprintln(os.Stderr, "incomplete installation")
		os.Exit(1)
	}
	var modeOverride config.AppMode
	args := os.Args[1:]

	// 支援 ./mycloud all-in-one | panel | node 子命令切換模式
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch strings.ToLower(args[0]) {
		case string(config.ModeAllInOne), string(config.ModePanel), string(config.ModeNode):
			modeOverride = config.AppMode(strings.ToLower(args[0]))
			args = args[1:]
		case "machine-backup", "machine-restore":
			if len(args) != 4 || args[3] != "--offline" {
				fmt.Fprintln(os.Stderr, "usage: mycloud machine-backup|machine-restore SOURCE NEW_DEST --offline")
				os.Exit(2)
			}
			if err := app.MachineCopy(args[1], args[2], args[0] == "machine-restore"); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("Machine copy verified")
			return
		case "version":
			fmt.Printf("MyCloud v%s\n", version.Version)
			return
		}
	}

	fs := flag.NewFlagSet("mycloud", flag.ExitOnError)
	configPath := fs.String("config", "", "YAML 設定檔路徑（選填）")
	factoryReset := fs.Bool("factory-reset", false, "徹底回復原廠設定（刪除所有資料庫、備份與儲存檔案）")
	confirmYes := fs.Bool("yes", false, "搭配 -factory-reset 確認執行清除")
	_ = fs.Parse(args)

	resolvedConfig := config.ResolveConfigPath(*configPath, modeOverride)
	cfg, err := config.Load(resolvedConfig, modeOverride)
	if err != nil {
		fmt.Fprintf(os.Stderr, "載入設定失敗: %v\n", err)
		os.Exit(1)
	}

	if *factoryReset {
		if !*confirmYes {
			fmt.Fprintln(os.Stderr, "警告：回復原廠設定將永久清除所有資料！請加上 -yes 確認執行。")
			os.Exit(1)
		}
		removed, err := app.FactoryReset(cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "回復原廠設定失敗: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("已完成回復原廠設定（模式：%s），共清除 %d 個資料路徑。\n", cfg.App.Mode, len(removed))
		return
	}

	if err := app.RunWithOverlaySupervisor(cfg, os.Args[1:], app.Run); err != nil {
		if errors.Is(err, app.ErrRestartRequested) {
			os.Exit(app.ExitCodeRestart)
		}
		fmt.Fprintf(os.Stderr, "執行失敗: %v\n", err)
		os.Exit(1)
	}
}
