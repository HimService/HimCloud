package domain

import (
	"context"
	"time"
)

// PluginRecord 持久化保存單一 Panel 插件的啟停狀態、管理員核准之權限與設定 JSON。
// 新發現的插件預設 Enabled=false，必須由管理員於後台明確審閱並核准權限後才能啟用。
type PluginRecord struct {
	ID                   string    `json:"id"`
	Enabled              bool      `json:"enabled"`
	ConfigJSON           string    `json:"config_json"`
	ApprovedCapabilities []string  `json:"approved_capabilities"`
	LastError            string    `json:"last_error,omitempty"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// PluginStore 定義插件狀態與隔離 KV 儲存空間的持久化介面。
type PluginStore interface {
	GetPluginRecord(ctx context.Context, pluginID string) (*PluginRecord, error)
	ListPluginRecords(ctx context.Context) ([]PluginRecord, error)
	UpsertPluginRecord(ctx context.Context, rec *PluginRecord) error
	DeletePluginRecord(ctx context.Context, pluginID string) error

	GetPluginKV(ctx context.Context, pluginID, key string) (string, bool, error)
	SetPluginKV(ctx context.Context, pluginID, key, valueJSON string) error
	DeletePluginKV(ctx context.Context, pluginID, key string) error
}
