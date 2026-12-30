package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mycloud/mycloud/internal/shared/protocol"
)

const (
	bytesPerGiB int64 = 1024 * 1024 * 1024
	// streamWriteBufSize 為每次批次寫入磁碟的緩衝大小（1 MiB），
	// 在降低記憶體峰值與避免細碎隨機 I/O 之間取得最佳平衡。
	streamWriteBufSize = 1024 * 1024
	// idleUploadHandleTTL 控制閒置暫存檔控制代碼的自動關閉時間，避免中斷上傳造成 FD 洩漏。
	idleUploadHandleTTL = 2 * time.Minute
)

// ErrChunkTooLarge 表示單一分片資料超過系統允許上限。
var ErrChunkTooLarge = errors.New("單一分片大小超過上限")

var streamBufPool = sync.Pool{
	New: func() any {
		buf := make([]byte, streamWriteBufSize)
		return &buf
	},
}

type cachedUploadHandle struct {
	file     *os.File
	lastUsed time.Time
}

// Manager 負責管理 Node 實體儲存目錄、WriteAt 零雙倍空間暫存檔與物件原子更名。
type Manager struct {
	rootPath      string
	limitBytes    atomic.Int64
	reservedBytes atomic.Int64
	uploadLocks   sync.Map // map[string]*sync.Mutex，序列化同一個 .upload 檔在 exFAT/Windows 下的磁碟寫入
	uploadHandles sync.Map // map[string]*cachedUploadHandle，重用開啟中的 .upload 檔案控制代碼
}

