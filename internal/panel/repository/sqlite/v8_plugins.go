package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/database"
)

func init() {
	panelMigrations = append(panelMigrations, database.Migration{
		Version: 10,
		Name:    "v21_panel_plugin_system",
		SQL: `
CREATE TABLE IF NOT EXISTS plugins (
	id TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	config_json TEXT NOT NULL DEFAULT '{}',
	approved_capabilities_json TEXT NOT NULL DEFAULT '[]',
	last_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_kv (
	plugin_id TEXT NOT NULL,
	key TEXT NOT NULL,
	value_json TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (plugin_id, key)
);
CREATE INDEX IF NOT EXISTS idx_plugin_kv_plugin ON plugin_kv(plugin_id);
`,
	})
}

func (s *Store) GetPluginRecord(ctx context.Context, pluginID string) (*domain.PluginRecord, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, enabled, config_json, approved_capabilities_json, last_error, updated_at
		FROM plugins WHERE id = ?`, strings.TrimSpace(pluginID))
	var rec domain.PluginRecord
	var enabledInt int
	var capsJSON, updatedStr string
	if err := row.Scan(&rec.ID, &enabledInt, &rec.ConfigJSON, &capsJSON, &rec.LastError, &updatedStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	rec.Enabled = enabledInt != 0
	rec.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
	if capsJSON != "" {
		_ = json.Unmarshal([]byte(capsJSON), &rec.ApprovedCapabilities)
	}
	if rec.ApprovedCapabilities == nil {
		rec.ApprovedCapabilities = []string{}
	}
	return &rec, nil
}

func (s *Store) ListPluginRecords(ctx context.Context) ([]domain.PluginRecord, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, enabled, config_json, approved_capabilities_json, last_error, updated_at
		FROM plugins ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.PluginRecord, 0)
	for rows.Next() {
		var rec domain.PluginRecord
		var enabledInt int
		var capsJSON, updatedStr string
		if err := rows.Scan(&rec.ID, &enabledInt, &rec.ConfigJSON, &capsJSON, &rec.LastError, &updatedStr); err != nil {
			return nil, err
		}
		rec.Enabled = enabledInt != 0
		rec.UpdatedAt, _ = time.Parse(time.RFC3339, updatedStr)
		if capsJSON != "" {
			_ = json.Unmarshal([]byte(capsJSON), &rec.ApprovedCapabilities)
		}
		if rec.ApprovedCapabilities == nil {
			rec.ApprovedCapabilities = []string{}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) UpsertPluginRecord(ctx context.Context, rec *domain.PluginRecord) error {
	if rec == nil || strings.TrimSpace(rec.ID) == "" {
		return errors.New("插件 ID 不可為空")
	}
	now := rec.UpdatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cfgJSON := strings.TrimSpace(rec.ConfigJSON)
	if cfgJSON == "" {
		cfgJSON = "{}"
	}
	caps := rec.ApprovedCapabilities
	if caps == nil {
		caps = []string{}
	}
	capsBytes, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	enabledInt := 0
	if rec.Enabled {
		enabledInt = 1
	}
	_, err = s.db.SQL.ExecContext(ctx, `
		INSERT INTO plugins (id, enabled, config_json, approved_capabilities_json, last_error, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			enabled = excluded.enabled,
			config_json = excluded.config_json,
			approved_capabilities_json = excluded.approved_capabilities_json,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		strings.TrimSpace(rec.ID), enabledInt, cfgJSON, string(capsBytes), rec.LastError, now.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) DeletePluginRecord(ctx context.Context, pluginID string) error {
	id := strings.TrimSpace(pluginID)
	tx, err := s.db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM plugin_kv WHERE plugin_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM plugins WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetPluginKV(ctx context.Context, pluginID, key string) (string, bool, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT value_json FROM plugin_kv WHERE plugin_id = ? AND key = ?`,
		strings.TrimSpace(pluginID), strings.TrimSpace(key))
	var val string
	if err := row.Scan(&val); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, err
	}
	return val, true, nil
}

func (s *Store) SetPluginKV(ctx context.Context, pluginID, key, valueJSON string) error {
	id := strings.TrimSpace(pluginID)
	k := strings.TrimSpace(key)
	if id == "" || k == "" {
		return errors.New("plugin_id 與 key 不可為空")
	}
	if strings.TrimSpace(valueJSON) == "" {
		valueJSON = "null"
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO plugin_kv (plugin_id, key, value_json, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(plugin_id, key) DO UPDATE SET
			value_json = excluded.value_json,
			updated_at = excluded.updated_at`,
		id, k, valueJSON, time.Now().UTC().Format(time.RFC3339))
	return err
}

func (s *Store) DeletePluginKV(ctx context.Context, pluginID, key string) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		DELETE FROM plugin_kv WHERE plugin_id = ? AND key = ?`,
		strings.TrimSpace(pluginID), strings.TrimSpace(key))
	return err
}
