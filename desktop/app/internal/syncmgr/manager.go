package syncmgr

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/desktop/app/internal/config"
	"github.com/mycloud/mycloud/desktop/app/internal/platform"
	"github.com/mycloud/mycloud/desktop/app/internal/storage"
	"github.com/mycloud/mycloud/internal/syncclient"
)

// EventSink 定義同步事件回呼介面，解耦 Wails 前端事件推播與系統匣狀態更新。
type EventSink interface {
	OnSyncPairsChanged(pairs []storage.SyncPairRecord)
	OnSyncActivity(activity storage.SyncActivityRecord)
	OnTrayStateChanged(state platform.TrayState, tooltip string, paused bool)
	OnNotify(title, message string)
}

type pairWorker struct {
	cancel context.CancelFunc
}

// Manager 負責調度多個「本機資料夾 ↔ 雲端硬碟」雙向同步配對，直接複用既有的 internal/syncclient 引擎。
type Manager struct {
	mu      sync.Mutex
	store   *storage.Store
	creds   platform.CredentialStore
	sink    EventSink
	logger  *slog.Logger
	paused  bool
	workers map[string]*pairWorker
	rootCtx context.Context
}

// New 建立雙向同步管理器。
func New(store *storage.Store, creds platform.CredentialStore, sink EventSink, logger *slog.Logger) *Manager {
	return &Manager{
		store:   store,
		creds:   creds,
		sink:    sink,
		logger:  logger,
		workers: make(map[string]*pairWorker),
	}
}

// Start 啟動所有已啟用且開啟即時監聽的同步配對。
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	m.rootCtx = ctx
	m.mu.Unlock()

	pairs, err := m.store.ListSyncPairs("")
	if err != nil {
		m.logger.Error("載入同步配對清單失敗", "error", err)
		return
	}
	for _, p := range pairs {
		if p.Enabled && p.WatchMode {
			m.startWorker(p)
		}
	}
	m.refreshTrayState()
}

// Stop 優雅停止所有背景同步工作。
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, w := range m.workers {
		w.cancel()
		delete(m.workers, id)
	}
}

// IsPaused 回傳目前是否處於全域暫停同步狀態。
func (m *Manager) IsPaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

// SetPaused 切換全域暫停或恢復同步。
func (m *Manager) SetPaused(paused bool) {
	m.mu.Lock()
	m.paused = paused
	if paused {
		for id, w := range m.workers {
			w.cancel()
			delete(m.workers, id)
		}
	}
	ctx := m.rootCtx
	m.mu.Unlock()

	if !paused && ctx != nil {
		m.Start(ctx)
	}
	m.refreshTrayState()
	m.emitPairs()
}

// AddPair 新增同步配對並依設定立即啟動背景監聽。
func (m *Manager) AddPair(pair storage.SyncPairRecord) (*storage.SyncPairRecord, error) {
	pair.LocalDir = filepath.Clean(strings.TrimSpace(pair.LocalDir))
	if pair.AccountID == "" || pair.DriveID == "" || pair.LocalDir == "" {
		return nil, errors.New("缺少帳號、雲端硬碟或本機同步資料夾路徑")
	}
	if err := os.MkdirAll(pair.LocalDir, 0o750); err != nil {
		return nil, fmt.Errorf("無法建立本機同步資料夾: %w", err)
	}
	if pair.ID == "" {
		pair.ID = uuid.NewString()
	}
	if pair.ConflictPolicy == "" {
		pair.ConflictPolicy = string(syncclient.ConflictKeepBoth)
	}
	pair.Status = "idle"
	if err := m.store.UpsertSyncPair(pair); err != nil {
		return nil, err
	}
	if pair.Enabled && pair.WatchMode && !m.IsPaused() {
		m.startWorker(pair)
	}
	m.emitPairs()
	m.refreshTrayState()
	return &pair, nil
}

// UpdatePair 更新既有同步配對設定並重新套用背景工作。
func (m *Manager) UpdatePair(pair storage.SyncPairRecord) error {
	if pair.ID == "" {
		return errors.New("缺少同步配對識別碼")
	}
	m.stopWorker(pair.ID)
	if err := m.store.UpsertSyncPair(pair); err != nil {
		return err
	}
	if pair.Enabled && pair.WatchMode && !m.IsPaused() {
		m.startWorker(pair)
	}
	m.emitPairs()
	m.refreshTrayState()
	return nil
}

// RemovePair 停止並刪除指定同步配對（不刪除本機檔案）。
func (m *Manager) RemovePair(pairID string) error {
	m.stopWorker(pairID)
	if err := m.store.DeleteSyncPair(pairID); err != nil {
		return err
	}
	m.emitPairs()
	m.refreshTrayState()
	return nil
}

