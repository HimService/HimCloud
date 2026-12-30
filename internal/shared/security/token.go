package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TransferScope 定義短效傳輸憑證的允許操作範圍。
type TransferScope string

const (
	ScopeUpload       TransferScope = "upload"
	ScopeDownload     TransferScope = "download"
	ScopePreviewImage TransferScope = "preview_image"
	ScopePreviewMedia TransferScope = "preview_media"
)

// TransferClaims 綁定使用者、硬碟、節點、目標資源與期限，供 Node 獨立驗證。
type TransferClaims struct {
	UserID         string        `json:"user_id,omitempty"`
	DriveID        string        `json:"drive_id"`
	NodeID         string        `json:"node_id"`
	FileID         string        `json:"file_id,omitempty"`
	VersionID      string        `json:"version_id,omitempty"`
	UploadID       string        `json:"upload_id,omitempty"`
	Scope          TransferScope `json:"scope"`
	MaxBytes       int64         `json:"max_bytes,omitempty"`
	MaxFiles       int           `json:"max_files,omitempty"`
	MaxBytesPerSec int64         `json:"max_bps,omitempty"`
	IssuedAt       int64         `json:"iat"`
	ExpiresAt      int64         `json:"exp"`
}

// TokenSigner 負責簽發與驗證 HMAC-SHA256 短效傳輸憑證（Bearer Token 與 Signed URL 共用）。
// Master 模式（Panel 持有）會依 claims.NodeID 自動衍生節點專屬金鑰；
// Node 專屬模式（Node 持有）僅能驗證發給自己的憑證，確保單一節點金鑰外洩不會波及其他節點。
type TokenSigner struct {
	secret       []byte
	isNodeScoped bool
}

// NewTokenSigner 建立 Master 傳輸憑證簽署器（供 Panel 使用）。
func NewTokenSigner(secret string) (*TokenSigner, error) {
	if len(secret) < 16 {
		return nil, errors.New("簽章密鑰長度不得少於 16 字元")
	}
	return &TokenSigner{secret: []byte(secret), isNodeScoped: false}, nil
}

// NewNodeTokenSigner 建立節點專屬傳輸憑證簽署器（供 Node 使用由 Panel 下發的衍生金鑰）。
func NewNodeTokenSigner(derivedSecret string) (*TokenSigner, error) {
	if len(derivedSecret) < 16 {
		return nil, errors.New("節點簽章密鑰長度不得少於 16 字元")
	}
	return &TokenSigner{secret: []byte(derivedSecret), isNodeScoped: true}, nil
}

// DeriveNodeSecret 使用 HMAC-SHA256 從主簽章金鑰衍生單一節點專屬的傳輸簽章密鑰。
// 即使 nodeID 為空亦絕不回傳原始 masterSecret，強制透過領域隔離前綴衍生。
func DeriveNodeSecret(masterSecret, nodeID string) string {
	mac := hmac.New(sha256.New, []byte(masterSecret))
	if strings.TrimSpace(nodeID) == "" {
		mac.Write([]byte("mycloud:node-signing:__unscoped__"))
	} else {
		mac.Write([]byte("mycloud:node-signing:" + nodeID))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

// ForNode 回傳專屬於指定節點的 TokenSigner；若本身已是節點專屬簽署器則直接回傳。
func (s *TokenSigner) ForNode(nodeID string) *TokenSigner {
	if s.isNodeScoped || nodeID == "" {
		return s
	}
	return &TokenSigner{
		secret:       []byte(DeriveNodeSecret(string(s.secret), nodeID)),
		isNodeScoped: true,
	}
}

// Sign 將 TransferClaims 簽署為 URL-safe 字串（payload.signature）。
func (s *TokenSigner) Sign(claims TransferClaims, ttl time.Duration) (string, error) {
	now := time.Now().UTC()
	if claims.IssuedAt == 0 {
		claims.IssuedAt = now.Unix()
	}
	if claims.ExpiresAt == 0 {
		claims.ExpiresAt = now.Add(ttl).Unix()
	}

	raw, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("序列化憑證失敗: %w", err)
	}

	payload := base64.RawURLEncoding.EncodeToString(raw)
	sig := s.computeMACForNode(claims.NodeID, payload)
	return payload + "." + sig, nil
}

// Verify 驗證憑證簽章、有效期限與預期節點／範圍。
// 當為節點專屬簽章器或指定 expectedNodeID 時，先完成 HMAC 驗簽再解碼與反序列化 JSON（Verify-before-Parse）。
func (s *TokenSigner) Verify(token string, expectedNodeID string, expectedScope TransferScope) (*TransferClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, errors.New("無效的憑證格式")
	}

	// 若已知驗簽金鑰（節點專屬或呼叫端明確指定 expectedNodeID），於解析不可信 JSON 前即完成簽章驗證
	verifiedBeforeParse := false
	if s.isNodeScoped || expectedNodeID != "" {
		expectedSig := s.computeMACForNode(expectedNodeID, parts[0])
		if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expectedSig)) != 1 {
			return nil, errors.New("憑證簽章驗證失敗")
		}
		verifiedBeforeParse = true
	}

	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("解碼憑證內容失敗: %w", err)
	}

	var claims TransferClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return nil, fmt.Errorf("解析憑證內容失敗: %w", err)
	}

	if !verifiedBeforeParse {
		expectedSig := s.computeMACForNode(claims.NodeID, parts[0])
		if subtle.ConstantTimeCompare([]byte(parts[1]), []byte(expectedSig)) != 1 {
			return nil, errors.New("憑證簽章驗證失敗")
		}
	}

	if time.Now().UTC().Unix() > claims.ExpiresAt {
		return nil, errors.New("憑證已過期")
	}

	if expectedNodeID != "" && claims.NodeID != expectedNodeID {
		return nil, errors.New("憑證目標節點不符")
	}

	if expectedScope != "" && claims.Scope != expectedScope {
		return nil, errors.New("憑證操作權限不符")
	}

	return &claims, nil
}

func (s *TokenSigner) computeMACForNode(nodeID, payload string) string {
	key := s.secret
	if !s.isNodeScoped && nodeID != "" {
		key = []byte(DeriveNodeSecret(string(s.secret), nodeID))
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// GenerateRandomHex 產生指定位元組數的安全隨機十六進位字串（用於 Session ID、CSRF Token、Node Secret）。
func GenerateRandomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("產生隨機金鑰失敗: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// SHA256Hex 計算字串的 SHA-256 十六進位雜湊，用於資料庫儲存雜湊後的 Session/Enrollment Token。
func SHA256Hex(input string) string {
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEqual 常數時間比對兩個字串。
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
