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
		Version: 14,
		Name:    "application_api_keys",
		SQL: `
CREATE TABLE IF NOT EXISTS application_api_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	prefix TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	scopes_json TEXT NOT NULL DEFAULT '[]',
	allowed_ips_json TEXT NOT NULL DEFAULT '[]',
	is_active INTEGER NOT NULL DEFAULT 1,
	created_by TEXT NOT NULL DEFAULT '',
	expires_at TEXT,
	last_used_at TEXT,
	last_used_ip TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_application_api_keys_created ON application_api_keys(created_at DESC);
`,
	})
}

func (s *Store) CreateApplicationAPIKey(ctx context.Context, k *domain.ApplicationAPIKey) error {
	now := time.Now().UTC()
	if k.CreatedAt.IsZero() {
		k.CreatedAt = now
	}
	if k.UpdatedAt.IsZero() {
		k.UpdatedAt = now
	}
	scopesJSON, _ := json.Marshal(nonNilSlice(k.Scopes))
	ipsJSON, _ := json.Marshal(nonNilSlice(k.AllowedIPs))
	var exp sql.NullString
	if k.ExpiresAt != nil {
		exp = sql.NullString{String: k.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	_, err := s.db.SQL.ExecContext(ctx, `
		INSERT INTO application_api_keys (
			id, name, description, prefix, key_hash, scopes_json, allowed_ips_json,
			is_active, created_by, expires_at, last_used_at, last_used_ip, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, '', ?, ?)`,
		k.ID, strings.TrimSpace(k.Name), strings.TrimSpace(k.Description), k.Prefix, k.KeyHash,
		string(scopesJSON), string(ipsJSON), boolToInt(k.IsActive), k.CreatedBy, exp,
		k.CreatedAt.UTC().Format(time.RFC3339), k.UpdatedAt.UTC().Format(time.RFC3339),
	)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) GetApplicationAPIKeyByHash(ctx context.Context, keyHash string) (*domain.ApplicationAPIKey, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, name, description, prefix, key_hash, scopes_json, allowed_ips_json,
		       is_active, created_by, expires_at, last_used_at, last_used_ip, created_at, updated_at
		FROM application_api_keys WHERE key_hash = ?`, keyHash)
	return scanApplicationAPIKey(row)
}

func (s *Store) GetApplicationAPIKeyByID(ctx context.Context, id string) (*domain.ApplicationAPIKey, error) {
	row := s.db.SQL.QueryRowContext(ctx, `
		SELECT id, name, description, prefix, key_hash, scopes_json, allowed_ips_json,
		       is_active, created_by, expires_at, last_used_at, last_used_ip, created_at, updated_at
		FROM application_api_keys WHERE id = ?`, id)
	return scanApplicationAPIKey(row)
}

func (s *Store) ListApplicationAPIKeys(ctx context.Context) ([]domain.ApplicationAPIKey, error) {
	rows, err := s.db.SQL.QueryContext(ctx, `
		SELECT id, name, description, prefix, key_hash, scopes_json, allowed_ips_json,
		       is_active, created_by, expires_at, last_used_at, last_used_ip, created_at, updated_at
		FROM application_api_keys ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ApplicationAPIKey, 0)
	for rows.Next() {
		item, err := scanApplicationAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

func (s *Store) UpdateApplicationAPIKey(ctx context.Context, k *domain.ApplicationAPIKey) error {
	k.UpdatedAt = time.Now().UTC()
	scopesJSON, _ := json.Marshal(nonNilSlice(k.Scopes))
	ipsJSON, _ := json.Marshal(nonNilSlice(k.AllowedIPs))
	var exp sql.NullString
	if k.ExpiresAt != nil {
		exp = sql.NullString{String: k.ExpiresAt.UTC().Format(time.RFC3339), Valid: true}
	}
	res, err := s.db.SQL.ExecContext(ctx, `
		UPDATE application_api_keys
		SET name = ?, description = ?, scopes_json = ?, allowed_ips_json = ?,
		    is_active = ?, expires_at = ?, updated_at = ?
		WHERE id = ?`,
		strings.TrimSpace(k.Name), strings.TrimSpace(k.Description),
		string(scopesJSON), string(ipsJSON), boolToInt(k.IsActive), exp,
		k.UpdatedAt.UTC().Format(time.RFC3339), k.ID,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) DeleteApplicationAPIKey(ctx context.Context, id string) error {
	res, err := s.db.SQL.ExecContext(ctx, `DELETE FROM application_api_keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) TouchApplicationAPIKey(ctx context.Context, id, clientIP string, at time.Time) error {
	_, err := s.db.SQL.ExecContext(ctx, `
		UPDATE application_api_keys SET last_used_at = ?, last_used_ip = ? WHERE id = ?`,
		at.UTC().Format(time.RFC3339), strings.TrimSpace(clientIP), id,
	)
	return err
}

func scanApplicationAPIKey(sc scanner) (*domain.ApplicationAPIKey, error) {
	var (
		k          domain.ApplicationAPIKey
		scopesJSON string
		ipsJSON    string
		isActive   int
		exp        sql.NullString
		lastUsed   sql.NullString
		created    string
		updated    string
	)
	if err := sc.Scan(
		&k.ID, &k.Name, &k.Description, &k.Prefix, &k.KeyHash,
		&scopesJSON, &ipsJSON, &isActive, &k.CreatedBy,
		&exp, &lastUsed, &k.LastUsedIP, &created, &updated,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	k.IsActive = isActive == 1
	k.Scopes = []string{}
	k.AllowedIPs = []string{}
	if strings.TrimSpace(scopesJSON) != "" {
		_ = json.Unmarshal([]byte(scopesJSON), &k.Scopes)
	}
	if strings.TrimSpace(ipsJSON) != "" {
		_ = json.Unmarshal([]byte(ipsJSON), &k.AllowedIPs)
	}
	if exp.Valid && exp.String != "" {
		if t, err := time.Parse(time.RFC3339, exp.String); err == nil {
			k.ExpiresAt = &t
		}
	}
	if lastUsed.Valid && lastUsed.String != "" {
		if t, err := time.Parse(time.RFC3339, lastUsed.String); err == nil {
			k.LastUsedAt = &t
		}
	}
	k.CreatedAt, _ = time.Parse(time.RFC3339, created)
	k.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return &k, nil
}

func nonNilSlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return in
}
