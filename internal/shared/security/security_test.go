package security_test

import (
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	hash, err := security.HashPassword("MyCloudStrongPass!123")
	if err != nil {
		t.Fatalf("HashPassword 失敗: %v", err)
	}

	ok, err := security.VerifyPassword("MyCloudStrongPass!123", hash)
	if err != nil || !ok {
		t.Fatalf("正確密碼應驗證通過, ok=%v err=%v", ok, err)
	}

	ok, err = security.VerifyPassword("WrongPassword!123", hash)
	if err != nil || ok {
		t.Fatalf("錯誤密碼不應通過驗證, ok=%v err=%v", ok, err)
	}

	if _, err := security.HashPassword("short"); err == nil {
		t.Fatal("少於 8 字元的密碼應回傳錯誤")
	}
}

func TestTransferTokenSigner(t *testing.T) {
	signer, err := security.NewTokenSigner("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("建立 TokenSigner 失敗: %v", err)
	}

	token, err := signer.Sign(security.TransferClaims{
		UserID:   "user-001",
		DriveID:  "drive-001",
		NodeID:   "tw-01",
		UploadID: "upload-001",
		Scope:    security.ScopeUpload,
		MaxBytes: 1024 * 1024,
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發憑證失敗: %v", err)
	}

	claims, err := signer.Verify(token, "tw-01", security.ScopeUpload)
	if err != nil {
		t.Fatalf("驗證有效憑證失敗: %v", err)
	}
	if claims.UploadID != "upload-001" {
		t.Fatalf("預期 upload_id=upload-001, 實際=%s", claims.UploadID)
	}

	// 節點不符應失敗
	if _, err := signer.Verify(token, "jp-01", security.ScopeUpload); err == nil {
		t.Fatal("節點不符時應拒絕憑證")
	}

	// 權限範圍不符應失敗
	if _, err := signer.Verify(token, "tw-01", security.ScopeDownload); err == nil {
		t.Fatal("操作權限不符時應拒絕憑證")
	}

	// 已過期憑證應失敗
	expiredToken, _ := signer.Sign(security.TransferClaims{
		DriveID:   "drive-001",
		NodeID:    "tw-01",
		Scope:     security.ScopeDownload,
		ExpiresAt: time.Now().UTC().Add(-10 * time.Second).Unix(),
	}, time.Second)
	if _, err := signer.Verify(expiredToken, "tw-01", security.ScopeDownload); err == nil {
		t.Fatal("過期憑證應驗證失敗")
	}
}

func TestRedactURLQuery(t *testing.T) {
	raw := "/node/api/v1/files/f1/content?token=supersecret123&download=1"
	redacted := logging.RedactURLQuery(raw)
	if redacted == raw {
		t.Fatalf("未遮蔽敏感查詢參數: %s", redacted)
	}
}

func TestPerNodeDerivedTokenIsolation(t *testing.T) {
	masterSecret := "master-secret-0123456789abcdef0123456789"
	master, err := security.NewTokenSigner(masterSecret)
	if err != nil {
		t.Fatalf("建立 Master Signer 失敗: %v", err)
	}

	twSigner, err := security.NewNodeTokenSigner(security.DeriveNodeSecret(masterSecret, "tw-01"))
	if err != nil {
		t.Fatalf("建立 tw-01 Node Signer 失敗: %v", err)
	}
	jpSigner := master.ForNode("jp-01")

	token, err := master.Sign(security.TransferClaims{
		DriveID: "drive-001",
		NodeID:  "tw-01",
		Scope:   security.ScopeDownload,
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("簽發憑證失敗: %v", err)
	}

	// 目標節點應可驗證通過
	if _, err := twSigner.Verify(token, "tw-01", security.ScopeDownload); err != nil {
		t.Fatalf("tw-01 專屬簽章器應能驗證發給自己的憑證: %v", err)
	}
	// 其他節點專屬金鑰不可驗證發給 tw-01 的憑證
	if _, err := jpSigner.Verify(token, "tw-01", security.ScopeDownload); err == nil {
		t.Fatal("jp-01 簽章器不應通過 tw-01 的憑證驗證")
	}
	// 就算 jp-01 外洩並嘗試偽造給 tw-01 的憑證，tw-01 必須拒絕
	forged, _ := jpSigner.Sign(security.TransferClaims{
		DriveID: "drive-001",
		NodeID:  "tw-01",
		Scope:   security.ScopeDownload,
	}, 5*time.Minute)
	if _, err := twSigner.Verify(forged, "tw-01", security.ScopeDownload); err == nil {
		t.Fatal("節點隔離失敗：jp-01 偽造的憑證不應被 tw-01 接受")
	}
}
