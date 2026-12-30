package domain

import (
	"context"
	"time"
)

// RedeemCode 代表既有使用者可用的空間加成或方案升級兌換碼。
type RedeemCode struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Kind      string     `json:"kind"` // quota_bonus_gb | plan_upgrade
	BonusGB   int64      `json:"bonus_gb"`
	PlanID    string     `json:"plan_id,omitempty"`
	MaxUses   int        `json:"max_uses"` // 0 代表不限次數
	UsedCount int        `json:"used_count"`
	Note      string     `json:"note,omitempty"`
	CreatedBy string     `json:"created_by"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Revoked   bool       `json:"revoked"`
	CreatedAt time.Time  `json:"created_at"`
}

// RedeemRecord 記錄每位使用者兌換序號的歷史，防止同一帳號重複兌換同一序號。
type RedeemRecord struct {
	ID           string    `json:"id"`
	RedeemCodeID string    `json:"redeem_code_id"`
	UserID       string    `json:"user_id"`
	Detail       string    `json:"detail"`
	RedeemedAt   time.Time `json:"redeemed_at"`
}

// IntegrityRun 記錄一次 Bit-Rot 物件巡檢或孤兒物件 GC 的執行摘要。
type IntegrityRun struct {
	ID             string    `json:"id"`
	NodeID         string    `json:"node_id"`
	Kind           string    `json:"kind"` // scrub | orphan_gc
	DryRun         bool      `json:"dry_run"`
	CheckedCount   int       `json:"checked_count"`
	CorruptedCount int       `json:"corrupted_count"`
	OrphansFound   int       `json:"orphans_found"`
	OrphansDeleted int       `json:"orphans_deleted"`
	FreedBytes     int64     `json:"freed_bytes"`
	Detail         string    `json:"detail,omitempty"`
	StartedAt      time.Time `json:"started_at"`
	FinishedAt     time.Time `json:"finished_at"`
}

// NodeObjectRef 用於物件完整性巡檢：對應單一節點上資料庫所記錄的物件與預期 SHA-256。
type NodeObjectRef struct {
	FileID    string `json:"file_id"`
	DriveID   string `json:"drive_id"`
	FileName  string `json:"file_name"`
	ObjectID  string `json:"object_id"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

// V5Store 定義 MyCloud v2.0 Phase 1（兌換碼、巡檢報告、配額預警去重）之持久化介面。
type V5Store interface {
	// Redeem Codes
	CreateRedeemCode(ctx context.Context, rc *RedeemCode) error
	ListRedeemCodes(ctx context.Context) ([]RedeemCode, error)
	RevokeRedeemCode(ctx context.Context, id string) error
	ConsumeRedeemCode(ctx context.Context, code, userID string, now time.Time) (*RedeemCode, error)

	// Integrity Scrubbing & Orphan GC
	ListNodeObjectRefs(ctx context.Context, nodeID string, limit int) ([]NodeObjectRef, error)
	ListAllReferencedObjectIDsByNode(ctx context.Context, nodeID string) (map[string]struct{}, error)
	CreateIntegrityRun(ctx context.Context, run *IntegrityRun) error
	ListIntegrityRuns(ctx context.Context, limit int) ([]IntegrityRun, error)

	// Quota Alert Deduplication
	HasQuotaAlertSent(ctx context.Context, driveID, level, periodKey string) (bool, error)
	RecordQuotaAlertSent(ctx context.Context, driveID, level, periodKey string, sentAt time.Time) error
}
