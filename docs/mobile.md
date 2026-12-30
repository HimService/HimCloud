# MyCloud Mobile v1.0 開發與打包指南

**MyCloud Mobile v1.0** 是基於 **Capacitor 6 + Vue 3 + TypeScript + Pinia + Tailwind CSS v4** 打造的跨平台手機客戶端（位於 `mobile/` 目錄），同時支援：
- **Android 原生 App**（透過 `@capacitor/android` 封裝）
- **iOS 原生 App**（透過 `@capacitor/ios` 封裝）
- **Mobile PWA**（手機瀏覽器「加入主畫面」即可零安裝直接使用）

---

## 1. 核心功能總覽（v1.0）

- **多伺服器連線與安全認證**：
  - 支援 **帳號密碼 + TOTP 2FA（含備用救援碼）** 登入，登入後自動向 Panel 申請行動端專屬 Scoped API Key（`read`、`write`、`sync`）並釋放臨時 Session。
  - 支援 **個人 API Key (`mc_...`) 直連** 與多伺服器快速切換。
- **行動端觸控檔案瀏覽與管理**：
  - 硬碟總覽、配額視覺化、最近使用、已加星號、垃圾桶、共用硬碟與 **FTS 全文檢索**。
  - 支援拍照直接上傳、多檔上傳、新建資料夾、改名、星號、刪除／還原，以及系統原生分享（Capacitor Share / Web Share API / 剪貼簿降級）。
- **行動端全螢幕線上預覽與編輯**：
  - 圖片、影片、音訊（HTTP Range 206 串流）、PDF、ZIP 免下載壓縮目錄檢視，以及純文字／程式碼線上編輯並存為新版本。
- **分片上傳與同節點秒傳**：
  - 採用 `4 MiB` 行動網路友善分片，上傳前計算整檔 SHA-256 觸發秒傳去重，逐片附加 `X-Chunk-SHA256` 校驗，超過 3.5 分鐘自動續簽 Upload Token，並支援 `202 Accepted` 非同步校驗輪詢與取消任務。
- **相簿智慧去重備份**：
  - 自動在目標硬碟建立或重用 `MobileBackup` 資料夾，透過本機「指紋 + SHA-256」雙重帳本略過重複媒體，並支援「**僅在 Wi-Fi 環境下備份**」策略。
- **空間／方案兌換碼與深淺色主題**：
  - 內建兌換碼輸入與系統／淺色／深色主題切換。

---

## 2. 專案目錄結構（`mobile/`）

```text
mobile/
├── capacitor.config.ts        # Capacitor 原生封裝設定（com.mycloud.mobile）
├── package.json               # 腳本與相依套件
├── vite.config.ts             # Vite 開發代理與建置設定
├── public/manifest.webmanifest # PWA 安裝清單
├── src/
│   ├── config/constants.ts    # 全域常數（分片大小、續簽門檻、儲存鍵值）
│   ├── domain/models.ts       # 核心領域型別（對齊 Panel REST API v1）
│   ├── platform/              # 平台抽象層（Storage / Network / Share）
│   ├── services/              # API Client、分片上傳引擎、相簿去重備份服務
│   ├── stores/                # Pinia 狀態管理（session / drive / transfer / settings）
│   ├── components/            # 底部導覽列、全螢幕預覽抽屜
│   ├── views/                 # Connect / Home / Files / Photos / Transfers / Settings
│   ├── router/index.ts        # Hash 路由與登入守衛
│   └── utils/format.ts        # 格式化、URL 規範化、預覽偵測與 SHA-256（含純 JS 降級）
└── tests/                     # Vitest 自動化單元測試
```

---

## 3. 本機開發與測試

```powershell
cd e:\vs-code\myclaud\mobile

# 安裝依賴（注意：若專案位於 exFAT 磁碟，.npmrc 已預設 node-linker=hoisted）
pnpm.cmd install

# 執行自動化單元測試
pnpm.cmd test

# 啟動開發預覽伺服器（預設代理 /api 與 /node 至 http://127.0.0.1:8080）
pnpm.cmd dev

# 建置正式版靜態資產（產出至 mobile/dist/）
pnpm.cmd build
```

---

## 4. 封裝為 Android / iOS 原生 App

### Windows 一鍵打包 Android APK
本機具備 JDK 21 與 Android SDK（可透過 Google `android` CLI 安裝 `platforms/android-34`、`build-tools/34.0.0`、`platform-tools`）時，可直接執行內建腳本一鍵產出 APK 至 `dist/`：

```powershell
cd e:\vs-code\myclaud\mobile
.\build-android.ps1
```
產出檔案：`dist/MyCloud-Mobile-1.0.0-debug.apk`（可直接安裝於 Android 手機測試；若需未簽章 Release 包可加上 `-BuildType release`）。

### 手動 Capacitor 同步與 Android Studio / Xcode 流程
```powershell
cd e:\vs-code\myclaud\mobile

# 1. 先建置前端靜態資產
pnpm.cmd build

# 2. 同步最新建置結果至原生專案
pnpm.cmd run cap:sync

# 3. 以 Android Studio 開啟並建置正式簽章 APK / AAB
pnpm.cmd run cap:open:android
```

iOS 則於 macOS 執行 `pnpm add @capacitor/ios`、`pnpm run cap:add:ios`、`pnpm run cap:open:ios`。

---

## 5. 常見問題（FAQ）

- **Q：沒有安裝 Android Studio 可以直接用嗎？**  
  可以。`mobile/` 同時支援 Mobile PWA，部署 `mobile/dist/` 或執行 `pnpm preview` 後，在手機瀏覽器開啟即可點選「加入主畫面」獲得類原生全螢幕體驗。
- **Q：原生 App 連線自架伺服器會遇到 CORS 問題嗎？**  
  `capacitor.config.ts` 已啟用 `CapacitorHttp.enabled = true`，在 Android / iOS 原生環境中會改由原生網路層發起請求，不受瀏覽器 CORS 限制。
