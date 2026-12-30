package logging

import (
	"archive/zip"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	maxLogFileSizeBytes = 5 * 1024 * 1024 // 單檔日誌上限 5 MiB，超過自動輪替
	activeLogFileName   = "mycloud-desktop.log"
)

var (
	// 遮蔽 API Key 與 Bearer Token，避免匯出診斷日誌時外洩憑證。
	secretPattern = regexp.MustCompile(`(?i)(mc_[a-zA-Z0-9]{8,}|bearer\s+[a-zA-Z0-9\.\-_]+|token=[a-zA-Z0-9\.\-_]+)`)
)

// Manager 管理本地輪替日誌與診斷匯出。
type Manager struct {
	mu     sync.Mutex
	logDir string
	file   *os.File
	logger *slog.Logger
	level  *slog.LevelVar
}

// New 建立結構化日誌管理器，同時輸出至檔案與標準錯誤。
func New(logDir, levelName string) (*Manager, error) {
	if err := os.MkdirAll(logDir, 0o750); err != nil {
		return nil, err
	}
	m := &Manager{
		logDir: logDir,
		level:  new(slog.LevelVar),
	}
	m.SetLevel(levelName)
	if err := m.openOrRotateLocked(); err != nil {
		return nil, err
	}
	return m, nil
}

// Logger 回傳 slog.Logger 供各模組注入使用。
func (m *Manager) Logger() *slog.Logger {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.logger
}

// SetLevel 動態切換日誌等級（debug / info / warn / error）。
func (m *Manager) SetLevel(levelName string) {
	switch strings.ToLower(strings.TrimSpace(levelName)) {
	case "debug":
		m.level.Set(slog.LevelDebug)
	case "warn", "warning":
		m.level.Set(slog.LevelWarn)
	case "error":
		m.level.Set(slog.LevelError)
	default:
		m.level.Set(slog.LevelInfo)
	}
}

// Close 關閉底層日誌檔案。
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.file != nil {
		err := m.file.Close()
		m.file = nil
		return err
	}
	return nil
}

// ExportDiagnostics 將日誌目錄下的日誌檔遮蔽敏感資訊後打包為 ZIP，回傳產出路徑。
func (m *Manager) ExportDiagnostics(destDir string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.MkdirAll(destDir, 0o750); err != nil {
		return "", err
	}
	zipName := fmt.Sprintf("mycloud-desktop-diagnostics-%s.zip", time.Now().Format("20060102-150405"))
	zipPath := filepath.Join(destDir, zipName)
	out, err := os.Create(zipPath)
	if err != nil {
		return "", err
	}
	defer out.Close()

	zw := zip.NewWriter(out)
	defer zw.Close()

	entries, err := os.ReadDir(m.logDir)
	if err != nil {
		return "", err
	}
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".log") {
			continue
		}
		raw, rErr := os.ReadFile(filepath.Join(m.logDir, ent.Name()))
		if rErr != nil {
			continue
		}
		sanitized := secretPattern.ReplaceAllString(string(raw), "[REDACTED]")
		w, wErr := zw.Create(ent.Name())
		if wErr != nil {
			continue
		}
		_, _ = io.WriteString(w, sanitized)
	}
	return zipPath, nil
}

func (m *Manager) openOrRotateLocked() error {
	logPath := filepath.Join(m.logDir, activeLogFileName)
	if info, err := os.Stat(logPath); err == nil && info.Size() >= maxLogFileSizeBytes {
		backup := filepath.Join(m.logDir, fmt.Sprintf("mycloud-desktop-%s.log", time.Now().Format("20060102-150405")))
		_ = os.Rename(logPath, backup)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	m.file = f
	handler := slog.NewTextHandler(io.MultiWriter(f, os.Stderr), &slog.HandlerOptions{
		Level: m.level,
	})
	m.logger = slog.New(handler)
	return nil
}
