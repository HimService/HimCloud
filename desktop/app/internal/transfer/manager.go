package transfer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/desktop/app/internal/api"
	"github.com/mycloud/mycloud/desktop/app/internal/config"
	"github.com/mycloud/mycloud/desktop/app/internal/platform"
	"github.com/mycloud/mycloud/desktop/app/internal/storage"
)

// EventSink 定義傳輸事件推播介面。
type EventSink interface {
	OnTransferUpdated(rec storage.TransferRecord)
	OnTransfersChanged(list []storage.TransferRecord)
	OnNotify(title, message string)
}

// Manager 負責管理原生多執行緒背景上傳與斷點下載佇列。
type Manager struct {
	mu          sync.Mutex
	store       *storage.Store
	creds       platform.CredentialStore
	sink        EventSink
	logger      *slog.Logger
	uploadSem   chan struct{}
	downloadSem chan struct{}
	cancels     map[string]context.CancelFunc
	rootCtx     context.Context
}

// New 建立原生傳輸管理器。
func New(store *storage.Store, creds platform.CredentialStore, sink EventSink, logger *slog.Logger, maxUp, maxDown int) *Manager {
	if maxUp <= 0 {
		maxUp = config.DefaultMaxConcurrentUploads
	}
	if maxDown <= 0 {
		maxDown = config.DefaultMaxConcurrentDownloads
	}
	return &Manager{
		store:       store,
		creds:       creds,
		sink:        sink,
		logger:      logger,
		uploadSem:   make(chan struct{}, maxUp),
		downloadSem: make(chan struct{}, maxDown),
		cancels:     make(map[string]context.CancelFunc),
		rootCtx:     context.Background(),
	}
}

// Start 綁定應用程式生命週期 Context。
func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	m.rootCtx = ctx
	m.mu.Unlock()
}

// Stop 取消所有進行中的背景傳輸。
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, cancel := range m.cancels {
		cancel()
		delete(m.cancels, id)
	}
}

// EnqueueUpload 將單一本地檔案加入原生分片上傳佇列。
func (m *Manager) EnqueueUpload(accountID, driveID, parentID, localPath string) (*storage.TransferRecord, error) {
	info, err := os.Stat(localPath)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("請使用資料夾上傳功能上傳目錄")
	}
	rec := storage.TransferRecord{
		ID:         uuid.NewString(),
		AccountID:  accountID,
		Direction:  "upload",
		DriveID:    driveID,
		ParentID:   parentID,
		FileName:   filepath.Base(localPath),
		LocalPath:  localPath,
		TotalBytes: info.Size(),
		Status:     "queued",
		CreatedAt:  time.Now().UTC(),
	}
	if err := m.store.UpsertTransfer(rec); err != nil {
		return nil, err
	}
	m.emitAll()
	go m.runUpload(rec)
	return &rec, nil
}

// EnqueueUploadFolder 遞迴建立遠端資料夾結構並將目錄內所有檔案加入上傳佇列。
func (m *Manager) EnqueueUploadFolder(ctx context.Context, accountID, driveID, parentID, folderPath string) (int, error) {
	client, err := m.clientForAccount(accountID)
	if err != nil {
		return 0, err
	}
	rootFolderName := filepath.Base(filepath.Clean(folderPath))
	rootCreated, err := client.CreateFolder(ctx, driveID, parentID, rootFolderName)
	if err != nil {
		return 0, fmt.Errorf("建立雲端根資料夾失敗: %w", err)
	}

	dirMap := map[string]string{
		filepath.Clean(folderPath): rootCreated.ID,
	}
	queued := 0

	err = filepath.WalkDir(folderPath, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		cleanP := filepath.Clean(p)
		if cleanP == filepath.Clean(folderPath) {
			return nil
		}
		parentDirID := dirMap[filepath.Dir(cleanP)]
		if d.IsDir() {
			sub, cErr := client.CreateFolder(ctx, driveID, parentDirID, d.Name())
			if cErr != nil {
				return cErr
			}
			dirMap[cleanP] = sub.ID
			return nil
		}
		if _, eErr := m.EnqueueUpload(accountID, driveID, parentDirID, cleanP); eErr == nil {
			queued++
		}
		return nil
	})
	return queued, err
}

// EnqueueDownload 將遠端雲端檔案加入原生斷點續傳下載佇列。
func (m *Manager) EnqueueDownload(accountID, driveID, fileID, fileName string, totalBytes int64, destDir string) (*storage.TransferRecord, error) {
	if strings.TrimSpace(destDir) == "" {
		return nil, errors.New("缺少下載目標資料夾")
	}
	destPath := resolveUniqueDestPath(filepath.Join(destDir, fileName))
	rec := storage.TransferRecord{
		ID:         uuid.NewString(),
		AccountID:  accountID,
		Direction:  "download",
		DriveID:    driveID,
		FileID:     fileID,
		FileName:   fileName,
		LocalPath:  destPath,
		TotalBytes: totalBytes,
		Status:     "queued",
		CreatedAt:  time.Now().UTC(),
	}
	if err := m.store.UpsertTransfer(rec); err != nil {
		return nil, err
	}
	m.emitAll()
	go m.runDownload(rec)
	return &rec, nil
}

// Cancel 取消指定進行中或排隊中的傳輸任務。
func (m *Manager) Cancel(transferID string) {
	m.mu.Lock()
	cancel, ok := m.cancels[transferID]
	m.mu.Unlock()
	if ok && cancel != nil {
		cancel()
	}
}

