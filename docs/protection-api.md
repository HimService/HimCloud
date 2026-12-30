# 節點備援與私人歷史 API

[操作手冊](protection.md) · [OpenAPI 3.1](openapi.yaml)

## 認證

以下四個 Panel 操作都要求有效的 mycloud_session Cookie，個人 API Key 不適用。POST 另需 application/json 與 X-CSRF-Token，值來自同一工作階段的 mycloud_csrf Cookie。請求物件使用下列大小寫。時間戳為 Unix 秒，容量與流量為位元組。範例使用虛構 ID。

| 方法與路徑 | 用途 | 成功回應 |
| --- | --- | --- |
| GET /api/v1/admin/protection | 列出配對、最近 100 筆事件 | 200，pairs 與 events |
| POST /api/v1/admin/protection | 管理配對、同步、演練與復原 | 依 Action 回傳 200 或 202 |
| GET /api/v1/me/history | 查詢方案與私人歷史 | 200，enabled 和可選 items |
| POST /api/v1/me/history | 復原自己的單檔副本 | 200，file |

## 管理員操作

所有管理員操作都需 view，其他權限按表疊加。POST 上限 8192 位元組。Pair 至少提供 Source 和 Target。

| Action | 額外權限 | 其他輸入 | 成功回應 |
| --- | --- | --- | --- |
| bind | configure | 完整 Pair | 200，ok |
| update | configure | 完整 Pair，不支援局部更新 | 200，ok |
| remove | configure | 禁止執行中、仍有快照或資料引用的配對直接解除 | 200，ok |
| sync | backup | 無 | 202，accepted |
| verify | drill | 驗證最近一份快照 | 202，accepted |
| drill | drill | 隔離測試最近一份快照 | 202，accepted |
| history | 無 | 無 | 200，snapshots，最近 500 筆 ID 和 Created |
| files | 無 | Snapshot | 200，files，含目錄與檔案 |
| restore | restore | Snapshot 和 File，均使用 ID | 200，file |

### 建立配對

~~~json
{
  "Action": "bind",
  "Pair": {
    "Source": "node-a", "Target": "node-b", "Kind": "standby",
    "Mode": "strict", "Degrade": true, "Encrypted": true, "Pool": "auto",
    "SnapshotBytes": 2147483648, "Retention": 30, "Interval": 30,
    "Priority": 50, "DrillDays": 7, "Mbps": 100,
    "StartHour": 0, "EndHour": 6, "WindowMbps": 500
  }
}
~~~

| Pair 欄位 | 規則 |
| --- | --- |
| Source、Target | 來源及目的節點 ID，兩者不得相同。目的地須是獨立外部節點。 |
| Kind、Mode | backup 只接受 performance。standby 接受 performance 或 strict。 |
| Degrade | 預設 true。嚴謹模式建立新上傳時遇到目的端離線，允許降級。false 會拒絕該上傳。 |
| Encrypted、Pool | 加密預設 true。Pool 使用字串 auto 或磁碟編號字串，例如 "0"。 |
| SnapshotBytes | 額外預留位元組，0 至 2 的 60 次方。 |
| Retention、Interval | 保留 1 到 3650 天，同步間隔 5 到 31536000 秒。 |
| Priority、DrillDays | 優先級 0 到 100，數字大者優先。演練間隔 0 到 365 天，0 停用。 |
| Mbps、WindowMbps | 0 到 1000000 Mbps，0 不限速。適用於備援拉取檔案。 |
| StartHour、EndHour | Panel 主機當地時間 0 到 23，含起點、不含終點。可跨午夜，相同值表示停用時段。 |

更新請從 GET 取得目前 Pair 再修改。Source、Target、Kind、Pool、Encrypted 須維持不變。省略欄位可能被重設為預設值或零。管理員若縮短保留期，後續同步可能移除過期清單。

### 同步、查詢及復原

下列各行是獨立的 POST 本文。先確認同步完成，再使用回應中的實際快照和檔案 ID。

~~~jsonl
{"Action":"sync","Pair":{"Source":"node-a","Target":"node-b"}}
{"Action":"history","Pair":{"Source":"node-a","Target":"node-b"}}
{"Action":"files","Pair":{"Source":"node-a","Target":"node-b"},"Snapshot":"snap-1"}
{"Action":"restore","Pair":{"Source":"node-a","Target":"node-b"},"Snapshot":"snap-1","File":"file-1"}
~~~

**202 只表示已接受工作。** 後續 GET 以 Source、Target 比對 pairs。State 可能是 pending、running、copied、verified、drilled、interrupted 或 failed。檢查 Detail、Finished 和 events 中的 Action、Started、Finished、Bytes。配對的 Bytes 是累計值，Required 是整個目的節點合計預留量。LastCopy 在等待補同步時可能為 0。drilled 代表演練通過，沒有變更正式服務路由。

## 方案權限

管理員可在方案設定中切換「私人硬碟歷史版本與復原」，或以同一登入工作階段呼叫 PATCH /api/v1/admin/plans/{id}。先確認方案 ID，變更會影響使用該方案的使用者。

~~~json
{"policy":{"history":true}}
~~~

將 history 設為 false 可關閉個人查閱及復原入口。備援排程與快照保留政策仍由配對獨立管理。

## 使用者復原

未開放方案會得到 `{"enabled":false}`。開放時最多列出最近 500 筆檔案紀錄，包含同一檔案的不同快照。下例為 GET 的回應。

~~~json
{"enabled":true,"items":[{"Snapshot":"snap-1","File":"file-1","Name":"報告.pdf","Created":1798502400,"Size":4096}]}
~~~

POST 本文上限 2048 位元組。請直接使用同一筆項目的兩個識別碼。

~~~json
{"Snapshot":"snap-1","File":"file-1"}
~~~

成功後到原私人硬碟根目錄查看副本。若網路逾時，先檢查目錄再考慮重試，重複操作可能新增多份副本。

## 常見錯誤

| HTTP | 排查方向 |
| --- | --- |
| 400 | JSON 格式、請求大小 |
| 401 / 403 | 工作階段、CSRF、管理員權限、方案或未支援的 Action |
| 404 | 快照失效、檔案不符或不屬於當前使用者 |
| 409 | 配對或容量衝突、任務互斥、主機狀態、共用硬碟或還原空間不足 |
| 500 | 查詢、稽核或授權簽發失敗 |
| 502 | 還原傳輸或 SHA-256 校驗失敗 |
| 503 | 儲存後端未支援，或嚴謹上傳缺少可用備援 |

## 節點內部介面

Node 的 PUT /node/api/v1/protection/mirror 傳送分塊，POST 同一路徑確認整檔，兩者使用 vault.mirror 短期授權。GET /node/api/v1/protection/content 使用 vault.restore 授權讀取復原內容。這些端點由服務之間呼叫，請勿向瀏覽器提供內部授權或將含 token 的網址寫入日誌。
