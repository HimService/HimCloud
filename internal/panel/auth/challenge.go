package auth

import (
	"errors"
	"sync"
	"time"

	"github.com/mycloud/mycloud/internal/shared/security"
)

const (
	// DefaultTwoFactorChallengeTTL 兩階段登入暫時驗證憑證的預設有效時間。
	DefaultTwoFactorChallengeTTL = 5 * time.Minute
	// DefaultTwoFactorMaxAttempts 單一 2FA 驗證憑證允許的最大連續錯誤次數。
	DefaultTwoFactorMaxAttempts = 5
)

var (
	// ErrChallengeInvalid 表示 2FA 驗證工作階段不存在、已過期或已失效。
	ErrChallengeInvalid = errors.New("2FA 驗證工作階段已過期或無效，請重新登入")
	// ErrChallengeLocked 表示 2FA 驗證失敗次數過多，工作階段已自動撤銷。
	ErrChallengeLocked = errors.New("雙因素驗證碼錯誤次數過多，請重新登入")
	// ErrInvalidTOTPCode 表示輸入的 6 位數 TOTP 驗證碼不正確。
	ErrInvalidTOTPCode = errors.New("雙因素驗證碼錯誤")
)

// TwoFactorChallenge 儲存第一階段帳密驗證通過後、等待第二階段 2FA 驗證的短期狀態。
type TwoFactorChallenge struct {
	UserID     string
	Username   string
	ClientIP   string
	UserAgent  string
	Attempts   int
	MaxAttempt int
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

// TwoFactorChallengeStore 以記憶體併發安全方式管理一次性 2FA 登入挑戰憑證。
// 僅儲存憑證的 SHA-256 雜湊，避免記憶體傾印時直接暴露明文憑證。
type TwoFactorChallengeStore struct {
	mu          sync.Mutex
	ttl         time.Duration
	maxAttempts int
	items       map[string]*TwoFactorChallenge
}

// NewTwoFactorChallengeStore 建立 2FA 挑戰憑證儲存器。
func NewTwoFactorChallengeStore(ttl time.Duration, maxAttempts int) *TwoFactorChallengeStore {
	if ttl <= 0 {
		ttl = DefaultTwoFactorChallengeTTL
	}
	if maxAttempts <= 0 {
		maxAttempts = DefaultTwoFactorMaxAttempts
	}
	return &TwoFactorChallengeStore{
		ttl:         ttl,
		maxAttempts: maxAttempts,
		items:       make(map[string]*TwoFactorChallenge),
	}
}

// Create 為已通過第一階段帳密驗證的使用者建立一次性 2FA 挑戰憑證。
func (s *TwoFactorChallengeStore) Create(userID, username, clientIP, userAgent string) (string, time.Time, error) {
	rawToken, err := security.GenerateRandomHex(32)
	if err != nil {
		return "", time.Time{}, err
	}

	now := time.Now().UTC()
	exp := now.Add(s.ttl)
	hash := security.SHA256Hex(rawToken)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	s.items[hash] = &TwoFactorChallenge{
		UserID:     userID,
		Username:   username,
		ClientIP:   clientIP,
		UserAgent:  userAgent,
		Attempts:   0,
		MaxAttempt: s.maxAttempts,
		CreatedAt:  now,
		ExpiresAt:  exp,
	}
	return rawToken, exp, nil
}

// Peek 查詢有效的 2FA 挑戰憑證（不消耗），若不存在或已過期則回傳 ErrChallengeInvalid。
func (s *TwoFactorChallengeStore) Peek(rawToken string) (*TwoFactorChallenge, error) {
	if rawToken == "" {
		return nil, ErrChallengeInvalid
	}
	now := time.Now().UTC()
	hash := security.SHA256Hex(rawToken)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)

	item, ok := s.items[hash]
	if !ok || now.After(item.ExpiresAt) {
		delete(s.items, hash)
		return nil, ErrChallengeInvalid
	}
	cp := *item
	return &cp, nil
}

// RecordFailure 遞增失敗次數；若達到上限則立即撤銷該挑戰憑證並回傳 revoked=true。
func (s *TwoFactorChallengeStore) RecordFailure(rawToken string) (remaining int, revoked bool) {
	if rawToken == "" {
		return 0, true
	}
	now := time.Now().UTC()
	hash := security.SHA256Hex(rawToken)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)

	item, ok := s.items[hash]
	if !ok || now.After(item.ExpiresAt) {
		delete(s.items, hash)
		return 0, true
	}

	item.Attempts++
	if item.Attempts >= item.MaxAttempt {
		delete(s.items, hash)
		return 0, true
	}
	return item.MaxAttempt - item.Attempts, false
}

// Consume 單次消費並移除挑戰憑證，確保同一憑證無法被重放使用。
func (s *TwoFactorChallengeStore) Consume(rawToken string) (*TwoFactorChallenge, error) {
	if rawToken == "" {
		return nil, ErrChallengeInvalid
	}
	now := time.Now().UTC()
	hash := security.SHA256Hex(rawToken)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)

	item, ok := s.items[hash]
	if !ok || now.After(item.ExpiresAt) {
		delete(s.items, hash)
		return nil, ErrChallengeInvalid
	}
	delete(s.items, hash)
	cp := *item
	return &cp, nil
}

func (s *TwoFactorChallengeStore) pruneLocked(now time.Time) {
	for k, v := range s.items {
		if now.After(v.ExpiresAt) {
			delete(s.items, k)
		}
	}
}
