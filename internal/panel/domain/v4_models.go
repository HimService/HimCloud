package domain

import (
	"context"
	"time"
)

// InviteCode 代表管理員簽發的自助註冊邀請碼。
type InviteCode struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	PlanID    string     `json:"plan_id,omitempty"` // 若為空則套用系統預設註冊方案
	MaxUses   int        `json:"max_uses"`          // 0 代表不限次數
	UsedCount int        `json:"used_count"`
	Note      string     `json:"note,omitempty"`
	CreatedBy string     `json:"created_by"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Revoked   bool       `json:"revoked"`
	CreatedAt time.Time  `json:"created_at"`
}

// PasswordResetToken 代表一次性忘記密碼重設憑證（資料庫僅存 TokenHash）。
type PasswordResetToken struct {
	ID        string     `json:"id"`
	UserID    string     `json:"user_id"`
	TokenHash string     `json:"-"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// RemoteDownloadTask 代表使用者提交的離線下載背景任務。
type RemoteDownloadTask struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id"`
	DriveID         string    `json:"drive_id"`
	ParentID        string    `json:"parent_id,omitempty"`
	URL             string    `json:"url"`
	FileName        string    `json:"file_name"`
	Status          string    `json:"status"` // queued | downloading | completed | failed | canceled
	TotalBytes      int64     `json:"total_bytes"`
	DownloadedBytes int64     `json:"downloaded_bytes"`
	FileID          string    `json:"file_id,omitempty"`
	ErrorMessage    string    `json:"error_message,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// V4Store 定義 MyCloud v1.7 新增的持久化操作介面。
type V4Store interface {
	// Invite Codes
	CreateInviteCode(ctx context.Context, inv *InviteCode) error
	ListInviteCodes(ctx context.Context) ([]InviteCode, error)
	GetInviteCodeByCode(ctx context.Context, code string) (*InviteCode, error)
	ConsumeInviteCode(ctx context.Context, code string, now time.Time) (*InviteCode, error)
	RefundInviteCode(ctx context.Context, code string) error
	RevokeInviteCode(ctx context.Context, id string) error

	// Password Resets
	CreatePasswordReset(ctx context.Context, tok *PasswordResetToken) error
	ConsumePasswordReset(ctx context.Context, tokenHash string, now time.Time) (*PasswordResetToken, error)
	UpdateUserPassword(ctx context.Context, userID, newPasswordHash string) error
	DeleteAllSessionsByUser(ctx context.Context, userID string) error

	// 2FA Recovery Codes
	ReplaceTOTPRecoveryCodes(ctx context.Context, userID string, codeHashes []string) error
	CountTOTPRecoveryCodes(ctx context.Context, userID string) (int, error)
	ConsumeTOTPRecoveryCode(ctx context.Context, userID, codeHash string) (bool, error)

	// Remote Downloads
	CreateRemoteDownload(ctx context.Context, task *RemoteDownloadTask) error
	GetRemoteDownloadByID(ctx context.Context, id string) (*RemoteDownloadTask, error)
	ListRemoteDownloadsByUser(ctx context.Context, userID string, limit int) ([]RemoteDownloadTask, error)
	CountActiveRemoteDownloadsByUser(ctx context.Context, userID string) (int, error)
	UpdateRemoteDownloadProgress(ctx context.Context, id, status string, downloadedBytes, totalBytes int64, fileName, fileID, errMsg string) error
	DeleteRemoteDownload(ctx context.Context, id, userID string) error

	// Instant Upload / Deduplication（嚴格限制同一使用者名下硬碟，防止跨帳號雜湊探測與越權存取）
	FindExistingObjectBySHA256OnNode(ctx context.Context, nodeID, ownerUserID, sha256 string, sizeBytes int64) (objectID string, found bool, err error)

	// Per-plan Trash Retention
	ListExpiredTrashByPlan(ctx context.Context, now time.Time, fallbackDays int) ([]FileNode, error)
}
