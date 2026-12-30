package protocol

import (
	"context"
	"encoding/json"
	"time"
)

// 控制協議版本與預設網路參數常數。
const (
	ProtocolVersion             = "v1"
	HeartbeatInterval           = 15 * time.Second
	CloudflareHeartbeatInterval = 20 * time.Second // 低於 Cloudflare 100 秒閒置逾時，維持 WSS 穩定
	OfflineThreshold            = 60 * time.Second
	StatsReportInterval         = 10 * time.Second
	ReconnectInitialDelay       = 1 * time.Second
	ReconnectMaxDelay           = 60 * time.Second
	CommandDefaultTimeout       = 30 * time.Second
)

// 控制通道訊息類型常數。
const (
	MsgTypeAuth            = "node.auth"
	MsgTypeAuthAck         = "node.auth.ack"
	MsgTypeHeartbeat       = "node.heartbeat"
	MsgTypeStatsReport     = "node.stats"
	MsgTypeCommand         = "panel.command"
	MsgTypeCommandAck      = "node.command.ack"
	MsgTypeCommandRes      = "node.command.result"
	MsgTypeUploadCompleted = "node.upload.completed"
	MsgTypeError           = "error"
)

// 管理指令類型常數。
const (
	CmdCreateUpload     = "storage.create_upload"
	CmdDeleteObject     = "storage.delete_object"
	CmdVerifyObject     = "storage.verify_object"
	CmdGetStats         = "node.get_stats"
	CmdCancelJob        = "job.cancel"
	CmdPullObject       = "storage.pull_object"
	CmdSyncConfig       = "node.sync_config"
	CmdCreateArchive    = "storage.create_archive"
	CmdSaveInlineObject = "storage.save_inline_object"
)

// WSControlMaxMessageBytes 為 Panel 與 Node WSS 控制通道的單筆訊息讀取上限（16 MiB），
// 足以容納線上編輯／S3 小檔寫入（經 base64 JSON 編碼後）同時防止記憶體濫用。
const WSControlMaxMessageBytes int64 = 16 * 1024 * 1024

// Envelope 為 Panel 與 Node 透過 WSS 交換的標準訊息信封。
type Envelope struct {
	ID              string          `json:"id"`
	ProtocolVersion string          `json:"protocol_version"`
	Type            string          `json:"type"`
	NodeID          string          `json:"node_id,omitempty"`
	Timestamp       int64           `json:"timestamp"`
	Payload         json.RawMessage `json:"payload,omitempty"`
}

// NodeConfigSnapshot 由 Panel 資料庫下發至 Node 並持久化於 node.db 的完整節點設定快照。
// Panel 為唯一真相來源；每次於後台修改節點設定時，ConfigVersion 遞增並透過 WSS 熱推送。
type NodeConfigSnapshot struct {
	Name                    string `json:"name"`
	Region                  string `json:"region"`
	PublicURL               string `json:"public_url"`
	StorageLimitBytes       int64  `json:"storage_limit_bytes"`
	StorageReservedBytes    int64  `json:"storage_reserved_bytes"`
	TransferMode            string `json:"transfer_mode"`              // cloudflare | direct | custom（已解析 inherit 後的有效值）
	MaxChunkBytes           int64  `json:"max_chunk_bytes"`            // >0 表示單片硬上限（如 Cloudflare 64 MiB）；<=0 表示解除上限
	AtRestEncryptionEnabled bool   `json:"at_rest_encryption_enabled"` // Node 端靜態加密開關（Panel 即時熱同步）
	ConfigVersion           int    `json:"config_version"`
}

// AuthPayload 節點連線驗證資訊（首次可使用 EnrollmentToken，後續優先使用 NodeID + NodeSecret）。
type AuthPayload struct {
	NodeID          string `json:"node_id,omitempty"`
	NodeSecret      string `json:"node_secret,omitempty"`
	EnrollmentToken string `json:"enrollment_token,omitempty"`
	NodeName        string `json:"node_name,omitempty"`
	Region          string `json:"region,omitempty"`
	PublicURL       string `json:"public_url,omitempty"`
	Version         string `json:"version,omitempty"`
	ConfigVersion   int    `json:"config_version,omitempty"`
}

// AuthAckPayload Panel 回覆節點的認證結果與最新設定快照。
type AuthAckPayload struct {
	Accepted      bool                `json:"accepted"`
	NodeID        string              `json:"node_id,omitempty"`
	NodeSecret    string              `json:"node_secret,omitempty"`    // 僅首次註冊或輪替成功時回傳
	SigningSecret string              `json:"signing_secret,omitempty"` // 節點專屬衍生簽章密鑰
	Config        *NodeConfigSnapshot `json:"config,omitempty"`         // Panel 統一下發的節點業務與傳輸設定
	Message       string              `json:"message,omitempty"`
}

