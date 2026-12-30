package syncclient

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// fileStamp 記錄單一檔案的大小與修改時間，用於跨平台零 CGO 變更偵測。
type fileStamp struct {
	size    int64
	modUnix int64
	isDir   bool
}

// WatchOptions 控制即時檔案監聽與防抖動同步行為。
type WatchOptions struct {
	PollInterval     time.Duration // 掃描本機檔案系統間隔（預設 2 秒）
	DebounceDuration time.Duration // 變更後等待寫入穩定的防抖時間（預設 1 秒）
	FullSyncInterval time.Duration // 即使本機無變動也定期檢查雲端變更的間隔（預設 30 秒）
}

// Watch 持續監聽本機同步目錄變更並結合防抖動自動觸發 SyncOnce，同時定期拉取雲端變更。
func (c *Client) Watch(ctx context.Context, opts WatchOptions) error {
	if opts.PollInterval <= 0 {
		opts.PollInterval = 2 * time.Second
	}
	if opts.DebounceDuration <= 0 {
		opts.DebounceDuration = 1 * time.Second
	}
	if opts.FullSyncInterval <= 0 {
		opts.FullSyncInterval = 30 * time.Second
	}

	// 啟動時先執行一次完整同步
	if _, err := c.SyncOnce(ctx); err != nil {
		c.logger.Printf("[同步錯誤] 初始同步失敗: %v", err)
	}
	prevSnap := c.snapshotLocal()

	pollTicker := time.NewTicker(opts.PollInterval)
	fullTicker := time.NewTicker(opts.FullSyncInterval)
	defer pollTicker.Stop()
	defer fullTicker.Stop()

	var debounceTimer *time.Timer
	var debounceCh <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			return ctx.Err()
		case <-pollTicker.C:
			curSnap := c.snapshotLocal()
			if !snapshotsEqual(prevSnap, curSnap) {
				prevSnap = curSnap
				if debounceTimer != nil {
					debounceTimer.Stop()
				}
				debounceTimer = time.NewTimer(opts.DebounceDuration)
				debounceCh = debounceTimer.C
			}
		case <-debounceCh:
			debounceCh = nil
			c.logger.Printf("[即時監聽] 偵測到本機檔案變更，啟動增量同步...")
			if sum, err := c.SyncOnce(ctx); err != nil {
				c.logger.Printf("[同步錯誤] %v", err)
			} else if sum.Uploaded+sum.Downloaded+sum.Conflicts > 0 {
				c.logger.Printf("[同步完成] 上傳=%d 下載=%d 衝突=%d", sum.Uploaded, sum.Downloaded, sum.Conflicts)
			}
			prevSnap = c.snapshotLocal()
		case <-fullTicker.C:
			if sum, err := c.SyncOnce(ctx); err != nil {
				c.logger.Printf("[定期同步錯誤] %v", err)
			} else if sum.Uploaded+sum.Downloaded+sum.Conflicts > 0 {
				c.logger.Printf("[定期同步完成] 上傳=%d 下載=%d 衝突=%d", sum.Uploaded, sum.Downloaded, sum.Conflicts)
			}
			prevSnap = c.snapshotLocal()
		}
	}
}

func (c *Client) snapshotLocal() map[string]fileStamp {
	matcher := LoadIgnoreMatcher(c.cfg.SyncDir)
	snap := make(map[string]fileStamp)
	_ = filepath.WalkDir(c.cfg.SyncDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(c.cfg.SyncDir, p)
		if err != nil || rel == "." {
			return nil
		}
		if matcher.Match(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Lstat(p)
		if err != nil {
			return nil
		}
		snap[filepath.ToSlash(rel)] = fileStamp{
			size:    info.Size(),
			modUnix: info.ModTime().UnixNano(),
			isDir:   d.IsDir(),
		}
		return nil
	})
	return snap
}

func snapshotsEqual(a, b map[string]fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || va != vb {
			return false
		}
	}
	return true
}
