package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// driveUsageSnapshot 代表從真實資料表聚合計算出的硬碟四項容量快照，
// 作為硬碟配額與 UI 顯示的單一真實來源（Single Source of Truth），避免增量加減產生長期漂移。
type driveUsageSnapshot struct {
	UsedBytes     int64
	ReservedBytes int64
	TrashBytes    int64
	VersionBytes  int64
}

// recalculateDriveUsageTx 在交易內從 files、file_versions 與 quota_reservations
// 重新彙總指定硬碟的實際用量並同步回寫 drives 資料表。
func recalculateDriveUsageTx(ctx context.Context, tx *sql.Tx, driveID string) (driveUsageSnapshot, error) {
	var snap driveUsageSnapshot
	if strings.TrimSpace(driveID) == "" {
		return snap, nil
	}

	// 1. 計算正常檔案（非目錄、非垃圾桶）與垃圾桶檔案總大小
	if err := tx.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN is_trashed = 0 THEN size_bytes ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN is_trashed = 1 THEN size_bytes ELSE 0 END), 0)
		FROM files
		WHERE drive_id = ? AND is_dir = 0`, driveID).Scan(&snap.UsedBytes, &snap.TrashBytes); err != nil {
		return snap, fmt.Errorf("彙總硬碟檔案大小失敗: %w", err)
	}

	// 2. 計算歷史版本總大小
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(fv.size_bytes), 0)
		FROM file_versions fv
		INNER JOIN files f ON f.id = fv.file_id
		WHERE f.drive_id = ?`, driveID).Scan(&snap.VersionBytes); err != nil {
		return snap, fmt.Errorf("彙總硬碟歷史版本大小失敗: %w", err)
	}

	// 3. 計算進行中上傳的預留空間總大小
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(reserved_bytes), 0)
		FROM quota_reservations
		WHERE drive_id = ?`, driveID).Scan(&snap.ReservedBytes); err != nil {
		return snap, fmt.Errorf("彙總硬碟預留空間失敗: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `
		UPDATE drives
		SET used_bytes = ?, reserved_bytes = ?, trash_bytes = ?, version_bytes = ?, updated_at = ?
		WHERE id = ?`,
		snap.UsedBytes, snap.ReservedBytes, snap.TrashBytes, snap.VersionBytes, now, driveID); err != nil {
		return snap, fmt.Errorf("更新硬碟容量快取失敗: %w", err)
	}

	return snap, nil
}

// collectSubtreeFileIDsTx 使用遞迴 CTE 取得目標節點及其所有子孫節點 ID，
// 確保資料夾移至垃圾桶、還原或永久刪除時，底下的所有檔案容量都能正確同步。
func collectSubtreeFileIDsTx(ctx context.Context, tx *sql.Tx, driveID, rootID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH RECURSIVE subtree(id) AS (
			SELECT id FROM files WHERE id = ? AND drive_id = ?
			UNION ALL
			SELECT f.id FROM files f
			INNER JOIN subtree st ON f.parent_id = st.id
			WHERE f.drive_id = ?
		)
		SELECT id FROM subtree`, rootID, driveID, driveID)
	if err != nil {
		return nil, fmt.Errorf("展開資料夾子樹失敗: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0, 8)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ReconcileDriveUsage 重新計算並修正單一硬碟的已用、預留、垃圾桶與歷史版本容量。
func (s *Store) ReconcileDriveUsage(ctx context.Context, driveID string) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := recalculateDriveUsageTx(ctx, tx, driveID)
		return err
	})
}

// ReconcileAllDriveUsage 重新計算並修正系統內所有硬碟的容量統計，
// 供系統啟動與背景排程自動修復任何歷史或異常造成的容量偏差。
func (s *Store) ReconcileAllDriveUsage(ctx context.Context) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id FROM drives`)
		if err != nil {
			return fmt.Errorf("查詢硬碟清單失敗: %w", err)
		}
		driveIDs := make([]string, 0)
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return err
			}
			driveIDs = append(driveIDs, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		for _, driveID := range driveIDs {
			if _, err := recalculateDriveUsageTx(ctx, tx, driveID); err != nil {
				return err
			}
		}
		return nil
	})
}
