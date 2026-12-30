package platform

import "sync"

// MemoryCredentialStore 記憶體憑證實作，供單元測試注入使用，避免測試污染系統憑證管理員。
type MemoryCredentialStore struct {
	mu   sync.RWMutex
	data map[string]string
}

// NewMemoryCredentialStore 建立記憶體憑證儲存。
func NewMemoryCredentialStore() *MemoryCredentialStore {
	return &MemoryCredentialStore{data: make(map[string]string)}
}

func (m *MemoryCredentialStore) Set(accountID, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[accountID] = secret
	return nil
}

func (m *MemoryCredentialStore) Get(accountID string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.data[accountID], nil
}

func (m *MemoryCredentialStore) Delete(accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, accountID)
	return nil
}
