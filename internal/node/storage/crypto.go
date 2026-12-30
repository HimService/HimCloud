package storage

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
)

var (
	// atRestMagicV1 為舊版靜態加密標頭（僅供向下相容解密既有物件）。
	atRestMagicV1 = [4]byte{'M', 'Y', 'C', '1'}
	// atRestMagicV2 為強化版靜態加密標頭：每個分塊皆以 AAD 綁定分塊序號與 EOF 旗標，防範重排、複製與截斷攻擊。
	atRestMagicV2 = [4]byte{'M', 'Y', 'C', '2'}
)

const encryptChunkSize = 64 * 1024 // 64 KiB 分塊 AES-256-GCM 串流加密

// AtRestEncryptor 提供可即時開關的 Node 端靜態加密包裝層（AES-256-GCM）。
// 寫入時採用 MYC2（含分塊序號與 EOF AAD 綁定）；讀取時自動偵測 MYC2 / MYC1 魔術標頭，確保舊物件與明文物件無縫共存。
type AtRestEncryptor struct {
	enabled atomic.Bool
	keyV1   [32]byte
	keyV2   [32]byte
}

// NewAtRestEncryptor 以節點專屬主金鑰衍生 256-bit AES 金鑰（V2 採 HMAC-SHA256 領域隔離衍生）。
func NewAtRestEncryptor(masterSecret string, enabled bool) *AtRestEncryptor {
	e := &AtRestEncryptor{
		keyV1: sha256.Sum256([]byte("mycloud:at-rest-aes256gcm:" + masterSecret)),
	}
	mac := hmac.New(sha256.New, []byte(masterSecret))
	mac.Write([]byte("mycloud:at-rest-aes256gcm:v2"))
	copy(e.keyV2[:], mac.Sum(nil))
	e.enabled.Store(enabled)
	return e
}

// SetEnabled 支援透過 Panel WSS 熱推送即時切換靜態加密開關。
func (e *AtRestEncryptor) SetEnabled(v bool) {
	e.enabled.Store(v)
}

// Enabled 回傳目前是否啟用新物件靜態加密。
func (e *AtRestEncryptor) Enabled() bool {
	return e.enabled.Load()
}

func buildChunkAAD(chunkIndex uint64, isFinal bool) [13]byte {
	var aad [13]byte
	copy(aad[:4], atRestMagicV2[:])
	binary.BigEndian.PutUint64(aad[4:12], chunkIndex)
	if isFinal {
		aad[12] = 1
	}
	return aad
}

// EncryptStream 若已啟用則以 64 KiB 分塊 AES-256-GCM（MYC2 + 分塊序號與 EOF AAD）寫入 dst；未啟用則直接透明複製。
func (e *AtRestEncryptor) EncryptStream(dst io.Writer, src io.Reader) (int64, error) {
	if !e.enabled.Load() {
		return io.Copy(dst, src)
	}
	block, err := aes.NewCipher(e.keyV2[:])
	if err != nil {
		return 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return 0, err
	}
	if _, err := dst.Write(atRestMagicV2[:]); err != nil {
		return 0, err
	}

	var totalPlain int64
	var chunkIndex uint64
	buf := make([]byte, encryptChunkSize)
	nonce := make([]byte, gcm.NonceSize())
	var lenBuf [4]byte

	writeChunk := func(plain []byte, isFinal bool) error {
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		aad := buildChunkAAD(chunkIndex, isFinal)
		ct := gcm.Seal(nil, nonce, plain, aad[:])
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(ct)))
		if _, err := dst.Write(nonce); err != nil {
			return err
		}
		if _, err := dst.Write(lenBuf[:]); err != nil {
			return err
		}
		if _, err := dst.Write(ct); err != nil {
			return err
		}
		chunkIndex++
		return nil
	}

	// 預讀機制：確切得知最後一塊以寫入 isFinal=true 的 AAD，防止截斷攻擊
	pending := make([]byte, 0, encryptChunkSize)
	for {
		n, readErr := src.Read(buf)
		if n > 0 {
			totalPlain += int64(n)
			if len(pending) > 0 {
				if err := writeChunk(pending, false); err != nil {
					return totalPlain, err
				}
			}
			pending = append(pending[:0], buf[:n]...)
		}
		if errors.Is(readErr, io.EOF) {
			if err := writeChunk(pending, true); err != nil {
				return totalPlain, err
			}
			break
		}
		if readErr != nil {
			return totalPlain, readErr
		}
	}
	return totalPlain, nil
}

