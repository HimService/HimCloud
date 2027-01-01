package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{
		Version: 8,
		Name:    "v20_phase1_redeem_integrity_quota_alerts",
		SQL: `
CREATE TABLE IF NOT EXISTS redeem_codes (
	id TEXT PRIMARY KEY,
	code TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL,
	bonus_gb INTEGER NOT NULL DEFAULT 0,
	plan_id TEXT NOT NULL DEFAULT '',
	max_uses INTEGER NOT NULL DEFAULT 1,
	used_count INTEGER NOT NULL DEFAULT 0,
	note TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT,
	revoked INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_redeem_codes_code ON redeem_codes(code);

CREATE TABLE IF NOT EXISTS redeem_records (
	id TEXT PRIMARY KEY,
	redeem_code_id TEXT NOT NULL,
	user_id TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	redeemed_at TEXT NOT NULL,
	UNIQUE(redeem_code_id, user_id),
	FOREIGN KEY (redeem_code_id) REFERENCES redeem_codes(id) ON DELETE CASCADE,
	FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS integrity_runs (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	dry_run INTEGER NOT NULL DEFAULT 0,
	checked_count INTEGER NOT NULL DEFAULT 0,
	corrupted_count INTEGER NOT NULL DEFAULT 0,
	orphans_found INTEGER NOT NULL DEFAULT 0,
	orphans_deleted INTEGER NOT NULL DEFAULT 0,
	freed_bytes INTEGER NOT NULL DEFAULT 0,
	detail TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_integrity_runs_started ON integrity_runs(started_at DESC);

CREATE TABLE IF NOT EXISTS quota_alert_logs (
	drive_id TEXT NOT NULL,
	level TEXT NOT NULL,
	period_key TEXT NOT NULL,
	sent_at TEXT NOT NULL,
	PRIMARY KEY (drive_id, level, period_key)
);
`,
	})
}

// --- Redeem Codes ---

