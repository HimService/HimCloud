package syncmgr

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mycloud/mycloud/desktop/app/internal/platform"
	"github.com/mycloud/mycloud/desktop/app/internal/storage"
)

func TestSyncManagerPairLifecycleAndIgnoreRules(t *testing.T) {
	tmp := t.TempDir()
	st, err := storage.Open(filepath.Join(tmp, "desktop.db"))
	if err != nil {
		t.Fatalf("開啟測試資料庫失敗: %v", err)
	}
	defer st.Close()

	if err := st.UpsertAccount(storage.AccountRecord{
		ID: "acc-1", Label: "Test", ServerURL: "http://127.0.0.1:8080", Username: "admin", IsActive: true,
	}); err != nil {
		t.Fatalf("建立帳號失敗: %v", err)
	}

	creds := platform.NewMemoryCredentialStore()
	_ = creds.Set("acc-1", "mc_test_key")

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := New(st, creds, nil, logger)

	syncDir := filepath.Join(tmp, "sync_folder")
	pair, err := mgr.AddPair(storage.SyncPairRecord{
		AccountID: "acc-1",
		DriveID:   "drv-1",
		DriveName: "測試硬碟",
		LocalDir:  syncDir,
		WatchMode: false,
		Enabled:   true,
	})
	if err != nil {
		t.Fatalf("新增同步配對失敗: %v", err)
	}
	if pair.ConflictPolicy != "keep-both" {
		t.Fatalf("預期預設衝突策略為 keep-both，實際為 %q", pair.ConflictPolicy)
	}

	// 測試 .mycloudignore 預設讀取與寫入
	defIgnore, err := mgr.ReadIgnoreFile(syncDir)
	if err != nil || !strings.Contains(defIgnore, "node_modules/") {
		t.Fatalf("預設忽略規則讀取異常: %q err=%v", defIgnore, err)
	}
	customRules := "*.log\nbuild/\n"
	if err := mgr.WriteIgnoreFile(syncDir, customRules); err != nil {
		t.Fatalf("寫入忽略規則失敗: %v", err)
	}
	gotIgnore, err := mgr.ReadIgnoreFile(syncDir)
	if err != nil || gotIgnore != customRules {
		t.Fatalf("重讀忽略規則不符預期: got=%q err=%v", gotIgnore, err)
	}

	// 測試全域暫停切換與移除配對
	mgr.SetPaused(true)
	if !mgr.IsPaused() {
		t.Fatalf("預期應處於全域暫停狀態")
	}
	if err := mgr.RemovePair(pair.ID); err != nil {
		t.Fatalf("移除配對失敗: %v", err)
	}
	pairs, _ := st.ListSyncPairs("")
	if len(pairs) != 0 {
		t.Fatalf("移除後不應殘留同步配對")
	}
}