// CommandPayload Panel 下發給 Node 的可靠管理指令。
type CommandPayload struct {
	CommandID string          `json:"command_id"`
	Action    string          `json:"action"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// CommandAckPayload Node 收到指令後的立即確認（ACK）。
type CommandAckPayload struct {
	CommandID string `json:"command_id"`
	Status    string `json:"status"` // accepted | duplicate | rejected
	Message   string `json:"message,omitempty"`
}

// CommandResultPayload Node 完成指令後的回報結果。
type CommandResultPayload struct {
	CommandID string          `json:"command_id"`
	Success   bool            `json:"success"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// CapacityBreakdown 明確區分 7 種容量指標，確保配額計算不互相干擾。
type CapacityBreakdown struct {
	PhysicalBytes  int64 `json:"physical_bytes"`
	AllocatedBytes int64 `json:"allocated_bytes"`
	UsedBytes      int64 `json:"used_bytes"`
	ReservedBytes  int64 `json:"reserved_bytes"`
	TrashBytes     int64 `json:"trash_bytes"`
	VersionBytes   int64 `json:"version_bytes"`
	AvailableBytes int64 `json:"available_bytes"`
}

// NodeStats 節點即時資源監控資訊。
type NodeStats struct {
	NodeID          string            `json:"node_id"`
	Version         string            `json:"version"`
	CPUPercent      float64           `json:"cpu_percent"`
	MemoryUsedBytes uint64            `json:"memory_used_bytes"`
	MemoryMaxBytes  uint64            `json:"memory_max_bytes"`
	ActiveUploads   int               `json:"active_uploads"`
	ActiveDownloads int               `json:"active_downloads"`
	Capacity        CapacityBreakdown `json:"capacity"`
	ReportedAt      time.Time         `json:"reported_at"`
}

// UploadRequest 建立上傳暫存檔的指令參數（V0.2 使用）。
type UploadRequest struct {
	MirrorURL  string `json:"mirror_url,omitempty"`
	UploadID   string `json:"upload_id"`
	DriveID    string `json:"drive_id"`
	FileName   string `json:"file_name"`
	TotalBytes int64  `json:"total_bytes"`
	ChunkSize  int64  `json:"chunk_size"`
	ExpiresAt  int64  `json:"expires_at"`
}

// UploadCompletedPayload 外部 Node 背景校驗完成後回報給 Panel。
type UploadCompletedPayload struct {
	UploadID  string `json:"upload_id"`
	ObjectID  string `json:"object_id"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
	Error     string `json:"error,omitempty"`
}

// PullObjectRequest 指示目標 Node 直接從來源 Node Signed URL 串流拉取物件（跨節點遷移與多副本用）。
type PullObjectRequest struct {
	ObjectID       string `json:"object_id"`
	DriveID        string `json:"drive_id"`
	SourceURL      string `json:"source_url"`
	ExpectedSHA256 string `json:"expected_sha256"`
}

// ArchiveEntry 代表 ZIP 封存檔內的單一檔案或空資料夾項目。
type ArchiveEntry struct {
	Path      string `json:"path"`                // ZIP 內的相對路徑（一律使用正斜線 `/`）
	ObjectID  string `json:"object_id,omitempty"` // 實體檔案對應的 Node Object ID（資料夾為空）
	SizeBytes int64  `json:"size_bytes"`          // 檔案大小（供限流與估算用）
	IsDir     bool   `json:"is_dir,omitempty"`    // 是否為空資料夾項目
}

// ArchiveRequest 指示 Node 註冊一份短效串流 ZIP 打包下載清單（零暫存檔直出）。
type ArchiveRequest struct {
	ArchiveID string         `json:"archive_id"`
	DriveID   string         `json:"drive_id"`
	FileName  string         `json:"file_name"`
	Entries   []ArchiveEntry `json:"entries"`
	ExpiresAt int64          `json:"expires_at"`
}

// SaveInlineObjectRequest 指示 Node 直接寫入小型文字或物件資料（線上編輯器與 S3 小檔用）。
type SaveInlineObjectRequest struct {
	DriveID string `json:"drive_id"`
	Data    []byte `json:"data"`
}

// SaveInlineObjectResult 回報 Node 寫入小型物件後的 ObjectID 與 SHA-256。
type SaveInlineObjectResult struct {
	ObjectID string `json:"object_id"`
	SHA256   string `json:"sha256"`
}

// DiskObject 描述 Node 磁碟上的單一實體物件（供孤兒物件 GC 與巡檢使用）。
type DiskObject struct {
	ObjectID  string    `json:"object_id"`
	SizeBytes int64     `json:"size_bytes"`
	ModTime   time.Time `json:"mod_time"`
}

// NodeIntegrityClient 為選用介面，供支援磁碟物件列舉與 SHA-256 巡檢的 NodeClient 實作。
type NodeIntegrityClient interface {
	ListObjects(ctx context.Context) ([]DiskObject, error)
	HashObject(ctx context.Context, objectID string) (sha256Hex string, sizeBytes int64, err error)
}

// NodeClient 抽象介面，讓 All-in-One 的 LocalNodeClient 與多節點的 RemoteNodeClient 共用一致邏輯。
type NodeClient interface {
	CreateUpload(ctx context.Context, req UploadRequest) error
	CreateArchive(ctx context.Context, req ArchiveRequest) error
	SaveInline(ctx context.Context, req SaveInlineObjectRequest) (SaveInlineObjectResult, error)
	DeleteObject(ctx context.Context, objectID string) error
	VerifyObject(ctx context.Context, objectID string) error
	GetStats(ctx context.Context) (NodeStats, error)
	CancelJob(ctx context.Context, jobID string) error
	PullObject(ctx context.Context, req PullObjectRequest) error
}
