package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
)

// DriverFactory 允許外部部署透過註冊純 Go PostgreSQL 驅動（例如 pgx/v5/stdlib）啟用多 Panel 高可用模式。
type DriverFactory func(ctx context.Context, db *sql.DB) (domain.FullStore, error)

var (
	regMu       sync.RWMutex
	regDriver   string
	regFactory  DriverFactory
)

// RegisterDriver 註冊 PostgreSQL database/sql 驅動名稱與 Store 建構函式，保持核心執行檔零 CGO 與最小依賴。
func RegisterDriver(sqlDriverName string, factory DriverFactory) {
	regMu.Lock()
	defer regMu.Unlock()
	regDriver = strings.TrimSpace(sqlDriverName)
	regFactory = factory
}

// ValidateDSN 檢查 PostgreSQL 連線字串格式。
func ValidateDSN(dsn string) error {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return errors.New("DATABASE_DRIVER=postgres 必須提供有效的 DATABASE_DSN")
	}
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") && !strings.Contains(dsn, "host=") {
		return errors.New("DATABASE_DSN 格式不正確，應為 postgres://... 或 libpq key=value 格式")
	}
	return nil
}

// Open 開啟並驗證 PostgreSQL 連線池；若尚未連結第三方 SQL 驅動則回傳清楚的啟用指引。
func Open(ctx context.Context, dsn string) (domain.FullStore, error) {
	if err := ValidateDSN(dsn); err != nil {
		return nil, err
	}
	regMu.RLock()
	drv := regDriver
	factory := regFactory
	regMu.RUnlock()
	if drv == "" || factory == nil {
		return nil, errors.New("PostgreSQL 驅動介面已就緒，請於編譯期引入 pgx/v5/stdlib 並呼叫 postgres.RegisterDriver 啟用，或改用 DATABASE_DRIVER=sqlite")
	}
	db, err := sql.Open(drv, dsn)
	if err != nil {
		return nil, fmt.Errorf("開啟 PostgreSQL 連線失敗: %w", err)
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("無法連線至 PostgreSQL 伺服器: %w", err)
	}
	return factory(ctx, db)
}
