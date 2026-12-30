package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	// maxPasskeyChallenges 限制同時暫存的 Passkey 挑戰數上限，防止記憶體耗盡 DoS。
	maxPasskeyChallenges = 2048
)

type passkeyChallengeEntry struct {
	UserID    string
	Purpose   string // register | login
	ExpiresAt time.Time
}

// PasskeyChallengeStore 管理 WebAuthn Passkey 的短期一次性隨機 Challenge，防止重放攻擊。
type PasskeyChallengeStore struct {
	mu    sync.Mutex
	items map[string]passkeyChallengeEntry
	ttl   time.Duration
}

// NewPasskeyChallengeStore 建立 Passkey 挑戰管理器（預設 5 分鐘有效）。
func NewPasskeyChallengeStore(ttl time.Duration) *PasskeyChallengeStore {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &PasskeyChallengeStore{
		items: make(map[string]passkeyChallengeEntry),
		ttl:   ttl,
	}
}

// Issue 產生一個 Base64URL 編碼的 32-byte 隨機 Challenge。
func (s *PasskeyChallengeStore) Issue(userID, purpose string) (string, error) {
	ch, err := randomURLSafe(32)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	s.mu.Lock()
	for k, v := range s.items {
		if now.After(v.ExpiresAt) {
			delete(s.items, k)
		}
	}
	if len(s.items) >= maxPasskeyChallenges {
		s.mu.Unlock()
		return "", errors.New("目前 Passkey 驗證請求過多，請稍後再試")
	}
	s.items[ch] = passkeyChallengeEntry{
		UserID:    userID,
		Purpose:   purpose,
		ExpiresAt: now.Add(s.ttl),
	}
	s.mu.Unlock()
	return ch, nil
}

// VerifyClientDataJSON 驗證 WebAuthn clientDataJSON 的類型、挑戰碼與 Origin，防止重放與跨站偽造。
func VerifyClientDataJSON(clientDataB64, expectedType, expectedChallenge, expectedOrigin string) error {
	raw, err := decodeBase64Flexible(clientDataB64)
	if err != nil {
		return errors.New("無效的 clientDataJSON 編碼")
	}
	var cd struct {
		Type      string `json:"type"`
		Challenge string `json:"challenge"`
		Origin    string `json:"origin"`
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return errors.New("無法解析 clientDataJSON 結構")
	}
	if cd.Type != expectedType {
		return errors.New("WebAuthn clientData type 不符")
	}
	if strings.TrimSpace(cd.Challenge) != strings.TrimSpace(expectedChallenge) {
		return errors.New("WebAuthn clientData challenge 與簽發值不符")
	}
	if expectedOrigin != "" && !strings.EqualFold(strings.TrimRight(cd.Origin, "/"), strings.TrimRight(expectedOrigin, "/")) {
		return errors.New("WebAuthn clientData origin 與系統設定不符")
	}
	return nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.StdEncoding.DecodeString(s)
}

// Consume 驗證並一次性消耗 Challenge，確認用途與使用者吻合且未過期。
func (s *PasskeyChallengeStore) Consume(challenge, expectedUserID, expectedPurpose string) error {
	s.mu.Lock()
	entry, ok := s.items[challenge]
	delete(s.items, challenge)
	s.mu.Unlock()
	if !ok || time.Now().UTC().After(entry.ExpiresAt) {
		return errors.New("Passkey 驗證挑戰無效或已過期")
	}
	if expectedPurpose != "" && entry.Purpose != expectedPurpose {
		return errors.New("Passkey 挑戰用途不符")
	}
	if expectedUserID != "" && entry.UserID != expectedUserID {
		return errors.New("Passkey 挑戰使用者不符")
	}
	return nil
}
