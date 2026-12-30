package domain

import (
	"context"
	"errors"
	"time"

	"github.com/mycloud/mycloud/internal/shared/protocol"
)

// 領域標準錯誤，讓上層 HTTP Handler 能精確對應狀態碼而不依賴底層資料庫錯誤。
var (
	ErrNotFound        = errors.New("找不到指定資源")
	ErrDAVQuota        = errors.New("insufficient drive quota")
	ErrDAVPrecondition = errors.New("overwrite disabled")
	ErrConflict        = errors.New("資源已存在或發生衝突")
	ErrUnauthorized    = errors.New("未通過身分驗證")
	ErrForbidden       = errors.New("沒有存取權限")
)

// Role 定義使用者角色。
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// NodeStatus 定義儲存節點運作狀態。
type NodeStatus string

const (
	NodeStatusPending     NodeStatus = "pending"
	NodeStatusOnline      NodeStatus = "online"
	NodeStatusOffline     NodeStatus = "offline"
	NodeStatusMaintenance NodeStatus = "maintenance"
	NodeStatusDisabled    NodeStatus = "disabled"
)

// User 系統使用者模型。
type User struct {
	ID              string     `json:"id"`
	Username        string     `json:"username"`
	Email           string     `json:"email"`
	PasswordHash    string     `json:"-"`
	Role            Role       `json:"role"`
	PlanID          string     `json:"plan_id"`
	StorageLimitGB  int64      `json:"storage_limit_gb"`
	StorageUsedByte int64      `json:"storage_used_bytes"`
	IsActive        bool       `json:"is_active"`
	LastLoginAt     *time.Time `json:"last_login_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Session 使用者登入工作階段。
type Session struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	TokenHash string    `json:"-"`
	CSRFToken string    `json:"-"`
	IPAddress string    `json:"ip_address"`
	UserAgent string    `json:"user_agent"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// Plan 儲存方案模板（類似 Pterodactyl Egg 概念）。
type Policy struct {
	History     bool     `json:"history"`
	DisableSync bool     `json:"disablesync"`
	Group       string   `json:"group"`
	Medium      string   `json:"medium"`
	Strict      bool     `json:"strict"`
	MaxShares   int      `json:"maxshares"`
	MaxMembers  int      `json:"maxmembers"`
	MaxShared   int      `json:"maxshared"`
	MonthlyGB   int64    `json:"monthlygb"`
	Downloads   int      `json:"downloads"`
	DisableDAV  bool     `json:"disabledav"`
	DisableS3   bool     `json:"disables3"`
	Strategy    string   `json:"strategy"`
	Region      string   `json:"region"`
	Reserve     int      `json:"reserve"`
	Nodes       []string `json:"nodes"`
}
type Plan struct {
	Policy             Policy    `json:"policy"`
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	StorageLimitGB     int64     `json:"storage_limit_gb"`
	MaxFileSizeGB      int64     `json:"max_file_size_gb"`
	MaxUploadMBps      int       `json:"max_upload_mbps"`
	MaxDownloadMBps    int       `json:"max_download_mbps"`
	MaxConcurrency     int       `json:"max_concurrency"`
	TrashRetentionDays int       `json:"trash_retention_days"`
	VersionRetention   int       `json:"version_retention"`
	AllowPublicShare   bool      `json:"allow_public_share"`
	AllowSharedDrive   bool      `json:"allow_shared_drive"`
	CreatedAt          time.Time `json:"created_at"`
}

// Node 儲存節點模型（同時涵蓋 All-in-One 內建節點與外部獨立節點）。
type Node struct {
	ID                   string              `json:"id"`
	Name                 string              `json:"name"`
	Region               string              `json:"region"`
	IsLocal              bool                `json:"is_local"`
	PublicURL            string              `json:"public_url"`
	TransferMode         string              `json:"transfer_mode"` // inherit | cloudflare | direct | custom
	Status               NodeStatus          `json:"status"`
	AllowNewDrives       bool                `json:"allow_new_drives"`
	MaintenanceMode      bool                `json:"maintenance_mode"`
	StorageLimitBytes    int64               `json:"storage_limit_bytes"`
	StorageReservedBytes int64               `json:"storage_reserved_bytes"`
	StorageUsedBytes     int64               `json:"storage_used_bytes"`
	StorageAllocBytes    int64               `json:"storage_allocated_bytes"`
	ConfigVersion        int                 `json:"config_version"`
	Version              string              `json:"version"`
	EnrollmentTokenHash  string              `json:"-"`
	EnrollmentExpiresAt  *time.Time          `json:"enrollment_expires_at,omitempty"`
	NodeSecretHash       string              `json:"-"`
	LastHeartbeatAt      *time.Time          `json:"last_heartbeat_at,omitempty"`
	Stats                *protocol.NodeStats `json:"stats,omitempty"`
	CreatedAt            time.Time           `json:"created_at"`
	UpdatedAt            time.Time           `json:"updated_at"`
}

// Drive 雲端硬碟模型（一位使用者可擁有多個位於不同 Node 的硬碟）。
type Drive struct {
	ID            string    `json:"id"`
	OwnerUserID   string    `json:"owner_user_id"`
	OwnerUsername string    `json:"owner_username,omitempty"`
	NodeID        string    `json:"node_id"`
	NodeName      string    `json:"node_name,omitempty"`
	Name          string    `json:"name"`
	IsShared      bool      `json:"is_shared"`
	AccessRole    string    `json:"access_role,omitempty"` // owner | admin | editor | viewer
	MemberCount   int       `json:"member_count"`
	CanDownload   bool      `json:"can_download,omitempty"`
	CanDelete     bool      `json:"can_delete,omitempty"`
	CanShare      bool      `json:"can_share,omitempty"`
	QuotaBytes    int64     `json:"quota_bytes"`
	UsedBytes     int64     `json:"used_bytes"`
	ReservedBytes int64     `json:"reserved_bytes"`
	TrashBytes    int64     `json:"trash_bytes"`
	VersionBytes  int64     `json:"version_bytes"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// AuditLog 操作稽核紀錄。
type AuditLog struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id,omitempty"`
	Username   string    `json:"username,omitempty"`
	Action     string    `json:"action"`
	TargetType string    `json:"target_type"`
	TargetID   string    `json:"target_id"`
	IPAddress  string    `json:"ip_address"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"created_at"`
}

// Store 定義 Panel 資料庫抽象介面，使業務層完全不依賴 SQLite，未來可無痛切換至 PostgreSQL。
type Store interface {
	Close() error

	// Users
	CountUsers(ctx context.Context) (int, error)
	Provision(ctx context.Context, u *User, d *Drive) error
	CreateUser(ctx context.Context, user *User) error
	GetUserByID(ctx context.Context, id string) (*User, error)
	GetUserByUsernameOrEmail(ctx context.Context, identifier string) (*User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateUser(ctx context.Context, user *User) error
	TouchUserLogin(ctx context.Context, userID string, at time.Time) error

	// Sessions
	CreateSession(ctx context.Context, sess *Session) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (*Session, error)
	DeleteSessionByTokenHash(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	// Plans
	EnsureDefaultPlans(ctx context.Context) error
	ListPlans(ctx context.Context) ([]Plan, error)
	GetPlanByID(ctx context.Context, id string) (*Plan, error)

	// Nodes
	CreateNode(ctx context.Context, node *Node) error
	GetNodeByID(ctx context.Context, id string) (*Node, error)
	GetNodeByEnrollmentHash(ctx context.Context, tokenHash string) (*Node, error)
	GetLocalNode(ctx context.Context) (*Node, error)
	ListNodes(ctx context.Context) ([]Node, error)
	UpdateNode(ctx context.Context, node *Node) error
	UpdateNodeHeartbeat(ctx context.Context, nodeID string, status NodeStatus, version string, usedBytes int64, at time.Time) error
	CompleteNodeEnrollment(ctx context.Context, nodeID string, secretHash string, publicURL string, version string, at time.Time) error
	DeleteNode(ctx context.Context, id string) error

	// Drives
	CreateDrive(ctx context.Context, drive *Drive) error
	ListDrivesByUser(ctx context.Context, userID string) ([]Drive, error)

	// Audit Logs
	CreateAuditLog(ctx context.Context, log *AuditLog) error
	ListAuditLogs(ctx context.Context, limit int) ([]AuditLog, error)

	// Settings
	GetSetting(ctx context.Context, key string) (string, bool, error)
	UpdateAccount(ctx context.Context, id, oldHash, newHash, email string) error
	RevokeOtherDevices(ctx context.Context, user, current string) error
	BatchTrash(ctx context.Context, drive string, ids []string, trash bool) error
	OtherReferences(ctx context.Context, fileID, objectID string) (bool, error)
	Catalog(ctx context.Context, user, cursor string, own bool) ([]FileNode, error)
	Devices(ctx context.Context, user string) ([]Session, error)
	RevokeDevice(ctx context.Context, user, id string) error
	SaveBranding(ctx context.Context, name, value string) error
	SetSetting(ctx context.Context, key string, value string) error
}
