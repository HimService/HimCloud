package version

// Version 為 MyCloud 全系統統一版本號（Panel、Node、CLI、Sync 共用單一真相來源）。
// 建置時亦可透過 -ldflags "-X github.com/mycloud/mycloud/internal/shared/version.Version=..." 覆寫。
var Version = "1.9.0-rc.1"
