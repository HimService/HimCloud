# MyCloud Desktop v2.0（Windows 正規桌面客戶端）

**MyCloud Desktop v2.0** 是以 **Wails v2 + Go 原生引擎 + 本地打包 Vue 3 介面** 打造的正規雲端硬碟桌面應用程式，徹底取代舊版單檔瀏覽器外殼（`desktop/windows/Desktop.cs`），對標 Synology Drive / Nextcloud Desktop 的原生桌面體驗。

---

## 核心功能特色

1. **去瀏覽器化的原生無邊框桌面介面**：
   - 本地內嵌 UI 資產，啟動秒開、離線仍可瀏覽同步配對、歷史紀錄與設定。
   - 自訂原生標題列（視窗拖曳、`Ctrl+K` 全域搜尋、同步狀態膠囊與 Windows 視窗控制按鈕），無網址列與瀏覽器導覽列。
   - 支援淺色／深色／跟隨 Windows 系統主題。
2. **Windows 原生系統匣（System Tray）與背景常駐**：
   - 單一實例鎖定（Windows Named Mutex），避免重複啟動造成檔案衝突。
   - 關閉視窗時自動縮小至工作列系統匣背景運作，右鍵選單支援「立即同步全部」、「暫停／繼續背景同步」、「開啟本機同步資料夾」與「完全結束」。
   - 支援 Windows 開機自動啟動（含 `--minimized` 靜默啟動至系統匣）與原生系統通知（Toast）。
3. **多伺服器與安全憑證管理**：
   - 支援同時連線多組 MyCloud 伺服器並一鍵切換。
   - 支援 **帳號密碼 + TOTP 2FA 兩階段登入**（登入後自動向伺服器申請專屬 Scoped API Key 並釋放臨時 Session）或 **個人 API Key (`mc_...`) 直連**。
   - 所有 API Key 皆加密儲存於 **Windows Credential Manager（憑證管理員）**，本地 SQLite 僅保存中繼資料，零明文金鑰落地。
4. **原生雙向同步中心（深度整合 `internal/syncclient`）**：
   - 支援同時管理多個「本機資料夾 ↔ 雲端硬碟」雙向同步配對。
   - 支援即時變更監聽（防抖動增量同步）、三向衝突策略（`keep-both` / `local-wins` / `remote-wins`）與視覺化 `.mycloudignore` 規則編輯器。
5. **原生背景傳輸佇列**：
   - Go 原生多執行緒分片上傳（自動計算 SHA-256 觸發同節點秒傳、逐片 `X-Chunk-SHA256` 校驗、大檔自動續簽 Upload Token）與遞迴資料夾上傳。
   - 支援 HTTP `Range` 斷點續傳下載，完成後可一鍵「在檔案總管中顯示」或「以預設程式開啟」。
6. **原生 Quick Look 檔案預覽與線上編輯**：
   - 支援圖片（縮放與旋轉 90°）、影片／音樂（Range 206 串流播放）、PDF 內嵌檢視、ZIP 壓縮檔免下載目錄預覽，以及純文字／程式碼預覽與線上編輯（`Ctrl+S` 自動存為新歷史版本）。
   - 支援雙擊開啟、`Space` 空白鍵快速預覽、`←` / `→` 切換上下檔案與 `Esc` 關閉。
7. **Windows 本機磁碟掛載（WebDAV）**：
   - 內建 Windows WebClient 環境診斷與 UAC 一鍵啟用 HTTP WebDAV 支援，可將指定 MyCloud 硬碟透過 Win32 原生 API 映射為本機磁碟代號（例如 `Z:\`）。
8. **診斷日誌一鍵匯出**：
   - 本地結構化輪替日誌，匯出 ZIP 診斷包時自動遮蔽所有 API Key、Bearer Token 與 Signed URL Token。

---

## 系統需求

- Windows 10 (1809+) 或 Windows 11 (x64)
- Microsoft Edge WebView2 Runtime（Windows 11 已內建，Windows 10 多數已預裝）

---

## 快速開始（開發與建置）

### 1. 一鍵建置 Windows 正式版
```powershell
cd E:\vs-code\myclaud\desktop\app
.\build-windows.ps1
```
建置完成後會產出：
- 單一執行檔：`desktop\app\build\bin\MyCloudDesktop.exe`
- 發布攜帶版壓縮包：`dist\MyCloud-Desktop-2.0.0-win-x64.zip`（並自動同步至 `web\public\downloads\`）

若本機已安裝 NSIS（`makensis`），可加上 `-NSIS` 參數同時產出正式 Windows 安裝精靈：
```powershell
.\build-windows.ps1 -NSIS
```

### 2. 執行自動化單元測試
```powershell
cd E:\vs-code\myclaud\desktop\app
$env:CGO_ENABLED = "0"
go test -v ./internal/...
```

### 3. 環境變數（進階）
- `MYCLOUD_DESKTOP_DATA_DIR`：自訂本地資料、SQLite 資料庫與日誌存放目錄（預設為 `%APPDATA%\MyCloudDesktop`），適合攜帶版或測試隔離使用。

---

## 常見問題（FAQ）

- **Q：為什麼遠端伺服器輸入 `http://` 無法連線？**  
  出於憑證傳輸安全，遠端伺服器強制使用 `https://`；僅本機開發測試環境（`http://127.0.0.1:8080` 或 `http://localhost:8080`）允許 HTTP。
- **Q：點擊 WebDAV 掛載磁碟提示失敗？**  
  請確認 MyCloud 管理員後台（`/admin/features`）已啟用 WebDAV，且 Windows 服務中的「WebClient」已設為啟動。若目標為非 HTTPS 本機網址，Windows 預設限制 WebClient 僅接受 HTTPS，建議正式環境搭配 HTTPS 或 Cloudflare Tunnel。
- **Q：如何徹底關閉背景常駐程式？**  
  在 Windows 工作列右下角系統匣對 MyCloud 圖示按右鍵選擇「結束 MyCloud Desktop」，或在「偏好設定」頁點擊「完全結束程式」。
