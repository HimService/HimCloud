package storage

import (
	"bytes"
	"testing"
)

func TestAtRestEncryptorToggleAndPlaintextCompatibility(t *testing.T) {
	enc := NewAtRestEncryptor("node-secret-key", true)
	plain := bytes.Repeat([]byte("MyCloud AES-256-GCM 靜態加密測試資料！"), 3000)

	var cipherBuf bytes.Buffer
	if _, err := enc.EncryptStream(&cipherBuf, bytes.NewReader(plain)); err != nil {
		t.Fatalf("加密失敗: %v", err)
	}
	if bytes.Equal(cipherBuf.Bytes(), plain) {
		t.Fatal("啟用加密後密文不應與明文相同")
	}

	var decrypted bytes.Buffer
	if _, err := enc.DecryptStream(&decrypted, bytes.NewReader(cipherBuf.Bytes())); err != nil {
		t.Fatalf("解密失敗: %v", err)
	}
	if !bytes.Equal(decrypted.Bytes(), plain) {
		t.Fatal("解密後內容應與原始明文完全一致")
	}

	// 關閉靜態加密開關後，新寫入為明文，但舊加密檔仍可正常解密，明文檔也能透明讀取
	enc.SetEnabled(false)
	var plainOut bytes.Buffer
	if _, err := enc.EncryptStream(&plainOut, bytes.NewReader([]byte("legacy plain"))); err != nil {
		t.Fatalf("明文寫入失敗: %v", err)
	}
	var readBack bytes.Buffer
	if _, err := enc.DecryptStream(&readBack, bytes.NewReader(plainOut.Bytes())); err != nil {
		t.Fatalf("讀取明文失敗: %v", err)
	}
	if readBack.String() != "legacy plain" {
		t.Fatalf("明文讀取不符: %s", readBack.String())
	}

	// 錯誤金鑰解密應驗證失敗
	wrongEnc := NewAtRestEncryptor("wrong-key", true)
	var bad bytes.Buffer
	if _, err := wrongEnc.DecryptStream(&bad, bytes.NewReader(cipherBuf.Bytes())); err == nil {
		t.Fatal("錯誤金鑰不應通過 GCM 認證解密")
	}
}
