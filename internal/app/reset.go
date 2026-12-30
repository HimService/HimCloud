package app

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/mycloud/mycloud/internal/shared/config"
)

// FactoryReset 依據執行模式徹底清除所有資料庫（含 WAL/SHM/Journal）、備份與實體儲存檔案，不留任何殘留。
func FactoryReset(cfg *config.Config) ([]string, error) {
	removed := make([]string, 0)

	removePath := func(p string) error {
		cleaned := filepath.Clean(p)
		if p == "" || cleaned == "." || cleaned == ".." || cleaned == "/" || cleaned == `\` {
			return nil
		}
		absPath, err := filepath.Abs(cleaned)
		if err != nil {
			return fmt.Errorf("解析路徑 %s 失敗: %w", p, err)
		}
		// 禁止刪除任何檔案系統根目錄（例如 "/"、"C:\"）或磁碟機根路徑
		if filepath.Dir(absPath) == absPath {
			return fmt.Errorf("拒絕刪除根目錄路徑: %s", absPath)
		}
		if _, err := os.Stat(absPath); os.IsNotExist(err) {
			return nil
		}
		if err := os.RemoveAll(absPath); err != nil {
			return fmt.Errorf("清除 %s 失敗: %w", absPath, err)
		}
		removed = append(removed, absPath)
		return nil
	}

	removeSQLiteFiles := func(dbPath string) error {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if err := removePath(dbPath + suffix); err != nil {
				return err
			}
		}
		return nil
	}

	switch cfg.App.Mode {
	case config.ModeAllInOne:
		if err := removeSQLiteFiles(cfg.Database.PanelDBPath); err != nil {
			return removed, err
		}
		if err := removeSQLiteFiles(cfg.Node.DBPath); err != nil {
			return removed, err
		}
		if err := removePath(cfg.App.DataDir); err != nil {
			return removed, err
		}
		if err := removePath(cfg.Node.StoragePath); err != nil {
			return removed, err
		}
	case config.ModePanel:
		if err := removeSQLiteFiles(cfg.Database.PanelDBPath); err != nil {
			return removed, err
		}
		if err := removePath(filepath.Join(cfg.App.DataDir, "backups")); err != nil {
			return removed, err
		}
		if err := removePath(cfg.App.DataDir); err != nil {
			return removed, err
		}
	case config.ModeNode:
		if err := removeSQLiteFiles(cfg.Node.DBPath); err != nil {
			return removed, err
		}
		if err := removePath(cfg.Node.StoragePath); err != nil {
			return removed, err
		}
	}

	return removed, nil
}
