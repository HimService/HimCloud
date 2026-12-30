package plugins

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxPluginZipFiles      = 500
	maxPluginZipTotalBytes = 100 * 1024 * 1024 // 解壓後總大小上限 100 MiB，防 Zip Bomb
)

// InstallZip 從 .zip / .mcplugin 壓縮包安全安裝插件至 plugins/<id>/，並強制維持「預設停用」狀態。
func (m *Manager) InstallZip(ctx context.Context, r io.ReaderAt, size int64) (*PluginView, error) {
	if !m.cfg.Enabled {
		return nil, errors.New("插件系統目前未啟用")
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("無效的 ZIP 插件壓縮包: %w", err)
	}
	if len(zr.File) == 0 {
		return nil, errors.New("插件壓縮包為空")
	}
	if len(zr.File) > maxPluginZipFiles {
		return nil, fmt.Errorf("壓縮包內檔案數量超過上限 (%d)", maxPluginZipFiles)
	}

	tmpDir, err := os.MkdirTemp("", "mycloud-plugin-install-*")
	if err != nil {
		return nil, fmt.Errorf("建立暫存解壓目錄失敗: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	var totalExtracted int64
	for _, f := range zr.File {
		cleanName := filepath.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if cleanName == "." || cleanName == "" || strings.HasPrefix(cleanName, "..") || filepath.IsAbs(cleanName) {
			return nil, fmt.Errorf("壓縮包包含不安全的路徑（Zip Slip 防護）: %s", f.Name)
		}
		dstPath := filepath.Join(tmpDir, cleanName)
		relCheck, rErr := filepath.Rel(tmpDir, dstPath)
		if rErr != nil || strings.HasPrefix(relCheck, "..") || filepath.IsAbs(relCheck) {
			return nil, fmt.Errorf("壓縮包路徑超出解壓範圍: %s", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dstPath, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		// 拒絕符號連結以防止逃逸目錄
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("插件壓縮包不允許包含符號連結: %s", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return nil, err
		}

		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		remaining := maxPluginZipTotalBytes - totalExtracted
		written, copyErr := io.Copy(out, io.LimitReader(rc, remaining+1))
		_ = out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		totalExtracted += written
		if totalExtracted > maxPluginZipTotalBytes {
			return nil, errors.New("壓縮包解壓後總大小超過 100 MiB 安全上限")
		}
	}

	// 定位包含 plugin.json 的根目錄（支援頂層直接含 plugin.json 或包一層資料夾）
	srcRoot, err := locateExtractedPluginRoot(tmpDir)
	if err != nil {
		return nil, err
	}
	manifest, err := LoadManifest(srcRoot)
	if err != nil {
		return nil, fmt.Errorf("插件 Manifest 驗證失敗: %w", err)
	}

	// 若同 ID 插件已存在且執行中，先停止再覆寫
	m.mu.RLock()
	existing := m.plugins[manifest.ID]
	m.mu.RUnlock()
	if existing != nil && existing.rt != nil {
		_, _ = m.Disable(ctx, manifest.ID)
	}

	if err := os.MkdirAll(m.cfg.Dir, 0o755); err != nil {
		return nil, err
	}
	targetDir := filepath.Join(m.cfg.Dir, manifest.ID)
	if err := os.RemoveAll(targetDir); err != nil {
		return nil, fmt.Errorf("清理舊版插件目錄失敗: %w", err)
	}
	if err := copyDirRecursive(srcRoot, targetDir); err != nil {
		return nil, fmt.Errorf("複製插件檔案至目標目錄失敗: %w", err)
	}

	if err := m.Rescan(ctx); err != nil {
		return nil, err
	}
	view := m.Get(ctx, manifest.ID)
	if view == nil {
		return nil, errors.New("安裝完成但無法重新載入插件")
	}
	m.appendLog(manifest.ID, "info", "lifecycle", fmt.Sprintf("已從壓縮包安裝插件 v%s（預設停用，待管理員核准）", manifest.Version), nil)
	return view, nil
}

// Uninstall 安全停用並徹底移除指定插件目錄與其資料庫／KV 紀錄。
func (m *Manager) Uninstall(ctx context.Context, pluginID string) error {
	pluginID = strings.TrimSpace(pluginID)
	if pluginID == "" {
		return errors.New("插件 ID 不可為空")
	}

	m.mu.Lock()
	mp, ok := m.plugins[pluginID]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("找不到插件: %s", pluginID)
	}
	rt := mp.rt
	pluginDir := mp.dir
	mp.rt = nil
	delete(m.plugins, pluginID)
	m.mu.Unlock()

	if rt != nil {
		_ = rt.Stop(ctx)
	}

	// 安全確認欲刪除的目錄確實位於 plugins 根目錄之下
	absRoot, err := filepath.Abs(m.cfg.Dir)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(pluginDir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("拒絕刪除超出插件目錄範圍的路徑: %s", pluginDir)
	}
	if err := os.RemoveAll(absTarget); err != nil {
		return fmt.Errorf("移除插件目錄失敗: %w", err)
	}
	if err := m.store.DeletePluginRecord(ctx, pluginID); err != nil {
		return fmt.Errorf("清除插件資料庫紀錄失敗: %w", err)
	}
	m.logger.Info("已徹底卸載插件", "plugin_id", pluginID)
	return nil
}

func locateExtractedPluginRoot(tmpDir string) (string, error) {
	if _, err := os.Stat(filepath.Join(tmpDir, "plugin.json")); err == nil {
		return tmpDir, nil
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return "", err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "__MACOSX" {
			dirs = append(dirs, filepath.Join(tmpDir, e.Name()))
		}
	}
	if len(dirs) == 1 {
		if _, err := os.Stat(filepath.Join(dirs[0], "plugin.json")); err == nil {
			return dirs[0], nil
		}
	}
	return "", errors.New("壓縮包內找不到 plugin.json（須位於壓縮包根目錄或單一頂層資料夾內）")
}

func copyDirRecursive(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}
