# 本機驗證與部署說明

這份說明適用於本次原始碼和 release-work/local-verified 下的 Windows 建置。既有 dist 發布包未更新。

## 離線整機備份及還原

先正常停止服務並確認資料庫已關閉。以每台主機的獨立安裝目錄為來源，包含本機資料庫、儲存檔、設定檔、Web 和執行檔。若設定引用目錄外的物件、金鑰、環境變數或外部服務，須另行保存並於新主機復原。多節點須先停止寫入，各主機在同一維護時段各做一份。此模式只處理 MyCloud 安裝目錄，不會還原作業系統。

```powershell
.\mycloud.exe machine-backup E:\MyCloud F:\Snapshots\snapshot-01 --offline
.\mycloud.exe machine-restore F:\Snapshots\snapshot-01 E:\MyCloud-Recovered --offline
```

目的地的父目錄須存在，目的地本身須不存在。來源與目的地不可巢狀。--offline 表示操作者確認已停機。程式拒絕符號連結、未完成標記與 .db-wal / .db-shm。若有殘留的 SQLite 側檔，先以原服務完成正常關閉，避免手動移除側檔。逐檔核對 SHA-256，失敗會留下 .mycloud-incomplete。勿啟用未完成目錄。備份含私密資料，請存放在受保護磁碟，僅還原可信來源。還原後先在隔離網路核對路徑、資料庫、帳號和下載內容，再啟用對外流量。此命令使用專屬冷備清單，無法直接讀取舊的增量保險庫。

## 單 Panel 熱備接管

預設不啟用。僅適用單一 Panel 管理的一組外部來源與獨立熱備節點。先建立 standby 配對並讓快照成功完成。至少保留一份獨立冷備，目標節點還需要額外可用空間，以將保險庫內容轉為正式物件。主備節點須使用更新版程式，且備援節點能透過自己的 HTTPS 網址存取保險庫。先在隔離環境演練。

在 Panel 設定環境變數 MYCLOUD_AUTO_STANDBY，值為「來源節點ID:備援節點ID」，然後啟動。來源控制連線持續中斷兩分鐘後才會嘗試。接管使用原物件 ID，包含歷史版本與垃圾桶。若缺少雜湊或物件、容量不足、清單改變、仍有預留上傳、主機恢復連線或資料標示待同步，會延後或拒絕切換。確認 protection_events 中有 takeover / promoted，並從另一個客戶端驗證讀寫。

這是單向提升。原主節點進入維護模式，舊路由不能直接重用。清除環境變數只會停用後續自動嘗試。沒有自動交還、多 Panel 仲裁或網路層斷電隔離，舊節點已簽發的直連憑證也不會立即失效。正式環境啟用前須驗證斷線、重連、上傳中斷和隔離操作。

## Android 背景備份

在「相簿」選擇硬碟、目的資料夾與 Wi-Fi 設定，再按「選擇資料夾並啟用」。使用 Android 6 以上、HTTPS 及有效的 MyCloud API 金鑰。只讀取授權資料夾及子目錄中的相片與影片，每台手機一次一組排程。金鑰透過 Android Keystore 加密保存。切換帳號不會改變既有目的地，移除該伺服器或按停止排程會取消。變更設定須重新啟用。Android 系統控制啟動時間，約每 15 分鐘排程，省電、網路或強制停止可能延後執行。重新設定會清除本機排程去重紀錄。

## Office

在管理後台啟用 WOPI，填入外部 Office HTTPS 根網址，並設定 Panel 公開 HTTPS 網址。Office 端須允許該 Panel，支援 /hosting/discovery 且編輯頁面與設定網址同源。私網位址會受到既有外連保護限制。Web 檔案右鍵選「Office 線上編輯」。支援一般 Office 和 OpenDocument 文件，單檔上限 8 MiB。寫入會保留舊版本，使用一小時權杖與 30 分鐘可更新的記憶體鎖。Panel 重啟會清除鎖。未實作另存新檔或自動更新權杖。先以測試文件驗證開啟、儲存、重開與版本回復。

## 驗證

根目錄執行 go test -count=1 ./...。web 和 mobile 目錄各執行 node --run test 與 node --run build。Android 建置前於 mobile 執行 node node_modules/@capacitor/cli/bin/capacitor copy android，再於 mobile/android 執行 .\gradlew.bat :app:assembleDebug。Debug APK 僅供測試。
