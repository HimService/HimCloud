package version

// Version 為 MyCloud 全系統統一版本號（Panel、Node、CLI、Sync 共用單一真相來源）。
// Commit 與 BuildTime 由 CI／Docker 建置時透過 -ldflags 注入，供後台更新中心比對主線最新建置。
var (
	Version   = "1.9.0-rc.1"
	Commit    = "dev"
	BuildTime = ""
)

// ShortCommit 回傳前 7 碼 Commit SHA，便於介面顯示與版本目錄命名。
func ShortCommit() string {
	if len(Commit) > 7 {
		return Commit[:7]
	}
	return Commit
}
