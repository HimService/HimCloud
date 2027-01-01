package domain

import (
	"context"
	"errors"
	"time"
)

// ErrVersionSameAsCurrent 表示欲回滾的歷史版本與目前現行檔案內容完全相同，無需重複建立新版本。
var ErrVersionSameAsCurrent = errors.New("目前檔案內容已與此歷史版本相同，無需重複回滾")

// APIKey 供桌面同步程式、WebDAV、S3 與 Pterodactyl 備份腳本使用的個人金鑰。
type APIKey struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	KeyHash    string     `json:"-"`
	Scopes     []string   `json:"scopes,omitempty"`     // 空或包含 "*" 代表全權；可選 read / write / webdav / s3 / sync
	DriveID    string     `json:"drive_id,omitempty"`   // 若非空則限制僅能存取指定硬碟
	ExpiresAt  *time.Time `json:"expires_at,omitempty"` // 若非空則超過此時間自動失效
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// HasScope 檢查此 API Key 是否具備指定權限範圍（舊金鑰 Scopes 為空時向下相容視為全權）。
func (k *APIKey) HasScope(scope string) bool {
	if k == nil {
		return false
	}
	if len(k.Scopes) == 0 {
		return true
	}
	for _, s := range k.Scopes {
		if s == "*" || s == scope {
			return true
		}
	}
	return false
}

// IsExpired 檢查此 API Key 是否已過期。
func (k *APIKey) IsExpired(now time.Time) bool {
	if k == nil || k.ExpiresAt == nil {
		return false
	}
	return now.After(*k.ExpiresAt)
}

// AllowsDrive 檢查此 API Key 是否允許存取目標硬碟。
func (k *APIKey) AllowsDrive(driveID string) bool {
	if k == nil {
		return false
	}
	if k.DriveID == "" || driveID == "" {
		return true
	}
	return k.DriveID == driveID
}

// DailyUsage 記錄使用者每日上下載傳輸量（供月度流量統計與控管）。
type DailyUsage struct {
	UserID        string `json:"user_id"`
	Date          string `json:"date"` // YYYY-MM-DD
	UploadBytes   int64  `json:"upload_bytes"`
	DownloadBytes int64  `json:"download_bytes"`
}

// FullStore 組合 ExtendedStore 與 V1.1 進階持久化方法。
type Announcement struct {
	ID          string   `json:"id"`
	Revision    int64    `json:"revision"`
	Title       string   `json:"title"`
	Body        string   `json:"body"`
	Kind        string   `json:"kind"`
	Scope       string   `json:"scope"`
	Targets     []string `json:"targets"`
	Start       int64    `json:"start"`
	End         int64    `json:"end"`
	Dismissible bool     `json:"dismissible"`
}
type FullStore interface {
	Announcements(context.Context, string, int64) ([]Announcement, error)
	SaveAnnouncement(context.Context, Announcement) error
	DeleteAnnouncement(context.Context, string, int64) error
	DismissAnnouncement(context.Context, string, string, int64, int64) error
	ExtendedStore

	// API Keys
	CreateAPIKey(ctx context.Context, k *APIKey) error
	GetAPIKeyByHash(ctx context.Context, keyHash string) (*APIKey, error)
	ListAPIKeysByUser(ctx context.Context, userID string) ([]APIKey, error)
	DeleteAPIKey(ctx context.Context, id, userID string) error
	TouchAPIKey(ctx context.Context, id string, at time.Time) error

	// Usage / Traffic
	AddDailyUsage(ctx context.Context, userID string, uploadDelta, downloadDelta int64) error
	GetMonthlyUsage(ctx context.Context, userID, yearMonth string) (uploadBytes int64, downloadBytes int64, err error)

	// Scheduler & Migration Helpers
	ListExpiredUploads(ctx context.Context, now time.Time) ([]UploadSession, error)
	ListExpiredTrash(ctx context.Context, cutoff time.Time) ([]FileNode, error)
	ListAllFilesInDrive(ctx context.Context, driveID string) ([]FileNode, error)
	ListPendingJobsByType(ctx context.Context, jobType string) ([]BackgroundJob, error)
	SaveOfficeVersion(ctx context.Context, file *FileNode, node, object, sha string, size int64, user string) error
	ReplaceFileWithNewVersion(ctx context.Context, fileID, newObjectID, newSHA256 string, newSize int64, actorID string) (*FileNode, error)
	RestoreFileVersion(ctx context.Context, fileID, versionID, actorID string) (*FileNode, error)
	DeleteFileVersion(ctx context.Context, fileID, versionID string) (deletedObjectID string, stillReferenced bool, err error)
	RotateNodeEnrollment(ctx context.Context, nodeID, newEnrollHash string, expiresAt *time.Time) error

	// Admin Full Management (V1.2)
	UpdateUserFull(ctx context.Context, u *User) error
	UpdatePlan(ctx context.Context, p *Plan) error
	DeletePlan(ctx context.Context, planID string) error
	UpdateDriveQuota(ctx context.Context, driveID, name string, newQuotaBytes int64) error
	DeleteDrive(ctx context.Context, driveID string) error
	ListAuditLogsByUser(ctx context.Context, userID string, limit int) ([]AuditLog, error)
	GetShareByID(ctx context.Context, shareID string) (*ShareLink, error)
	GetActiveShareByFileID(ctx context.Context, fileID, userID string) (*ShareLink, error)

	// Storage Quota Reconciliation
	ReconcileDriveUsage(ctx context.Context, driveID string) error
	ReconcileAllDriveUsage(ctx context.Context) error

	// V1.7 擴充持久化介面
	V4Store
	// V2.0 擴充持久化介面（兌換碼、巡檢報告、配額預警）
	V5Store
	// V2.0 Phase 3～6 擴充持久化介面（標籤、FTS5、OIDC/Passkey、多節點副本）
	V6Store
	// Panel 插件系統持久化介面（插件啟停、權限核准、設定與隔離 KV）
	PluginStore
	// Application API 應用程式金鑰持久化介面（供外部開發者與系統串接）
	ApplicationAPIStore
}
