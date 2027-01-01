package domain

import (
	"context"
	"net/netip"
	"strings"
	"time"
)

// ApplicationAPIKeyPrefix 固定用於區分管理員應用程式金鑰與個人用戶金鑰（mc_）。
const ApplicationAPIKeyPrefix = "mca_"

// ApplicationAPIScope 定義所有受支援的 Application API 細粒度權限範圍。
var AllowedApplicationAPIScopes = []string{
	"*",
	"overview:read",
	"users:read",
	"users:write",
	"drives:read",
	"drives:write",
	"plans:read",
	"plans:write",
	"nodes:read",
	"nodes:write",
	"redeem:read",
	"redeem:write",
	"invites:read",
	"invites:write",
	"audit:read",
}

// IsValidApplicationAPIScope 檢查傳入的權限名稱是否屬於系統白名單。
func IsValidApplicationAPIScope(scope string) bool {
	s := strings.ToLower(strings.TrimSpace(scope))
	for _, allowed := range AllowedApplicationAPIScopes {
		if allowed == s {
			return true
		}
	}
	return false
}

// ApplicationAPIKey 代表由管理員於後台簽發、供外部系統／開發者串接的應用程式金鑰。
type ApplicationAPIKey struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Prefix      string     `json:"prefix"`
	KeyHash     string     `json:"-"`
	Scopes      []string   `json:"scopes"`
	AllowedIPs  []string   `json:"allowed_ips,omitempty"`
	IsActive    bool       `json:"is_active"`
	CreatedBy   string     `json:"created_by"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP  string     `json:"last_used_ip,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// HasScope 檢查此應用程式金鑰是否具備指定權限；空清單一律視為無權限以符合最小權限原則。
func (k *ApplicationAPIKey) HasScope(scope string) bool {
	if k == nil || len(k.Scopes) == 0 {
		return false
	}
	target := strings.ToLower(strings.TrimSpace(scope))
	for _, s := range k.Scopes {
		cur := strings.ToLower(strings.TrimSpace(s))
		if cur == "*" || cur == target {
			return true
		}
	}
	return false
}

// IsExpired 檢查此應用程式金鑰是否已超過有效期限。
func (k *ApplicationAPIKey) IsExpired(now time.Time) bool {
	if k == nil || k.ExpiresAt == nil {
		return false
	}
	return now.After(*k.ExpiresAt)
}

// AllowsIP 驗證來源 IP 是否符合白名單（支援單一 IP 與 CIDR 網段）；白名單為空時代表不限制來源 IP。
func (k *ApplicationAPIKey) AllowsIP(rawIP string) bool {
	if k == nil {
		return false
	}
	if len(k.AllowedIPs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(rawIP))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, entry := range k.AllowedIPs {
		item := strings.TrimSpace(entry)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			if prefix, err := netip.ParsePrefix(item); err == nil && prefix.Contains(addr) {
				return true
			}
		} else if allowedAddr, err := netip.ParseAddr(item); err == nil && allowedAddr.Unmap() == addr {
			return true
		}
	}
	return false
}

// ApplicationAPIStore 定義 Application API 金鑰的持久化介面，供 SQLite 與外部資料庫實作。
type ApplicationAPIStore interface {
	CreateApplicationAPIKey(ctx context.Context, k *ApplicationAPIKey) error
	GetApplicationAPIKeyByHash(ctx context.Context, keyHash string) (*ApplicationAPIKey, error)
	GetApplicationAPIKeyByID(ctx context.Context, id string) (*ApplicationAPIKey, error)
	ListApplicationAPIKeys(ctx context.Context) ([]ApplicationAPIKey, error)
	UpdateApplicationAPIKey(ctx context.Context, k *ApplicationAPIKey) error
	DeleteApplicationAPIKey(ctx context.Context, id string) error
	TouchApplicationAPIKey(ctx context.Context, id, clientIP string, at time.Time) error
}
