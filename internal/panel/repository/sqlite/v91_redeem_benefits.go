package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{
		Version: 13,
		Name:    "redeem_benefits_and_history",
		SQL: `
ALTER TABLE redeem_codes ADD COLUMN benefit_days INTEGER NOT NULL DEFAULT 0;

ALTER TABLE redeem_records ADD COLUMN code TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN bonus_gb INTEGER NOT NULL DEFAULT 0;
ALTER TABLE redeem_records ADD COLUMN target_drive_id TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN target_drive_name TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN plan_id TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN plan_name TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN previous_plan_id TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_records ADD COLUMN previous_storage_limit_gb INTEGER NOT NULL DEFAULT 0;
ALTER TABLE redeem_records ADD COLUMN benefit_days INTEGER NOT NULL DEFAULT 0;
ALTER TABLE redeem_records ADD COLUMN benefit_expires_at TEXT;
ALTER TABLE redeem_records ADD COLUMN reverted_at TEXT;

CREATE INDEX IF NOT EXISTS idx_redeem_records_user_redeemed ON redeem_records(user_id, redeemed_at DESC);
CREATE INDEX IF NOT EXISTS idx_redeem_records_benefit_exp ON redeem_records(benefit_expires_at, reverted_at);
`,
	})
}

// GetRedeemCodeByCode 依代碼查詢兌換碼（不消耗使用次數，供兌換前參數與硬碟預檢）。
func (s *Store) GetRedeemCodeByCode(ctx context.Context, code string) (*domain.RedeemCode, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, code, kind, bonus_gb, plan_id, max_uses, used_count, benefit_days, note, created_by, expires_at, revoked, created_at
		FROM redeem_codes WHERE code = ?`, norm)
	return scanRedeemCode(row)
}

// UpdateRedeemRecordDetails 於套用兌換結果後，補寫完整的目標硬碟、方案、原方案與權益到期日資訊。
func (s *Store) UpdateRedeemRecordDetails(ctx context.Context, rec *domain.RedeemRecord) error {
	var exp sql.NullString
	if rec.BenefitExpiresAt != nil {
		exp = sql.NullString{String: rec.BenefitExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE redeem_records
		SET code = ?, kind = ?, bonus_gb = ?, target_drive_id = ?, target_drive_name = ?,
		    plan_id = ?, plan_name = ?, previous_plan_id = ?, previous_storage_limit_gb = ?,
		    benefit_days = ?, benefit_expires_at = ?, detail = ?
		WHERE id = ?`,
		rec.Code, rec.Kind, rec.BonusGB, rec.TargetDriveID, rec.TargetDriveName,
		rec.PlanID, rec.PlanName, rec.PreviousPlanID, rec.PreviousStorageLimitGB,
		rec.BenefitDays, exp, rec.Detail, rec.ID)
	return err
}

const redeemRecordSelectSQL = `
SELECT r.id, r.redeem_code_id,
       COALESCE(NULLIF(r.code, ''), COALESCE(c.code, '')) AS code,
       r.user_id, COALESCE(u.username, '') AS username,
       COALESCE(NULLIF(r.kind, ''), COALESCE(c.kind, '')) AS kind,
       CASE WHEN r.bonus_gb > 0 THEN r.bonus_gb ELSE COALESCE(c.bonus_gb, 0) END AS bonus_gb,
       r.target_drive_id, r.target_drive_name,
       COALESCE(NULLIF(r.plan_id, ''), COALESCE(c.plan_id, '')) AS plan_id,
       r.plan_name, r.previous_plan_id, r.previous_storage_limit_gb,
       r.benefit_days, r.benefit_expires_at, r.reverted_at, r.detail, r.redeemed_at
FROM redeem_records r
LEFT JOIN redeem_codes c ON c.id = r.redeem_code_id
LEFT JOIN users u ON u.id = r.user_id
`

// ListRedeemRecordsByUser 列出單一使用者的所有兌換明細（最新在前）。
func (s *Store) ListRedeemRecordsByUser(ctx context.Context, userID string) ([]domain.RedeemRecord, error) {
	rows, err := s.db.SQL.QueryContext(ctx, redeemRecordSelectSQL+`
		WHERE r.user_id = ?
		ORDER BY r.redeemed_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRedeemRecordRows(rows)
}

// ListAllRedeemRecords 列出全站兌換明細（供管理員查核，最新在前）。
func (s *Store) ListAllRedeemRecords(ctx context.Context, limit int) ([]domain.RedeemRecord, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.SQL.QueryContext(ctx, redeemRecordSelectSQL+`
		ORDER BY r.redeemed_at DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRedeemRecordRows(rows)
}

// ListExpiredUnrevertedRedeemRecords 列出所有限時權益已到期且尚未收回的兌換紀錄。
func (s *Store) ListExpiredUnrevertedRedeemRecords(ctx context.Context, now time.Time) ([]domain.RedeemRecord, error) {
	nowStr := now.UTC().Format(time.RFC3339)
	rows, err := s.db.SQL.QueryContext(ctx, redeemRecordSelectSQL+`
		WHERE r.benefit_expires_at IS NOT NULL
		  AND r.benefit_expires_at != ''
		  AND r.benefit_expires_at <= ?
		  AND (r.reverted_at IS NULL OR r.reverted_at = '')
		ORDER BY r.benefit_expires_at ASC`, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRedeemRecordRows(rows)
}

// MarkRedeemRecordReverted 標記指定兌換紀錄已完成到期收回。
func (s *Store) MarkRedeemRecordReverted(ctx context.Context, recordID string, revertedAt time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE redeem_records SET reverted_at = ? WHERE id = ? AND (reverted_at IS NULL OR reverted_at = '')`,
		revertedAt.UTC().Format(time.RFC3339), recordID)
	return err
}

func scanRedeemRecordRows(rows *sql.Rows) ([]domain.RedeemRecord, error) {
	out := make([]domain.RedeemRecord, 0)
	for rows.Next() {
		var rec domain.RedeemRecord
		var exp, rev sql.NullString
		var redeemedAt string
		if err := rows.Scan(
			&rec.ID, &rec.RedeemCodeID, &rec.Code, &rec.UserID, &rec.Username,
			&rec.Kind, &rec.BonusGB, &rec.TargetDriveID, &rec.TargetDriveName,
			&rec.PlanID, &rec.PlanName, &rec.PreviousPlanID, &rec.PreviousStorageLimitGB,
			&rec.BenefitDays, &exp, &rev, &rec.Detail, &redeemedAt,
		); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			return nil, err
		}
		if exp.Valid && exp.String != "" {
			if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
				rec.BenefitExpiresAt = &t
			}
		}
		if rev.Valid && rev.String != "" {
			if t, err := time.Parse(time.RFC3339, rev.String); err == nil {
				rec.RevertedAt = &t
			}
		}
		rec.RedeemedAt, _ = time.Parse(time.RFC3339, redeemedAt)
		out = append(out, rec)
	}
	return out, rows.Err()
}