func (m *Manager) lockUpload(uploadID string) func() {
	val, _ := m.uploadLocks.LoadOrStore(uploadID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// getOrOpenUploadHandleLocked 須在持有 uploadID 鎖時呼叫，重用已開啟的 .upload 控制代碼以減少重複開關檔開銷。
func (m *Manager) getOrOpenUploadHandleLocked(uploadID string) (*os.File, error) {
	if val, ok := m.uploadHandles.Load(uploadID); ok {
		h := val.(*cachedUploadHandle)
		h.lastUsed = time.Now()
		return h.file, nil
	}
	// 順手清理長時間閒置的暫存檔控制代碼，防止異常斷線導致 FD 洩漏
	m.evictIdleUploadHandles(uploadID)

	p := m.UploadTempPath(uploadID)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("開啟暫存檔失敗: %w", err)
	}
	m.uploadHandles.Store(uploadID, &cachedUploadHandle{
		file:     f,
		lastUsed: time.Now(),
	})
	return f, nil
}

// closeUploadHandleLocked 須在持有 uploadID 鎖時呼叫，確保 Windows 下 Rename/Remove 前釋放檔案鎖定。
func (m *Manager) closeUploadHandleLocked(uploadID string) {
	if val, ok := m.uploadHandles.LoadAndDelete(uploadID); ok {
		h := val.(*cachedUploadHandle)
		_ = h.file.Close()
	}
}

// evictIdleUploadHandles 嘗試非阻塞地回收閒置超過 TTL 的暫存檔控制代碼。
func (m *Manager) evictIdleUploadHandles(skipUploadID string) {
	now := time.Now()
	m.uploadHandles.Range(func(key, value any) bool {
		id := key.(string)
		if id == skipUploadID {
			return true
		}
		h := value.(*cachedUploadHandle)
		if now.Sub(h.lastUsed) < idleUploadHandleTTL {
			return true
		}
		if lockVal, ok := m.uploadLocks.Load(id); ok {
			mu := lockVal.(*sync.Mutex)
			if mu.TryLock() {
				if cur, exists := m.uploadHandles.Load(id); exists && now.Sub(cur.(*cachedUploadHandle).lastUsed) >= idleUploadHandleTTL {
					m.closeUploadHandleLocked(id)
				}
				mu.Unlock()
			}
		}
		return true
	})
}

// NewManager 建立儲存管理器並初始化所需的標準目錄結構。
func NewManager(rootPath string, limitGB int64, reservedGB int64) (*Manager, error) {
	subDirs := []string{
		"objects",
		"uploads",
		"previews",
		"versions",
		"trash",
		"tmp",
	}

	for _, sub := range subDirs {
		target := filepath.Join(rootPath, sub)
		if err := os.MkdirAll(target, 0o755); err != nil {
			return nil, fmt.Errorf("建立儲存子目錄失敗 (%s): %w", target, err)
		}
	}

	mgr := &Manager{
		rootPath: rootPath,
	}
	mgr.limitBytes.Store(limitGB * bytesPerGiB)
	mgr.reservedBytes.Store(reservedGB * bytesPerGiB)
	return mgr, nil
}

// UpdateLimits 執行期安全熱更新節點容量上限與系統保留空間（bytes），避免與統計讀取發生 Data Race。
func (m *Manager) UpdateLimits(limitBytes, reservedBytes int64) {
	if limitBytes > 0 {
		m.limitBytes.Store(limitBytes)
	}
	if reservedBytes >= 0 {
		m.reservedBytes.Store(reservedBytes)
	}
}

// Limits 回傳目前生效的容量上限與系統保留空間（bytes）。
func (m *Manager) Limits() (limitBytes, reservedBytes int64) {
	return m.limitBytes.Load(), m.reservedBytes.Load()
}

// Close 關閉所有快取中的暫存檔控制代碼，供服務優雅關機與測試清理時釋放檔案鎖定。
func (m *Manager) Close() {
	m.uploadHandles.Range(func(key, value any) bool {
		id := key.(string)
		unlock := m.lockUpload(id)
		m.closeUploadHandleLocked(id)
		unlock()
		return true
	})
}

// RootPath 回傳儲存根目錄。
func (m *Manager) RootPath() string {
	return m.rootPath
}

// isValidStorageID 驗證儲存物件／上傳工作識別碼僅包含安全字元，嚴格阻絕 `.`、`..` 與路徑分隔符。
func isValidStorageID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ObjectPath 依據 Object ID 產生兩層雜湊分目錄路徑，防止單一資料夾過載並阻絕路徑穿越。
func (m *Manager) ObjectPath(objectID string) string {
	if !isValidStorageID(objectID) {
		return filepath.Join(m.rootPath, "objects", "_invalid")
	}
	if len(objectID) < 4 {
		return filepath.Join(m.rootPath, "objects", objectID)
	}
	return filepath.Join(m.rootPath, "objects", objectID[:2], objectID[2:4], objectID)
}

// UploadTempPath 回傳指定上傳工作的單一暫存檔案路徑（.upload）。
func (m *Manager) UploadTempPath(uploadID string) string {
	if !isValidStorageID(uploadID) {
		return filepath.Join(m.rootPath, "uploads", "_invalid.upload")
	}
	return filepath.Join(m.rootPath, "uploads", uploadID+".upload")
}

// PrepareUploadFile 建立空的 .upload 暫存檔（避免預先填零造成 I/O 卡頓，改由 WriteAt 寫入指定位移）。
func (m *Manager) PrepareUploadFile(uploadID string, totalBytes int64) error {
	if !isValidStorageID(uploadID) {
		return errors.New("無效的上傳識別碼")
	}
	p := m.UploadTempPath(uploadID)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return fmt.Errorf("建立暫存檔失敗: %w", err)
	}
	defer f.Close()
	if totalBytes == 0 {
		return f.Truncate(0)
	}
	return nil
}

// WriteChunkAt 將分片資料直接寫入暫存檔的指定 Offset，同步計算分片 SHA-256 並避免雙倍磁碟空間消耗。
func (m *Manager) WriteChunkAt(uploadID string, offset int64, data []byte) (string, error) {
	sum := sha256.Sum256(data)
	hashHex := hex.EncodeToString(sum[:])

	// 序列化同一上傳檔的磁碟寫入，防止在 Windows / exFAT（不支援稀疏檔）多執行緒跳躍寫入互相覆蓋或卡鎖
	unlock := m.lockUpload(uploadID)
	defer unlock()

	f, err := m.getOrOpenUploadHandleLocked(uploadID)
	if err != nil {
		return "", err
	}

	n, err := f.WriteAt(data, offset)
	if err != nil {
		m.closeUploadHandleLocked(uploadID)
		return "", fmt.Errorf("寫入分片失敗 (offset=%d): %w", offset, err)
	}
	if n != len(data) {
		return "", fmt.Errorf("分片寫入位元組數不符: 預期=%d 實際=%d", len(data), n)
	}
	return hashHex, nil
}

