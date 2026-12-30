package domain

import (
	"context"
	"time"
)

// FileTag 代表附加於檔案或資料夾上的自訂標籤。
type FileTag struct {
	FileID    string    `json:"file_id"`
	UserID    string    `json:"user_id"`
	Tag       string    `json:"tag"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
}

// FTSSearchHit 代表全文檢索命中結果。
type FTSSearchHit struct {
	FileID   string `json:"file_id"`
	DriveID  string `json:"drive_id"`
	FileName string `json:"file_name"`
	Snippet  string `json:"snippet"`
}

// OIDCIdentity 記錄使用者與外部 OIDC Provider 的綁定關係（Phase 4）。
type OIDCIdentity struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Issuer    string    `json:"issuer"`
	Subject   string    `json:"subject"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// PasskeyCredential 記錄使用者註冊的 WebAuthn Passkey 公鑰憑證（Phase 4）。
type PasskeyCredential struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Name         string    `json:"name"`
	CredentialID string    `json:"credential_id"`
	PublicKeyB64 string    `json:"public_key_b64"`
	SignCount    uint32    `json:"sign_count"`
	CreatedAt    time.Time `json:"created_at"`
}

// ReplicaRecord 記錄多節點副本同步狀態（Phase 6）。
type ReplicaRecord struct {
	ID           string    `json:"id"`
	ObjectID     string    `json:"object_id"`
	SourceNodeID string    `json:"source_node_id"`
	TargetNodeID string    `json:"target_node_id"`
	Status       string    `json:"status"` // pending | synced | failed
	LastError    string    `json:"last_error,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// V6Store 定義 Phase 3～6（標籤、FTS5 全文檢索、OIDC/Passkey、多節點副本）持久化介面。
type V6Store interface {
	// Tags & FTS5
	AddFileTag(ctx context.Context, tag *FileTag) error
	RemoveFileTag(ctx context.Context, fileID, userID, tag string) error
	ListFileTags(ctx context.Context, fileID string) ([]FileTag, error)
	ListUserTags(ctx context.Context, userID string) ([]string, error)
	IndexFileText(ctx context.Context, fileID, driveID, fileName, content string) error
	SearchFilesFTS(ctx context.Context, userID, query string, limit int) ([]FTSSearchHit, error)

	// OIDC & Passkey (Phase 4)
	BindOIDCIdentity(ctx context.Context, id *OIDCIdentity) error
	FindUserIDByOIDC(ctx context.Context, issuer, subject string) (string, error)
	SavePasskey(ctx context.Context, cred *PasskeyCredential) error
	ListPasskeysByUser(ctx context.Context, userID string) ([]PasskeyCredential, error)
	GetPasskeyByCredentialID(ctx context.Context, credID string) (*PasskeyCredential, error)
	DeletePasskey(ctx context.Context, id, userID string) error

	// Multi-Node Replication (Phase 6)
	UpsertReplica(ctx context.Context, rec *ReplicaRecord) error
	ListReplicasByObject(ctx context.Context, objectID string) ([]ReplicaRecord, error)
	ListPendingReplicas(ctx context.Context, limit int) ([]ReplicaRecord, error)
}
