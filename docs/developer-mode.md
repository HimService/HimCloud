# 開發者模式（Developer Mode）

## 功能說明
使用者可在「設定 → 個人偏好」中開啟 **開發者模式**。開啟後，網站各處會直接顯示可一鍵複製的開發者資訊，
不必再到「API 金鑰」區塊找硬碟 ID。設定儲存在帳號偏好（`/api/v1/me/preferences` 的 `developerMode` 欄位），跨裝置同步。

| 位置 | 可複製內容 |
| --- | --- |
| 硬碟卡片（我的硬碟 / 共用硬碟） | 硬碟 ID |
| 檔案瀏覽工具列下方 | 硬碟 ID、WebDAV 位址、S3 端點、檔案清單 API、cURL 列出根目錄；位於子資料夾時另含「目前資料夾 ID」與 cURL |
| 檔案「詳細資料」側欄 | 檔案 / 資料夾 ID、硬碟 ID、父資料夾 ID、SHA-256、cURL（檔案：取得下載連結；資料夾：列出內容） |
| 檔案右鍵選單 | 「複製檔案 ID / 複製資料夾 ID」 |

> 安全性：所有 cURL 範例使用 `$MYCLOUD_API_KEY` 環境變數佔位，**不會**帶出真實 API Key 或登入 Session。

## 模組結構
```
web/src/
├─ utils/developerSnippets.ts        # 純函式：依硬碟 / 資料夾 / 檔案產生可複製片段（可單元測試）
├─ composables/useDeveloperMode.ts   # 讀取開關狀態；無 Pinia 環境時安全回傳 false
├─ components/dev/DevCopyChip.vue    # 單一「點擊即複製」膠囊，含已複製 / 失敗回饋
├─ components/dev/DevInfoPanel.vue   # 片段清單區塊，開發者模式關閉時不渲染
└─ stores/experience.ts              # 偏好預設值新增 developerMode: false
```

## 擴充方式
新增片段只需修改 `developerSnippets.ts` 對應的 `build*Snippets` 函式，回傳 `{ key, label, value, long? }`，
所有使用 `DevInfoPanel` 的頁面會自動顯示。

## 測試
```powershell
cd web
node --test tests/developerSnippets.test.mjs
```

## FAQ
- **開了沒反應？** 偏好需成功從伺服器載入後才會生效（`ux.ready`）；請重新整理頁面。
- **複製失敗？** 非 HTTPS 且瀏覽器禁止 `execCommand` 時可能失敗，膠囊會顯示「複製失敗」，可改從詳細資料手動選取。
- **後端要改嗎？** 不需要。偏好 API 本來就接受任意 JSON 欄位（上限 128 KB）。