// SyncPairNow 立即對單一配對執行一次完整雙向同步。
func (m *Manager) SyncPairNow(ctx context.Context, pairID string) (*syncclient.SyncSummary, error) {
	pairs, err := m.store.ListSyncPairs("")
	if err != nil {
		return nil, err
	}
	for _, p := range pairs {
		if p.ID == pairID {
			return m.executeOnce(ctx, p)
		}
	}
	return nil, errors.New("找不到指定的同步配對")
}

// SyncAllNow 立即觸發所有已啟用配對執行雙向同步。
func (m *Manager) SyncAllNow(ctx context.Context) {
	pairs, err := m.store.ListSyncPairs("")
	if err != nil {
		return
	}
	for _, p := range pairs {
		if !p.Enabled {
			continue
		}
		go func(target storage.SyncPairRecord) {
			_, _ = m.executeOnce(ctx, target)
		}(p)
	}
}

// ReadIgnoreFile 讀取同步資料夾中的 .mycloudignore 規則內容。
func (m *Manager) ReadIgnoreFile(localDir string) (string, error) {
	p := filepath.Join(localDir, ".mycloudignore")
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "# 每行一條排除規則（支援 * 通配符與目錄結尾 /）\nnode_modules/\n.git/\n*.tmp\n", nil
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// WriteIgnoreFile 寫入 .mycloudignore 規則內容。
func (m *Manager) WriteIgnoreFile(localDir, content string) error {
	if strings.TrimSpace(localDir) == "" {
		return errors.New("本機資料夾路徑不可為空")
	}
	p := filepath.Join(localDir, ".mycloudignore")
	return os.WriteFile(p, []byte(content), 0o640)
}

func (m *Manager) startWorker(pair storage.SyncPairRecord) {
	m.mu.Lock()
	if m.rootCtx == nil {
		m.mu.Unlock()
		return
	}
	if old, ok := m.workers[pair.ID]; ok {
		old.cancel()
	}
	wCtx, cancel := context.WithCancel(m.rootCtx)
	m.workers[pair.ID] = &pairWorker{cancel: cancel}
	m.mu.Unlock()

	go func() {
		// 啟動後先同步一次，之後依輪詢與防抖動週期運作
		_, _ = m.executeOnce(wCtx, pair)

		pollTicker := time.NewTicker(config.DefaultPollIntervalSec * time.Second)
		fullTicker := time.NewTicker(config.DefaultFullSyncIntervalSec * time.Second)
		defer pollTicker.Stop()
		defer fullTicker.Stop()

		lastMod := dirModFingerprint(pair.LocalDir)
		for {
			select {
			case <-wCtx.Done():
				return
			case <-pollTicker.C:
				if m.IsPaused() {
					continue
				}
				curMod := dirModFingerprint(pair.LocalDir)
				if curMod != lastMod {
					lastMod = curMod
					// 防抖等待寫入完成
					select {
					case <-wCtx.Done():
						return
					case <-time.After(1200 * time.Millisecond):
					}
					_, _ = m.executeOnce(wCtx, pair)
					lastMod = dirModFingerprint(pair.LocalDir)
				}
			case <-fullTicker.C:
				if m.IsPaused() {
					continue
				}
				_, _ = m.executeOnce(wCtx, pair)
				lastMod = dirModFingerprint(pair.LocalDir)
			}
		}
	}()
}

func (m *Manager) stopWorker(pairID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.workers[pairID]; ok {
		w.cancel()
		delete(m.workers, pairID)
	}
}

func (m *Manager) executeOnce(ctx context.Context, pair storage.SyncPairRecord) (*syncclient.SyncSummary, error) {
	acc, err := m.store.GetAccount(pair.AccountID)
	if err != nil || acc == nil {
		return nil, errors.New("找不到此同步配對所屬的帳號")
	}
	apiKey, err := m.creds.Get(acc.ID)
	if err != nil || strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("找不到此帳號的安全憑證，請重新登入")
	}

	pair.Status = "syncing"
	pair.LastError = ""
	_ = m.store.UpsertSyncPair(pair)
	m.emitPairs()
	m.refreshTrayState()

	client, err := syncclient.New(syncclient.Config{
		PanelURL:       acc.ServerURL,
		APIKey:         apiKey,
		DriveID:        pair.DriveID,
		SyncDir:        pair.LocalDir,
		ConflictPolicy: syncclient.ConflictPolicy(pair.ConflictPolicy),
		Logger:         log.New(&slogBridge{logger: m.logger, pair: pair.DriveName}, "", 0),
	})
	if err != nil {
		m.markPairError(pair, err)
		return nil, err
	}

	summary, err := client.SyncOnce(ctx)
	now := time.Now().UTC()
	pair.LastSyncAt = &now
	if err != nil {
		m.markPairError(pair, err)
		return nil, err
	}

	pair.LastUploaded = summary.Uploaded
	pair.LastDownloaded = summary.Downloaded
	pair.LastConflicts = summary.Conflicts
	if summary.Conflicts > 0 {
		pair.Status = "conflict"
	} else {
		pair.Status = "idle"
	}
	pair.LastError = ""
	_ = m.store.UpsertSyncPair(pair)

	if summary.Uploaded+summary.Downloaded+summary.Conflicts+summary.FoldersCreated > 0 {
		level := "info"
		msg := fmt.Sprintf("同步完成：上傳 %d、下載 %d、新建資料夾 %d", summary.Uploaded, summary.Downloaded, summary.FoldersCreated)
		if summary.Conflicts > 0 {
			level = "warning"
			msg += fmt.Sprintf("、衝突 %d（已依 %s 策略處理）", summary.Conflicts, pair.ConflictPolicy)
			if m.sink != nil {
				m.sink.OnNotify("MyCloud 同步衝突提醒", fmt.Sprintf("%s 偵測到 %d 個檔案衝突，請至衝突中心檢視。", pair.DriveName, summary.Conflicts))
			}
		} else if m.sink != nil {
			m.sink.OnNotify("MyCloud 同步完成", fmt.Sprintf("%s：%s", pair.DriveName, msg))
		}
		act := storage.SyncActivityRecord{
			ID:         uuid.NewString(),
			PairID:     pair.ID,
			PairName:   pair.DriveName,
			Level:      level,
			Message:    msg,
			Uploaded:   summary.Uploaded,
			Downloaded: summary.Downloaded,
			Conflicts:  summary.Conflicts,
			CreatedAt:  now,
		}
		_ = m.store.AddSyncActivity(act)
		if m.sink != nil {
			m.sink.OnSyncActivity(act)
		}
	}

	m.emitPairs()
	m.refreshTrayState()
	return &summary, nil
}

