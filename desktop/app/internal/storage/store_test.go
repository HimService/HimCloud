package storage

import (
	"path/filepath"
	"testing"

	"github.com/mycloud/mycloud/desktop/app/internal/config"
)

func TestStoreAccountsSyncPairsAndTransfers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "desktop.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("開啟本地 SQLite 失敗: %v", err)
	}
	defer st.Close()

	// 1. 設定讀寫測試
	def, err := st.GetSettings(`C:\Downloads`)
	if err != nil || !def.CloseToTray {
		t.Fatalf("預設設定讀取異常: %+v, err=%v", def, err)
	}
	def.Theme = "dark"
	def.LaunchAtStartup = true
	if err := st.SaveSettings(def); err != nil {
		t.Fatalf("儲存設定失敗: %v", err)
	}
	loaded, err := st.GetSettings(`C:\Downloads`)
	if err != nil || loaded.Theme != "dark" || !loaded.LaunchAtStartup {
		t.Fatalf("重讀設定不符預期: %+v", loaded)
	}

	// 2. 多帳號切換測試
	acc1 := AccountRecord{ID: "acc-1", Label: "本機測試", ServerURL: "http://127.0.0.1:8080", Username: "admin", IsActive: true}
	acc2 := AccountRecord{ID: "acc-2", Label: "雲端節點", ServerURL: "https://drive.example.com", Username: "alice", IsActive: true}
	if err := st.UpsertAccount(acc1); err != nil {
		t.Fatalf("寫入 acc1 失敗: %v", err)
	}
	if err := st.UpsertAccount(acc2); err != nil {
		t.Fatalf("寫入 acc2 失敗: %v", err)
	}
	accounts, err := st.ListAccounts()
	if err != nil || len(accounts) != 2 {
		t.Fatalf("帳號列表不符預期: %+v, err=%v", accounts, err)
	}
	if accounts[0].ID != "acc-2" || !accounts[0].IsActive || accounts[1].IsActive {
		t.Fatalf("作用中帳號切換異常: %+v", accounts)
	}

	// 3. 同步配對與活動紀錄測試
	pair := SyncPairRecord{
		ID:             "pair-1",
		AccountID:      "acc-2",
		DriveID:        "drv-1",
		DriveName:      "我的硬碟",
		LocalDir:       `C:\Sync\Work`,
		ConflictPolicy: "keep-both",
		WatchMode:      true,
		Enabled:        true,
		Status:         "idle",
	}
	if err := st.UpsertSyncPair(pair); err != nil {
		t.Fatalf("建立同步配對失敗: %v", err)
	}
	pairs, err := st.ListSyncPairs("acc-2")
	if err != nil || len(pairs) != 1 || pairs[0].DriveName != "我的硬碟" {
		t.Fatalf("讀取同步配對失敗: %+v, err=%v", pairs, err)
	}

	// 4. 傳輸紀錄與清除已完成測試
	if err := st.UpsertTransfer(TransferRecord{
		ID: "tr-1", AccountID: "acc-2", Direction: "upload", DriveID: "drv-1",
		FileName: "report.pdf", LocalPath: `C:\report.pdf`, TotalBytes: 1024, DoneBytes: 1024, Status: "completed",
	}); err != nil {
		t.Fatalf("寫入傳輸紀錄失敗: %v", err)
	}
	if err := st.UpsertTransfer(TransferRecord{
		ID: "tr-2", AccountID: "acc-2", Direction: "download", DriveID: "drv-1",
		FileName: "video.mp4", LocalPath: `C:\video.mp4`, TotalBytes: 4096, DoneBytes: 1024, Status: "running",
	}); err != nil {
		t.Fatalf("寫入進行中傳輸紀錄失敗: %v", err)
	}
	if err := st.ClearFinishedTransfers(); err != nil {
		t.Fatalf("清除已完成傳輸失敗: %v", err)
	}
	trs, err := st.ListTransfers(10)
	if err != nil || len(trs) != 1 || trs[0].ID != "tr-2" {
		t.Fatalf("清除已完成後僅應保留進行中任務: %+v, err=%v", trs, err)
	}
	_ = config.AppVersion
}
