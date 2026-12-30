package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

// Dialect 定義資料庫方言類型，讓未來擴充 PostgreSQL 時能共用抽象層。
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// Migration 描述單一資料庫結構遷移版本。
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// DB 封裝 sql.DB 並提供方言資訊與統一交易介面。
type DB struct {
	SQL     *sql.DB
	Dialect Dialect
}

// OpenSQLite 以 Pure Go 驅動開啟 SQLite 資料庫並套用 WAL 與 Busy Timeout 最佳實踐。
func OpenSQLite(dbPath string, busyTimeoutMS int) (*DB, error) {
	if dbPath != ":memory:" {
		dir := filepath.Dir(dbPath)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("建立資料庫目錄失敗 (%s): %w", dir, err)
		}
	}

	if busyTimeoutMS <= 0 {
		busyTimeoutMS = 5000
	}

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(%d)&_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)",
		filepath.ToSlash(dbPath), busyTimeoutMS)

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("開啟 SQLite 資料庫失敗: %w", err)
	}

	// SQLite 寫入為單執行緒序列化，限制單一連線可避免高並行下產生 SQLITE_BUSY 競爭。
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	sqlDB.SetConnMaxLifetime(0)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("SQLite 連線測試失敗: %w", err)
	}

	return &DB{
		SQL:     sqlDB,
		Dialect: DialectSQLite,
	}, nil
}

// Close 關閉底層資料庫連線。
func (d *DB) Close() error {
	if d == nil || d.SQL == nil {
		return nil
	}
	return d.SQL.Close()
}

// WithTx 在單一資料庫交易中執行 fn；若發生錯誤自動 Rollback。
func (d *DB) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("開始資料庫交易失敗: %w", err)
	}

	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交資料庫交易失敗: %w", err)
	}
	return nil
}

// Migrate 依版本順序執行尚未套用的 Migration，並記錄於 schema_migrations 表。
func (d *DB) Migrate(ctx context.Context, migrations []Migration) error {
	const createTableSQL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	applied_at TEXT NOT NULL
);`

	if _, err := d.SQL.ExecContext(ctx, createTableSQL); err != nil {
		return fmt.Errorf("建立 schema_migrations 資料表失敗: %w", err)
	}

	sorted := make([]Migration, len(migrations))
	copy(sorted, migrations)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Version < sorted[j].Version
	})

	for _, m := range sorted {
		var exists int
		err := d.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.Version).Scan(&exists)
		if err != nil {
			return fmt.Errorf("檢查遷移版本 %d 失敗: %w", m.Version, err)
		}
		if exists > 0 {
			continue
		}

		err = d.WithTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
				return fmt.Errorf("執行遷移 %d (%s) 失敗: %w", m.Version, m.Name, err)
			}
			_, err := tx.ExecContext(ctx,
				`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
				m.Version, m.Name, time.Now().UTC().Format(time.RFC3339))
			return err
		})
		if err != nil {
			return err
		}
	}

	return nil
}