// WriteChunkStreamAt 以 1 MiB 固定緩衝區串流讀取網路分片，邊計算 SHA-256 邊寫入指定位移。
// 網路讀取期間不持有檔案鎖，僅在累積達 1 MiB（或結束）時短暫加鎖落盤，兼顧低記憶體峰值、高併發與低延遲。
func (m *Manager) WriteChunkStreamAt(uploadID string, offset int64, r io.Reader, maxBytes int64) (int64, string, error) {
	bufPtr := streamBufPool.Get().(*[]byte)
	defer streamBufPool.Put(bufPtr)
	buf := *bufPtr

	hasher := sha256.New()
	var totalWritten int64

	for {
		// 嘗試填滿 1 MiB 緩衝區，減少高延遲連線下的細碎 WriteAt 與鎖競爭
		n, rErr := readFullOrEOF(r, buf)
		if n > 0 {
			if maxBytes >= 0 && totalWritten+int64(n) > maxBytes {
				return totalWritten, "", ErrChunkTooLarge
			}
			_, _ = hasher.Write(buf[:n])

			unlock := m.lockUpload(uploadID)
			f, err := m.getOrOpenUploadHandleLocked(uploadID)
			if err != nil {
				unlock()
				return totalWritten, "", err
			}
			wn, wErr := f.WriteAt(buf[:n], offset+totalWritten)
			if wErr != nil {
				m.closeUploadHandleLocked(uploadID)
				unlock()
				return totalWritten, "", fmt.Errorf("寫入分片失敗 (offset=%d): %w", offset+totalWritten, wErr)
			}
			unlock()

			if wn != n {
				return totalWritten, "", fmt.Errorf("分片寫入位元組數不符: 預期=%d 實際=%d", n, wn)
			}
			totalWritten += int64(wn)
		}

		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return totalWritten, "", fmt.Errorf("讀取分片串流失敗: %w", rErr)
		}
	}

	return totalWritten, hex.EncodeToString(hasher.Sum(nil)), nil
}

// readFullOrEOF 盡可能將 r 讀滿至 buf，直到填滿或遇到 EOF／錯誤。
func readFullOrEOF(r io.Reader, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
		if n == 0 {
			break
		}
	}
	return total, nil
}

