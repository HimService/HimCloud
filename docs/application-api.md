# MyCloud Application API 開發者指南

**Application API** 是專為外部系統、計費平台（如 WHMCS／自建商城）、運維自動化腳本與第三方開發者設計的管理級 REST API，與一般用戶的個人 API Key（`mc_`）完全隔離。

---

## 1. 快速啟用步驟

1. 登入管理員後台，點選左側導覽列 **「開發者 API」**（`/admin/application-api`）。
2. 於 **「API 模式開關與安全政策」** 區塊勾選 **「啟用 Application API 模式」** 並儲存（立即生效，無須重啟面板）。
3. （選用）若要讓外部開發者免登入即可檢視網頁版文件，可同時勾選 **「公開網頁版開發者文件（`/docs/developer`）」**。
4. 於 **「簽發新的 Application API 金鑰」** 建立一組金鑰（格式固定以 `mca_` 開頭），勾選所需權限範圍（Scopes）並妥善保存僅顯示一次的明文金鑰。
5. 點擊頁首 **「開啟網頁版開發文件」**（`/docs/developer`）即可瀏覽完整互動式文件，並使用內建「測試連線」按鈕驗證金鑰。

---

## 2. 認證方式與安全機制

| 項目 | 說明 |
| --- | --- |
| 請求前綴 | `/api/application/v1/*` |
| 認證標頭 | `Authorization: Bearer mca_<48 位十六進位字元>` |
| 預設開關 | 預設關閉；未啟用時回傳 `503 Service Unavailable` |
| 權限控管 | 強制最小權限（Scopes）；空權限無法存取任何資源 |
| IP 白名單 | 每組金鑰支援單一 IP 與 CIDR（如 `10.0.0.0/8`）；後台可設定全域強制要求白名單 |
| 限流保護 | 每組金鑰獨立滑動視窗限流（預設 `120 req/min`），回應標頭含 `X-RateLimit-Limit` / `X-RateLimit-Remaining`，超限回傳 `429` + `Retry-After` |
| 稽核追蹤 | 所有寫入操作自動寫入系統稽核日誌，操作者標記為 `app:<金鑰名稱>` |

---

## 3. 支援端點總覽

- **驗證與總覽**：`GET /meta`、`GET /dashboard`（`overview:read`）
- **使用者管理**：`GET /users`、`GET /users/{id}`（`users:read`）、`POST /users`、`PATCH /users/{id}`（`users:write`）、`GET /users/{id}/drives`（`drives:read`）
- **硬碟管理**：`GET /drives`（`drives:read`）、`POST /drives`、`PATCH /drives/{id}`、`DELETE /drives/{id}`（`drives:write`）
- **方案管理**：`GET /plans`（`plans:read`）、`POST /plans`、`PATCH /plans/{id}`、`DELETE /plans/{id}`（`plans:write`）
- **節點管理**：`GET /nodes`、`GET /nodes/{id}`、`GET /nodes/{id}/metrics`（`nodes:read`）、`POST /nodes/{id}/maintenance`（`nodes:write`）
- **兌換碼與邀請碼**：`GET/POST/DELETE /redeem-codes`、`GET /redeem-records`、`GET/POST/DELETE /invites`
- **稽核日誌**：`GET /audit-logs`（`audit:read`）

---

## 4. 呼叫範例（cURL）

```bash
# 驗證金鑰與權限
curl -X GET "http://127.0.0.1:8080/api/application/v1/meta" \
  -H "Authorization: Bearer mca_your_application_api_key_here"

# 查詢所有使用者
curl -X GET "http://127.0.0.1:8080/api/application/v1/users" \
  -H "Authorization: Bearer mca_your_application_api_key_here"
```

---

## 5. 常見問題（FAQ）

- **為什麼呼叫時收到 `503 Service Unavailable`？**  
  管理員尚未於 `/admin/application-api` 開啟「啟用 Application API 模式」。
- **為什麼可以用個人 `mc_` 金鑰呼叫 `/api/v1/me`，但不能呼叫 `/api/application/v1/*`？**  
  出於權限隔離設計，個人金鑰（`mc_`）與應用程式金鑰（`mca_`）完全分離，不可混用。
- **如何讓外部合作開發者看到網頁版文件？**  
  管理員可在 `/admin/application-api` 開啟「公開網頁版開發者文件」，開發者即可直接存取 `/docs/developer`。