func (m *Manager) markPairError(pair storage.SyncPairRecord, err error) {
	pair.Status = "error"
	pair.LastError = err.Error()
	_ = m.store.UpsertSyncPair(pair)
	act := storage.SyncActivityRecord{
		ID:        uuid.NewString(),
		PairID:    pair.ID,
		PairName:  pair.DriveName,
		Level:     "error",
		Message:   "同步失敗：" + err.Error(),
		CreatedAt: time.Now().UTC(),
	}
	_ = m.store.AddSyncActivity(act)
	if m.sink != nil {
		m.sink.OnSyncActivity(act)
		m.sink.OnNotify("MyCloud 同步失敗", fmt.Sprintf("%s：%s", pair.DriveName, err.Error()))
	}
	m.emitPairs()
	m.refreshTrayState()
}

func (m *Manager) emitPairs() {
	if m.sink == nil {
		return
	}
	if pairs, err := m.store.ListSyncPairs(""); err == nil {
		m.sink.OnSyncPairsChanged(pairs)
	}
}

func (m *Manager) refreshTrayState() {
	if m.sink == nil {
		return
	}
	if m.IsPaused() {
		m.sink.OnTrayStateChanged(platform.TrayStatePaused, "MyCloud Desktop — 已暫停背景同步", true)
		return
	}
	pairs, err := m.store.ListSyncPairs("")
	if err != nil {
		return
	}
	state := platform.TrayStateIdle
	tip := "MyCloud Desktop — 所有資料夾已同步"
	for _, p := range pairs {
		switch p.Status {
		case "syncing":
			state = platform.TrayStateSyncing
			tip = fmt.Sprintf("MyCloud Desktop — 正在同步 %s...", p.DriveName)
		case "error":
			if state != platform.TrayStateSyncing {
				state = platform.TrayStateError
				tip = fmt.Sprintf("MyCloud Desktop — %s 同步發生錯誤", p.DriveName)
			}
		case "conflict":
			if state == platform.TrayStateIdle {
				state = platform.TrayStateConflict
				tip = fmt.Sprintf("MyCloud Desktop — %s 有檔案衝突待檢視", p.DriveName)
			}
		}
	}
	m.sink.OnTrayStateChanged(state, tip, false)
}

func dirModFingerprint(root string) string {
	var count int
	var latest int64
	var totalSize int64
	matcher := syncclient.LoadIgnoreMatcher(root)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rErr := filepath.Rel(root, p)
		if rErr != nil || rel == "." {
			return nil
		}
		if matcher.Match(rel, d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, sErr := d.Info()
		if sErr != nil {
			return nil
		}
		count++
		totalSize += info.Size()
		if mt := info.ModTime().UnixNano(); mt > latest {
			latest = mt
		}
		return nil
	})
	return fmt.Sprintf("%d:%d:%d", count, totalSize, latest)
}

type slogBridge struct {
	logger *slog.Logger
	pair   string
}

func (b *slogBridge) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if msg != "" && b.logger != nil {
		b.logger.Info(msg, "component", "syncclient", "pair", b.pair)
	}
	return len(p), nil
}