// VerifyChunkRange 讀取暫存檔指定區間並計算 SHA-256，同時將資料餵入整檔 hasher 以達成單次串流複驗。
func (m *Manager) VerifyTempFileAndPromote(
	uploadID string,
	objectID string,
	chunkSize int64,
	expectedChunks []struct {
		Index  int
		Size   int64
		SHA256 string
	},
	onProgress func(bytesRead int64),
) (string, error) {
	// 校驗與轉正前先關閉快取中的寫入控制代碼，避免 Windows 鎖檔導致 os.Rename 失敗
	unlock := m.lockUpload(uploadID)
	m.closeUploadHandleLocked(uploadID)
	unlock()

	tempPath := m.UploadTempPath(uploadID)
	f, err := os.Open(tempPath)
	if err != nil {
		return "", fmt.Errorf("開啟暫存檔進行校驗失敗: %w", err)
	}

	wholeHasher := sha256.New()
	var totalRead int64
	buf := make([]byte, 256*1024) // 256 KiB 串流緩衝，嚴格控管記憶體使用量

	for _, ch := range expectedChunks {
		offset := int64(ch.Index) * chunkSize
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			_ = f.Close()
			return "", fmt.Errorf("定位分片 %d 失敗: %w", ch.Index, err)
		}

		chunkHasher := sha256.New()
		remaining := ch.Size
		for remaining > 0 {
			toRead := int64(len(buf))
			if remaining < toRead {
				toRead = remaining
			}
			n, rErr := f.Read(buf[:toRead])
			if n > 0 {
				_, _ = chunkHasher.Write(buf[:n])
				_, _ = wholeHasher.Write(buf[:n])
				remaining -= int64(n)
				totalRead += int64(n)
				if onProgress != nil {
					onProgress(totalRead)
				}
			}
			if rErr != nil {
				if rErr == io.EOF && remaining == 0 {
					break
				}
				_ = f.Close()
				return "", fmt.Errorf("讀取分片 %d 失敗: %w", ch.Index, rErr)
			}
		}

		actualChunkHash := hex.EncodeToString(chunkHasher.Sum(nil))
		if ch.SHA256 != "" && actualChunkHash != ch.SHA256 {
			_ = f.Close()
			return "", fmt.Errorf("分片 %d 磁碟複驗不一致 (預期=%s 實際=%s)", ch.Index, ch.SHA256, actualChunkHash)
		}
	}

	if err := f.Close(); err != nil {
		return "", err
	}

	// 同磁碟原子更名為正式物件（零複製、零雙倍空間）
	objPath := m.ObjectPath(objectID)
	if err := os.MkdirAll(filepath.Dir(objPath), 0o755); err != nil {
		return "", fmt.Errorf("建立物件目錄失敗: %w", err)
	}
	if err := os.Rename(tempPath, objPath); err != nil {
		return "", fmt.Errorf("將暫存檔轉正為正式物件失敗: %w", err)
	}
	m.uploadLocks.Delete(uploadID)

	return hex.EncodeToString(wholeHasher.Sum(nil)), nil
}

// RemoveUploadTemp 清理取消或過期的暫存檔。
func (m *Manager) RemoveUploadTemp(uploadID string) error {
	unlock := m.lockUpload(uploadID)
	m.closeUploadHandleLocked(uploadID)
	unlock()
	m.uploadLocks.Delete(uploadID)
	err := os.Remove(m.UploadTempPath(uploadID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// DeleteObjectFile 永久移除實體物件檔案。
func (m *Manager) DeleteObjectFile(objectID string) error {
	err := os.Remove(m.ObjectPath(objectID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// OpenObject 開啟正式物件供 HTTP Range 串流下載（絕不整檔載入 RAM）。
func (m *Manager) OpenObject(objectID string) (*os.File, os.FileInfo, error) {
	p := m.ObjectPath(objectID)
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

// VerifyObjectSHA256 串流重算實體物件 SHA-256 供背景完整性檢查使用。
func (m *Manager) VerifyObjectSHA256(objectID string) (string, error) {
	f, _, err := m.OpenObject(objectID)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, 256*1024)
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// BuildStats 收集目前容器／行程可見的記憶體與容量統計。
func (m *Manager) BuildStats(nodeID string, version string, usedBytes, trashBytes, versionBytes, uploadReservedBytes int64, activeUploads, activeDownloads int) protocol.NodeStats {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	physical := m.limitBytes.Load()
	usableLimit := physical - m.reservedBytes.Load()
	if usableLimit < 0 {
		usableLimit = 0
	}

	consumed := usedBytes + trashBytes + versionBytes + uploadReservedBytes
	available := usableLimit - consumed
	if available < 0 {
		available = 0
	}

	return protocol.NodeStats{
		NodeID:          nodeID,
		Version:         version,
		CPUPercent:      0,
		MemoryUsedBytes: memStats.Alloc,
		MemoryMaxBytes:  memStats.Sys,
		ActiveUploads:   activeUploads,
		ActiveDownloads: activeDownloads,
		Capacity: protocol.CapacityBreakdown{
			PhysicalBytes:  physical,
			AllocatedBytes: usedBytes + uploadReservedBytes,
			UsedBytes:      usedBytes,
			ReservedBytes:  uploadReservedBytes,
			TrashBytes:     trashBytes,
			VersionBytes:   versionBytes,
			AvailableBytes: available,
		},
		ReportedAt: time.Now().UTC(),
	}
}
