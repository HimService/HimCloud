package domain

import (
	"context"
	"time"
)

// FileNode 代表虛擬檔案系統中的檔案或資料夾（實際實體以 ObjectID 存於 Node）。
type FileNode struct {
	ID           string     `json:"id"`
	DriveID      string     `json:"drive_id"`
	ParentID     string     `json:"parent_id"` // 空字串代表硬碟根目錄
	Name         string     `json:"name"`
	Path         string     `json:"path,omitempty"` // 搜尋或特殊清單時組裝出的完整邏輯路徑（例如 /我的硬碟/文件/a.txt）
	IsDir        bool       `json:"is_dir"`
	MimeType     string     `json:"mime_type"`
	SizeBytes    int64      `json:"size_bytes"`
	ObjectID     string     `json:"object_id,omitempty"`
	SHA256       string     `json:"sha256,omitempty"`
	VersionCount int        `json:"version_count"`
	IsStarred    bool       `json:"is_starred"`
	IsTrashed    bool       `json:"is_trashed"`
	TrashedAt    *time.Time `json:"trashed_at,omitempty"`
	CreatedBy    string     `json:"created_by"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// FileVersion 檔案歷史版本紀錄（V0.6）。
type FileVersion struct {
	ID         string    `json:"id"`
	FileID     string    `json:"file_id"`
	VersionNum int       `json:"version_num"`
	ObjectID   string    `json:"object_id"`
	SizeBytes  int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
}

// UploadSession Panel 追蹤的分片上傳工作與容量預留狀態（V0.2）。
type UploadSession struct {
	ID           string    `json:"id"`
	DriveID      string    `json:"drive_id"`
	NodeID       string    `json:"node_id"`
	ParentID     string    `json:"parent_id"`
	UserID       string    `json:"user_id"`
	FileName     string    `json:"file_name"`
	MimeType     string    `json:"mime_type"`
	TotalBytes   int64     `json:"total_bytes"`
	ChunkSize    int64     `json:"chunk_size"`
	TotalChunks  int       `json:"total_chunks"`
	Status       string    `json:"status"` // pending | uploading | verifying | completed | failed | cancelled | expired
	ErrorMessage string    `json:"error_message,omitempty"`
	FileID       string    `json:"file_id,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// DriveMember 共用硬碟成員與細粒度權限（V0.6）。
type DriveMember struct {
	DriveID     string    `json:"drive_id"`
	UserID      string    `json:"user_id"`
	Username    string    `json:"username,omitempty"`
	Role        string    `json:"role"` // owner | admin | editor | viewer
	CanDownload bool      `json:"can_download"`
	CanDelete   bool      `json:"can_delete"`
	CanShare    bool      `json:"can_share"`
	CreatedAt   time.Time `json:"created_at"`
}

// ShareLink 公開分享連結或檔案收集連結（V0.6）。
type ShareLink struct {
	ReplaceID     string     `json:"-"`
	ID            string     `json:"id"`
	Token         string     `json:"token"`
	ShareType     string     `json:"share_type"` // file | folder | request
	DriveID       string     `json:"drive_id"`
	FileID        string     `json:"file_id,omitempty"`
	FileName      string     `json:"file_name,omitempty"`
	CreatedBy     string     `json:"created_by"`
	PasswordHash  string     `json:"-"`
	HasPassword   bool       `json:"has_password"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	MaxDownloads  int        `json:"max_downloads"`
	DownloadCount int        `json:"download_count"`
	AllowPreview  bool       `json:"allow_preview"`
	AllowDownload bool       `json:"allow_download"`
	AllowUpload   bool       `json:"allow_upload"`
	RequireLogin  bool       `json:"require_login"`
	Revoked       bool       `json:"revoked"`
	CreatedAt     time.Time  `json:"created_at"`
}

// BackgroundJob 排程、跨節點遷移或備份背景工作（V0.7）。
type BackgroundJob struct {
	ID           string    `json:"id"`
	JobType      string    `json:"job_type"` // migrate_drive | backup_db | cleanup_trash | verify_node
	Status       string    `json:"status"`   // pending | running | completed | failed
	PayloadJSON  string    `json:"payload_json"`
	Progress     float64   `json:"progress"`
	ErrorMessage string    `json:"error_message,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// UserTOTP 雙因素驗證設定（V1.0）。
type UserTOTP struct {
	UserID      string    `json:"user_id"`
	Secret      string    `json:"-"`
	Enabled     bool      `json:"enabled"`
	BackupCodes string    `json:"-"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ExtendedStore 擴充 domain.Store，涵蓋 V0.2～V1.0 檔案系統、上傳、分享、協作、排程與 2FA 操作。
type ExtendedStore interface {
	Store

	// Drives
	GetDriveByID(ctx context.Context, driveID string) (*Drive, error)
	ListAllDrives(ctx context.Context) ([]Drive, error)
	UpdateDriveName(ctx context.Context, driveID, name string) error
	UpdateDriveNode(ctx context.Context, driveID, newNodeID string) error

	// Drive Members (V0.6)
	UpsertDriveMember(ctx context.Context, m *DriveMember) error
	ListDriveMembers(ctx context.Context, driveID string) ([]DriveMember, error)
	RemoveDriveMember(ctx context.Context, driveID, userID string) error
	GetDriveMember(ctx context.Context, driveID, userID string) (*DriveMember, error)
	ListSharedDrivesForUser(ctx context.Context, userID string) ([]Drive, error)

	// Files & Folders (V0.3)
	CreateFile(ctx context.Context, f *FileNode) error
	GetFileByID(ctx context.Context, id string) (*FileNode, error)
	ListFiles(ctx context.Context, driveID, parentID string, includeTrashed bool) ([]FileNode, error)
	ListTrashedFiles(ctx context.Context, userID string) ([]FileNode, error)
	ListStarredFiles(ctx context.Context, userID string) ([]FileNode, error)
	ListRecentFiles(ctx context.Context, userID string, limit int) ([]FileNode, error)
	SearchFiles(ctx context.Context, userID, query string) ([]FileNode, error)
	UpdateFileMeta(ctx context.Context, id, name, parentID string, isStarred *bool) error
	DAVTransfer(ctx context.Context, src FileNode, parent, name, user string, copyTree, shallow, overwrite bool) (bool, error)
	TrashFile(ctx context.Context, id string, trashed bool) error
	PermanentDeleteFile(ctx context.Context, id string) (*FileNode, error)

	// File Versions (V0.6)
	CreateFileVersion(ctx context.Context, v *FileVersion) error
	ListFileVersions(ctx context.Context, fileID string) ([]FileVersion, error)

	// Uploads & Transactional Quota Reservations (V0.2)
	ReserveQuotaAndCreateUpload(ctx context.Context, u *UploadSession) error
	GetUploadByID(ctx context.Context, uploadID string) (*UploadSession, error)
	ListUploadsByUser(ctx context.Context, userID string) ([]UploadSession, error)
	CompleteUploadAndCreateFile(ctx context.Context, uploadID, objectID, sha256Hex string, sizeBytes int64) (*FileNode, error)
	FailOrCancelUpload(ctx context.Context, uploadID, status, errMsg string) error

	// Shares & File Requests (V0.6)
	CreateShare(ctx context.Context, s *ShareLink) error
	GetShareByToken(ctx context.Context, token string) (*ShareLink, error)
	ListSharesByUser(ctx context.Context, userID string) ([]ShareLink, error)
	RevokeShare(ctx context.Context, shareID, userID string) error
	IncrementShareDownload(ctx context.Context, shareID string) error

	// Plans (V0.5)
	CreatePlan(ctx context.Context, p *Plan) error

	// Jobs (V0.7)
	CreateJob(ctx context.Context, j *BackgroundJob) error
	UpdateJob(ctx context.Context, id, status string, progress float64, errMsg string) error
	ListJobs(ctx context.Context, limit int) ([]BackgroundJob, error)

	// TOTP 2FA (V1.0)
	SaveUserTOTP(ctx context.Context, totp *UserTOTP) error
	GetUserTOTP(ctx context.Context, userID string) (*UserTOTP, error)
}
