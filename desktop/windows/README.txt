MyCloud Desktop 1.1.3 · Windows 10 / 11 x64

完整解壓縮後執行 MyCloud.exe，請保留同目錄內的 DLL 與 MyCloud.exe.config（自動適應各螢幕縮放）。
需要 Microsoft Edge WebView2 Runtime 和 .NET Framework 4.8。此版本未簽章。

1. 輸入 MyCloud 伺服器根網址，例如 https://drive.example.com。本機可用 http://127.0.0.1:8080。
2. 使用網頁版帳號和密碼登入，已開啟雙重驗證的帳號依畫面提示驗證。
3. 進入「我的硬碟」直接開啟雲端資料夾，拖入檔案上傳，選取項目即可下載、分享或整理。
4. 工具列「下載清單」可管理下載，「下載位置」可變更預設資料夾。
5. 完成傳輸後再關閉視窗。共用電腦請從使用者選單登出再離開，切換伺服器不會登出。

桌面版透過 WebView2 載入伺服器提供的 MyCloud 介面，需連線使用。沒有背景雙向同步功能。
連線與登入資料存於目前 Windows 使用者的 %LOCALAPPDATA%\MyCloud\Drive。
舊版同步程式的設定不會匯入，請避免同時執行舊版自動同步。