func (s *Store) CreateRedeemCode(ctx context.Context, rc *domain.RedeemCode) error {
	now := rc.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var exp sql.NullString
	if rc.ExpiresAt != nil {
		exp = sql.NullString{String: rc.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO redeem_codes (id, code, kind, bonus_gb, plan_id, max_uses, used_count, benefit_days, note, created_by, expires_at, revoked, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rc.ID, strings.ToUpper(strings.TrimSpace(rc.Code)), rc.Kind, rc.BonusGB, rc.PlanID,
		rc.MaxUses, rc.UsedCount, rc.BenefitDays, rc.Note, rc.CreatedBy, exp, boolToInt(rc.Revoked), now.UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) ListRedeemCodes(ctx context.Context) ([]domain.RedeemCode, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, code, kind, bonus_gb, plan_id, max_uses, used_count, benefit_days, note, created_by, expires_at, revoked, created_at
		FROM redeem_codes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.RedeemCode, 0)
	for rows.Next() {
		rc, err := scanRedeemCode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rc)
	}
	return out, rows.Err()
}

func (s *Store) RevokeRedeemCode(ctx context.Context, id string) error {
	res, err := s.db.SQL.ExecContext(ctx, `UPDATE redeem_codes SET revoked = 1 WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ConsumeRedeemCode 於單一交易內原子性檢查有效性、防單一帳號重複兌換並遞增使用次數，並回傳建立的兌換紀錄 ID。
func (s *Store) ConsumeRedeemCode(ctx context.Context, code, userID string, now time.Time) (*domain.RedeemCode, string, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	nowStr := now.UTC().Format(time.RFC3339)
	var consumed *domain.RedeemCode
	recordID := uuid.NewString()

	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
			SELECT id, code, kind, bonus_gb, plan_id, max_uses, used_count, benefit_days, note, created_by, expires_at, revoked, created_at
			FROM redeem_codes WHERE code = ?`, norm)
		rc, err := scanRedeemCode(row)
		if err != nil {
			return domain.ErrNotFound
		}
		if rc.Revoked {
			return errors.New("此兌換碼已被撤銷")
		}
		if rc.ExpiresAt != nil && now.After(*rc.ExpiresAt) {
			return errors.New("此兌換碼已過期")
		}
		if rc.MaxUses > 0 && rc.UsedCount >= rc.MaxUses {
			return errors.New("此兌換碼已達使用次數上限")
		}

		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM redeem_records WHERE redeem_code_id = ? AND user_id = ?`, rc.ID, userID).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return errors.New("您已經兌換過此序號")
		}

		res, err := tx.ExecContext(ctx, `
			UPDATE redeem_codes
			SET used_count = used_count + 1
			WHERE id = ? AND revoked = 0 AND (max_uses <= 0 OR used_count < max_uses)`, rc.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("此兌換碼已無法使用")
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO redeem_records (id, redeem_code_id, code, user_id, kind, bonus_gb, plan_id, benefit_days, detail, redeemed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, rc.ID, rc.Code, userID, rc.Kind, rc.BonusGB, rc.PlanID, rc.BenefitDays, rc.Kind, nowStr); err != nil {
			return err
		}
		rc.UsedCount++
		consumed = rc
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	return consumed, recordID, nil
}

func scanRedeemCode(sc scanner) (*domain.RedeemCode, error) {
	var rc domain.RedeemCode
	var exp sql.NullString
	var revoked int
	var createdAt string
	if err := sc.Scan(&rc.ID, &rc.Code, &rc.Kind, &rc.BonusGB, &rc.PlanID, &rc.MaxUses, &rc.UsedCount, &rc.BenefitDays, &rc.Note, &rc.CreatedBy, &exp, &revoked, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	rc.Revoked = revoked != 0
	if exp.Valid && exp.String != "" {
		if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
			rc.ExpiresAt = &t
		}
	}
	rc.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	return &rc, nil
}

// --- Integrity Scrubbing & Orphan GC ---

func (s *Store) ListNodeObjectRefs(ctx context.Context, nodeID string, limit int) ([]domain.NodeObjectRef, error) {
	if limit <= 0 {
		limit = 5000
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT f.id, f.drive_id, f.name, f.object_id, f.sha256, f.size_bytes
		FROM files f
		INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.node_id = ? AND f.is_dir = 0 AND f.object_id != '' AND f.sha256 != ''
		ORDER BY f.updated_at DESC
		LIMIT ?`, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.NodeObjectRef, 0)
	for rows.Next() {
		var r domain.NodeObjectRef
		if err := rows.Scan(&r.FileID, &r.DriveID, &r.FileName, &r.ObjectID, &r.SHA256, &r.SizeBytes); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) ListAllReferencedObjectIDsByNode(ctx context.Context, nodeID string) (map[string]struct{}, error) {
	refs := make(map[string]struct{})
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT DISTINCT f.object_id
		FROM files f
		INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.node_id = ? AND f.object_id != ''
		UNION
		SELECT DISTINCT fv.object_id
		FROM file_versions fv
		INNER JOIN files f ON f.id = fv.file_id
		INNER JOIN drives d ON d.id = f.drive_id
		WHERE d.node_id = ? AND fv.object_id != ''`, nodeID, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var oid string
		if err := rows.Scan(&oid); err != nil {
			return nil, err
		}
		refs[oid] = struct{}{}
	}
	return refs, rows.Err()
}

func (s *Store) CreateIntegrityRun(ctx context.Context, run *domain.IntegrityRun) error {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO integrity_runs (id, node_id, kind, dry_run, checked_count, corrupted_count, orphans_found, orphans_deleted, freed_bytes, detail, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.NodeID, run.Kind, boolToInt(run.DryRun), run.CheckedCount, run.CorruptedCount,
		run.OrphansFound, run.OrphansDeleted, run.FreedBytes, run.Detail,
		run.StartedAt.UTC().Format(time.RFC3339), run.FinishedAt.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) ListIntegrityRuns(ctx context.Context, limit int) ([]domain.IntegrityRun, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, node_id, kind, dry_run, checked_count, corrupted_count, orphans_found, orphans_deleted, freed_bytes, detail, started_at, finished_at
		FROM integrity_runs ORDER BY started_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.IntegrityRun, 0)
	for rows.Next() {
		var r domain.IntegrityRun
		var dry int
		var st, ft string
		if err := rows.Scan(&r.ID, &r.NodeID, &r.Kind, &dry, &r.CheckedCount, &r.CorruptedCount, &r.OrphansFound, &r.OrphansDeleted, &r.FreedBytes, &r.Detail, &st, &ft); err != nil {
			return nil, err
		}
		r.DryRun = dry != 0
		r.StartedAt, _ = time.Parse(time.RFC3339, st)
		r.FinishedAt, _ = time.Parse(time.RFC3339, ft)
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Quota Alert Deduplication ---

func (s *Store) HasQuotaAlertSent(ctx context.Context, driveID, level, periodKey string) (bool, error) {
	var c int
	err := s.db.SQL.QueryRowContext(ctx, `SELECT COUNT(1) FROM quota_alert_logs WHERE drive_id = ? AND level = ? AND period_key = ?`, driveID, level, periodKey).Scan(&c)
	return c > 0, err
}

func (s *Store) RecordQuotaAlertSent(ctx context.Context, driveID, level, periodKey string, sentAt time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT OR IGNORE INTO quota_alert_logs (drive_id, level, period_key, sent_at) VALUES (?, ?, ?, ?)`,
		driveID, level, periodKey, sentAt.UTC().Format(time.RFC3339))
	return err
}