// DecryptStream 自動偵測來源是否具備 MYC2 / MYC1 加密標頭：若是則串流解密並驗證完整性，否則直接輸出明文。
func (e *AtRestEncryptor) DecryptStream(dst io.Writer, src io.Reader) (int64, error) {
	var header [4]byte
	n, err := io.ReadFull(src, header[:])
	if err != nil {
		if errors.Is(err, io.EOF) {
			return 0, nil
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			written, wErr := dst.Write(header[:n])
			return int64(written), wErr
		}
		return 0, err
	}

	isV2 := bytes.Equal(header[:], atRestMagicV2[:])
	isV1 := !isV2 && bytes.Equal(header[:], atRestMagicV1[:])
	if !isV2 && !isV1 {
		// 非加密明文檔：將前 4 bytes 與剩餘串流無縫拼接輸出
		return io.Copy(dst, io.MultiReader(bytes.NewReader(header[:]), src))
	}

	key := e.keyV1[:]
	if isV2 {
		key = e.keyV2[:]
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return 0, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return 0, err
	}
	nonce := make([]byte, gcm.NonceSize())
	var lenBuf [4]byte
	var total int64
	var chunkIndex uint64
	sawFinal := false

	for {
		if _, err := io.ReadFull(src, nonce); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return total, fmt.Errorf("讀取加密區塊 Nonce 失敗: %w", err)
		}
		if sawFinal {
			return total, errors.New("密文在結尾標記後仍包含多餘資料（疑似遭竄改或附加）")
		}
		if _, err := io.ReadFull(src, lenBuf[:]); err != nil {
			return total, fmt.Errorf("讀取加密區塊長度失敗: %w", err)
		}
		ctLen := binary.BigEndian.Uint32(lenBuf[:])
		if ctLen == 0 || ctLen > encryptChunkSize+1024 {
			return total, errors.New("損毀或不合法的加密區塊長度")
		}
		ct := make([]byte, ctLen)
		if _, err := io.ReadFull(src, ct); err != nil {
			return total, fmt.Errorf("讀取密文區塊失敗: %w", err)
		}

		var plain []byte
		if isV2 {
			// 先以非結尾 AAD 驗證；若失敗則嘗試結尾 AAD（isFinal=true）
			aadNonFinal := buildChunkAAD(chunkIndex, false)
			plain, err = gcm.Open(nil, nonce, ct, aadNonFinal[:])
			if err != nil {
				aadFinal := buildChunkAAD(chunkIndex, true)
				plain, err = gcm.Open(nil, nonce, ct, aadFinal[:])
				if err != nil {
					return total, fmt.Errorf("靜態加密解密或驗證失敗（金鑰不符、分塊遭重排或資料損毀）: %w", err)
				}
				sawFinal = true
			}
		} else {
			plain, err = gcm.Open(nil, nonce, ct, nil)
			if err != nil {
				return total, fmt.Errorf("靜態加密解密或驗證失敗（金鑰不符或資料損毀）: %w", err)
			}
		}

		chunkIndex++
		if len(plain) > 0 {
			wn, err := dst.Write(plain)
			total += int64(wn)
			if err != nil {
				return total, err
			}
		}
	}

	if isV2 && !sawFinal {
		return total, errors.New("加密串流缺少結尾驗證區塊（檔案可能遭截斷）")
	}
	return total, nil
}