// ClearFinished 清除已完成與已取消的傳輸紀錄。
func (m *Manager) ClearFinished() error {
	if err := m.store.ClearFinishedTransfers(); err != nil {
		return err
	}
	m.emitAll()
	return nil
}

func (m *Manager) runUpload(rec storage.TransferRecord) {
	m.uploadSem <- struct{}{}
	defer func() { <-m.uploadSem }()

	ctx, cancel := m.registerCancel(rec.ID)
	defer m.unregisterCancel(rec.ID, cancel)

	client, err := m.clientForAccount(rec.AccountID)
	if err != nil {
		m.finishTransfer(rec, "failed", err.Error(), false)
		return
	}

	rec.Status = "running"
	_ = m.store.UpsertTransfer(rec)
	m.emitSingle(rec)

	lastEmit := time.Now()
	lastBytes := int64(0)
	res, err := client.UploadFile(ctx, rec.DriveID, rec.ParentID, rec.LocalPath, config.DefaultChunkSizeBytes, "keep_both", func(done, total int64) {
		now := time.Now()
		elapsed := now.Sub(lastEmit).Seconds()
		if elapsed >= 0.35 || done >= total {
			if elapsed > 0 {
				rec.SpeedBps = int64(float64(done-lastBytes) / elapsed)
			}
			rec.DoneBytes = done
			rec.TotalBytes = total
			lastEmit = now
			lastBytes = done
			_ = m.store.UpsertTransfer(rec)
			m.emitSingle(rec)
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			m.finishTransfer(rec, "cancelled", "使用者已取消傳輸", false)
		} else {
			m.finishTransfer(rec, "failed", err.Error(), false)
		}
		return
	}
	rec.FileID = res.FileID
	rec.DoneBytes = rec.TotalBytes
	rec.SpeedBps = 0
	m.finishTransfer(rec, "completed", "", res.InstantHit)
}

func (m *Manager) runDownload(rec storage.TransferRecord) {
	m.downloadSem <- struct{}{}
	defer func() { <-m.downloadSem }()

	ctx, cancel := m.registerCancel(rec.ID)
	defer m.unregisterCancel(rec.ID, cancel)

	client, err := m.clientForAccount(rec.AccountID)
	if err != nil {
		m.finishTransfer(rec, "failed", err.Error(), false)
		return
	}

	rec.Status = "running"
	_ = m.store.UpsertTransfer(rec)
	m.emitSingle(rec)

	lastEmit := time.Now()
	lastBytes := int64(0)
	err = client.DownloadFile(ctx, rec.FileID, rec.LocalPath, func(done, total int64) {
		now := time.Now()
		elapsed := now.Sub(lastEmit).Seconds()
		if elapsed >= 0.35 || (total > 0 && done >= total) {
			if elapsed > 0 {
				rec.SpeedBps = int64(float64(done-lastBytes) / elapsed)
			}
			rec.DoneBytes = done
			if total > 0 {
				rec.TotalBytes = total
			}
			lastEmit = now
			lastBytes = done
			_ = m.store.UpsertTransfer(rec)
			m.emitSingle(rec)
		}
	})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			m.finishTransfer(rec, "cancelled", "使用者已取消下載", false)
		} else {
			m.finishTransfer(rec, "failed", err.Error(), false)
		}
		return
	}
	rec.DoneBytes = rec.TotalBytes
	rec.SpeedBps = 0
	m.finishTransfer(rec, "completed", "", false)
}

func (m *Manager) finishTransfer(rec storage.TransferRecord, status, errMsg string, instant bool) {
	rec.Status = status
	rec.ErrorMessage = errMsg
	rec.InstantHit = instant
	rec.SpeedBps = 0
	_ = m.store.UpsertTransfer(rec)
	m.emitSingle(rec)
	m.emitAll()
	if m.sink != nil && status == "completed" {
		verb := "下載完成"
		if rec.Direction == "upload" {
			verb = "上傳完成"
			if instant {
				verb = "秒傳完成"
			}
		}
		m.sink.OnNotify("MyCloud "+verb, rec.FileName)
	}
}

func (m *Manager) registerCancel(id string) (context.Context, context.CancelFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	base := m.rootCtx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithCancel(base)
	m.cancels[id] = cancel
	return ctx, cancel
}

func (m *Manager) unregisterCancel(id string, cancel context.CancelFunc) {
	cancel()
	m.mu.Lock()
	delete(m.cancels, id)
	m.mu.Unlock()
}

func (m *Manager) clientForAccount(accountID string) (*api.Client, error) {
	acc, err := m.store.GetAccount(accountID)
	if err != nil || acc == nil {
		return nil, errors.New("找不到對應帳號")
	}
	key, err := m.creds.Get(acc.ID)
	if err != nil || strings.TrimSpace(key) == "" {
		return nil, errors.New("找不到帳號憑證，請重新登入")
	}
	return api.NewClient(acc.ServerURL, key), nil
}

func (m *Manager) emitSingle(rec storage.TransferRecord) {
	if m.sink != nil {
		m.sink.OnTransferUpdated(rec)
	}
}

func (m *Manager) emitAll() {
	if m.sink == nil {
		return
	}
	if list, err := m.store.ListTransfers(100); err == nil {
		m.sink.OnTransfersChanged(list)
	}
}

func resolveUniqueDestPath(path string) string {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return path
}
