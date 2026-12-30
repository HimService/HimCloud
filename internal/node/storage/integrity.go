package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DiskObjectInfo 描述磁碟上單一實體物件的狀態（供孤兒物件 GC 與巡檢使用）。
type DiskObjectInfo struct {
	ObjectID  string    `json:"object_id"`
	SizeBytes int64     `json:"size_bytes"`
	ModTime   time.Time `json:"mod_time"`
}

// ListDiskObjects 遞迴掃描 storage/objects 分片子目錄並回傳所有實體物件清單（忽略暫存 .tmp 檔）。
func (m *Manager) ListDiskObjects() ([]DiskObjectInfo, error) {
	dir := filepath.Join(m.rootPath, "objects")
	if _, err := os.Stat(dir); err != nil {
		if os.IsNotExist(err) {
			return []DiskObjectInfo{}, nil
		}
		return nil, fmt.Errorf("讀取物件目錄失敗: %w", err)
	}
	out := make([]DiskObjectInfo, 0)
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, ".") || name == "_invalid" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, DiskObjectInfo{
			ObjectID:  name,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC(),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("掃描物件目錄失敗: %w", err)
	}
	return out, nil
}

// ComputeObjectSHA256 串流讀取磁碟物件並計算實際 SHA-256 與位元組大小（供 Bit-Rot 巡檢使用）。
func (m *Manager) ComputeObjectSHA256(objectID string) (string, int64, error) {
	p := m.ObjectPath(objectID)
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, fmt.Errorf("計算物件雜湊失敗: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
