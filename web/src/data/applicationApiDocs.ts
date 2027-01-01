import type {
  ApiDocSectionMeta,
  ApiEndpointDoc,
  ApiErrorCodeDoc,
  ApiFaqItem,
  CodeTab,
} from './apiDocs'

export interface ApplicationApiDocsContext {
  origin: string
  apiKey: string
}

export const DEFAULT_APP_ORIGIN = 'http://127.0.0.1:8080'
export const DEFAULT_APP_KEY_PLACEHOLDER = 'mca_your_application_api_key_here'

export const APPLICATION_API_DOC_SECTIONS: ApiDocSectionMeta[] = [
  { id: 'quickstart', title: '快速開始與認證', subtitle: 'mca_ 金鑰格式、標頭與安全機制' },
  { id: 'scopes', title: '權限範圍（Scopes）', subtitle: '最小權限控管與常用權限組合' },
  { id: 'overview', title: '系統驗證與總覽', subtitle: '金鑰檢測 /meta 與全站統計' },
  { id: 'users', title: '使用者管理', subtitle: '建立帳號、修改方案、停權與查詢' },
  { id: 'drives', title: '硬碟與空間分配', subtitle: '分配硬碟、調整容量與刪除' },
  { id: 'plans', title: '儲存方案管理', subtitle: '方案查詢與 CRUD' },
  { id: 'nodes', title: '節點與監控', subtitle: '節點狀態、即時指標與維護模式' },
  { id: 'codes', title: '兌換碼、邀請碼與稽核', subtitle: '自動化發碼與操作紀錄查詢' },
  { id: 'errors-faq', title: '錯誤碼與整合 FAQ', subtitle: '401/403/429/503 排錯與計費串接' },
]

export function normalizeAppDocsContext(
  raw: Partial<ApplicationApiDocsContext>,
): ApplicationApiDocsContext {
  const origin = (raw.origin || '').trim().replace(/\/+$/, '') || DEFAULT_APP_ORIGIN
  const apiKey = (raw.apiKey || '').trim() || DEFAULT_APP_KEY_PLACEHOLDER
  return { origin, apiKey }
}

function buildTabs(
  ctx: ApplicationApiDocsContext,
  method: string,
  path: string,
  bodyObj?: Record<string, unknown>,
): CodeTab[] {
  const url = `${ctx.origin}${path}`
  const bodyJson = bodyObj ? JSON.stringify(bodyObj, null, 2) : ''
  const curlBody = bodyObj
    ? ` \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(bodyObj)}'`
    : ''
  const psBody = bodyObj
    ? `\n$body = @'\n${bodyJson}\n'@\nInvoke-RestMethod -Method ${method} -Uri "${url}" -Headers $headers -ContentType "application/json" -Body $body`
    : `\nInvoke-RestMethod -Method ${method} -Uri "${url}" -Headers $headers`
  const pyCall = bodyObj
    ? `resp = requests.request(\n    "${method}",\n    "${url}",\n    headers={"Authorization": "Bearer ${ctx.apiKey}"},\n    json=${bodyJson},\n    timeout=30,\n)`
    : `resp = requests.request(\n    "${method}",\n    "${url}",\n    headers={"Authorization": "Bearer ${ctx.apiKey}"},\n    timeout=30,\n)`
  const nodeOpts = bodyObj
    ? `{\n  method: "${method}",\n  headers: {\n    Authorization: "Bearer ${ctx.apiKey}",\n    "Content-Type": "application/json",\n  },\n  body: JSON.stringify(${bodyJson}),\n}`
    : `{\n  method: "${method}",\n  headers: { Authorization: "Bearer ${ctx.apiKey}" },\n}`

  return [
    {
      id: 'curl',
      label: 'cURL',
      language: 'bash',
      code: `curl -X ${method} "${url}" \\\n  -H "Authorization: Bearer ${ctx.apiKey}"${curlBody}`,
    },
    {
      id: 'powershell',
      label: 'PowerShell',
      language: 'powershell',
      code: `$headers = @{ Authorization = "Bearer ${ctx.apiKey}" }${psBody}`,
    },
    {
      id: 'python',
      label: 'Python',
      language: 'python',
      code: `import requests\n\n${pyCall}\nresp.raise_for_status()\nprint(resp.json())`,
    },
    {
      id: 'nodejs',
      label: 'Node.js',
      language: 'javascript',
      code: `const res = await fetch("${url}", ${nodeOpts});\nif (!res.ok) throw new Error(await res.text());\nconsole.log(await res.json());`,
    },
  ]
}

export function buildAppQuickStartSnippets(raw: Partial<ApplicationApiDocsContext>): CodeTab[] {
  const ctx = normalizeAppDocsContext(raw)
  return buildTabs(ctx, 'GET', '/api/application/v1/meta')
}

export function buildAppOverviewEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-meta',
      method: 'GET',
      path: '/api/application/v1/meta',
      title: '驗證金鑰與查詢 API 資訊',
      summary: '檢查應用程式金鑰是否有效，並回傳金鑰權限範圍、到期日、限流設定與面板版本。',
      authNote: '任意有效 mca_ 應用程式金鑰（不需額外 Scope）',
      responseExample: JSON.stringify(
        {
          ok: true,
          service: 'mycloud-application-api',
          api_version: 'v1',
          panel_version: '2.0.0',
          rate_limit_per_minute: 120,
          key: {
            id: 'key-uuid',
            name: 'WHMCS 計費系統',
            prefix: 'mca_a1b2c3d4',
            scopes: ['users:read', 'users:write', 'drives:write'],
          },
        },
        null,
        2,
      ),
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/meta'),
    },
    {
      id: 'app-dashboard',
      method: 'GET',
      path: '/api/application/v1/dashboard',
      title: '取得全站系統總覽統計',
      summary: '回傳節點在線數、總使用者數、硬碟總數與儲存容量分配統計。',
      authNote: '需要 Scope：overview:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/dashboard'),
    },
  ]
}

export function buildAppUserEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-users-list',
      method: 'GET',
      path: '/api/application/v1/users',
      title: '列出所有使用者',
      summary: '取得全站使用者清單，含帳號、Email、角色、方案、容量上限與啟用狀態。',
      authNote: '需要 Scope：users:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/users'),
    },
    {
      id: 'app-users-get',
      method: 'GET',
      path: '/api/application/v1/users/{id}',
      title: '查詢單筆使用者',
      summary: '依使用者 UUID 查詢單筆使用者詳細資料與已用容量。',
      authNote: '需要 Scope：users:read',
      params: [{ name: 'id', location: 'path', required: true, description: '使用者 UUID' }],
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/users/{user_id}'),
    },
    {
      id: 'app-users-create',
      method: 'POST',
      path: '/api/application/v1/users',
      title: '建立新使用者（可同步建立初始硬碟）',
      summary: '供計費系統或自動化流程建立帳號；若指定 node_id 可同時為其分配初始硬碟。',
      authNote: '需要 Scope：users:write',
      params: [
        { name: 'username', location: 'body', required: true, description: '登入帳號（至少 3 字元）' },
        { name: 'email', location: 'body', required: true, description: '電子郵件位址' },
        { name: 'password', location: 'body', required: true, description: '初始密碼' },
        { name: 'plan_id', location: 'body', required: false, description: '儲存方案 ID（預設 plan-free）' },
        { name: 'storage_limit_gb', location: 'body', required: false, description: '容量上限（GB）' },
        { name: 'node_id', location: 'body', required: false, description: '選填：自動於指定節點建立預設硬碟' },
      ],
      requestExample: JSON.stringify(
        {
          username: 'customer01',
          email: 'customer01@example.com',
          password: 'StrongPassword123!',
          plan_id: 'plan-pro',
          storage_limit_gb: 200,
        },
        null,
        2,
      ),
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/users', {
        username: 'customer01',
        email: 'customer01@example.com',
        password: 'StrongPassword123!',
        plan_id: 'plan-pro',
        storage_limit_gb: 200,
      }),
    },
    {
      id: 'app-users-update',
      method: 'PATCH',
      path: '/api/application/v1/users/{id}',
      title: '更新使用者方案、容量或停權狀態',
      summary: '修改既有使用者的方案、容量上限、角色或啟停狀態（例如逾期未續費時停權）。',
      authNote: '需要 Scope：users:write',
      params: [
        { name: 'id', location: 'path', required: true, description: '使用者 UUID' },
        { name: 'plan_id', location: 'body', required: false, description: '新方案 ID' },
        { name: 'storage_limit_gb', location: 'body', required: false, description: '新容量上限（GB）' },
        { name: 'is_active', location: 'body', required: false, description: 'true=啟用，false=停權' },
      ],
      snippets: buildTabs(ctx, 'PATCH', '/api/application/v1/users/{user_id}', {
        plan_id: 'plan-pro',
        storage_limit_gb: 500,
        is_active: true,
      }),
    },
    {
      id: 'app-users-drives',
      method: 'GET',
      path: '/api/application/v1/users/{id}/drives',
      title: '查詢指定使用者的所有硬碟',
      summary: '取得特定使用者名下的所有硬碟與已使用空間統計。',
      authNote: '需要 Scope：drives:read',
      params: [{ name: 'id', location: 'path', required: true, description: '使用者 UUID' }],
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/users/{user_id}/drives'),
    },
  ]
}

export function buildAppDriveEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-drives-list',
      method: 'GET',
      path: '/api/application/v1/drives',
      title: '列出全站硬碟',
      summary: '查詢所有使用者硬碟、所屬節點與配額使用量。',
      authNote: '需要 Scope：drives:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/drives'),
    },
    {
      id: 'app-drives-create',
      method: 'POST',
      path: '/api/application/v1/drives',
      title: '為使用者分配新硬碟',
      summary: '在指定儲存節點上為使用者建立新硬碟並設定配額。',
      authNote: '需要 Scope：drives:write',
      params: [
        { name: 'owner_user_id', location: 'body', required: true, description: '目標使用者 UUID' },
        { name: 'node_id', location: 'body', required: true, description: '目標儲存節點 ID' },
        { name: 'name', location: 'body', required: true, description: '硬碟名稱' },
        { name: 'quota_gb', location: 'body', required: true, description: '分配配額（GB）' },
      ],
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/drives', {
        owner_user_id: '{user_id}',
        node_id: '{node_id}',
        name: '擴充硬碟',
        quota_gb: 100,
      }),
    },
    {
      id: 'app-drives-update',
      method: 'PATCH',
      path: '/api/application/v1/drives/{id}',
      title: '調整硬碟名稱或容量配額',
      summary: '動態升降級單一硬碟的容量配額（GB）或重新命名。',
      authNote: '需要 Scope：drives:write',
      snippets: buildTabs(ctx, 'PATCH', '/api/application/v1/drives/{drive_id}', {
        name: '我的硬碟（已升級）',
        quota_gb: 250,
      }),
    },
    {
      id: 'app-drives-delete',
      method: 'DELETE',
      path: '/api/application/v1/drives/{id}',
      title: '刪除指定硬碟',
      summary: '移除硬碟紀錄（危險操作，請先確認資料已備份或遷移）。',
      authNote: '需要 Scope：drives:write',
      snippets: buildTabs(ctx, 'DELETE', '/api/application/v1/drives/{drive_id}'),
    },
  ]
}

export function buildAppPlanEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-plans-list',
      method: 'GET',
      path: '/api/application/v1/plans',
      title: '列出所有儲存方案',
      summary: '取得所有可用方案與容量／單檔／速率限制。',
      authNote: '需要 Scope：plans:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/plans'),
    },
    {
      id: 'app-plans-create',
      method: 'POST',
      path: '/api/application/v1/plans',
      title: '建立儲存方案',
      summary: '新增自訂儲存方案供計費商品對應。',
      authNote: '需要 Scope：plans:write',
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/plans', {
        name: '商務版 500GB',
        storage_limit_gb: 500,
        max_file_size_mb: 10240,
      }),
    },
  ]
}

export function buildAppNodeEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-nodes-list',
      method: 'GET',
      path: '/api/application/v1/nodes',
      title: '列出所有儲存節點',
      summary: '取得各節點在線狀態、地區、容量上限與已分配空間。',
      authNote: '需要 Scope：nodes:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/nodes'),
    },
    {
      id: 'app-nodes-metrics',
      method: 'GET',
      path: '/api/application/v1/nodes/{id}/metrics',
      title: '查詢節點即時效能指標',
      summary: '取得指定節點的 CPU、記憶體與磁碟 I/O 即時回報指標。',
      authNote: '需要 Scope：nodes:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/nodes/{node_id}/metrics'),
    },
    {
      id: 'app-nodes-maintenance',
      method: 'POST',
      path: '/api/application/v1/nodes/{id}/maintenance',
      title: '切換節點維護模式',
      summary: '將指定節點切換為維護中或恢復正常服務。',
      authNote: '需要 Scope：nodes:write',
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/nodes/{node_id}/maintenance', {
        maintenance: true,
      }),
    },
  ]
}

export function buildAppCodeEndpoints(raw: Partial<ApplicationApiDocsContext>): ApiEndpointDoc[] {
  const ctx = normalizeAppDocsContext(raw)
  return [
    {
      id: 'app-redeem-create',
      method: 'POST',
      path: '/api/application/v1/redeem-codes',
      title: '簽發空間／方案兌換碼',
      summary: '適合發卡平台或活動系統自動產生兌換碼，支援空間加成或方案升級。',
      authNote: '需要 Scope：redeem:write',
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/redeem-codes', {
        type: 'quota',
        quota_gb: 50,
        max_uses: 1,
        duration_days: 30,
        note: '商城訂單 #2027001',
      }),
    },
    {
      id: 'app-invites-create',
      method: 'POST',
      path: '/api/application/v1/invites',
      title: '簽發註冊邀請碼',
      summary: '為付費會員或合作夥伴自動產生一次性或限次註冊邀請碼。',
      authNote: '需要 Scope：invites:write',
      snippets: buildTabs(ctx, 'POST', '/api/application/v1/invites', {
        plan_id: 'plan-free',
        max_uses: 1,
        expires_in_days: 7,
      }),
    },
    {
      id: 'app-audit-logs',
      method: 'GET',
      path: '/api/application/v1/audit-logs',
      title: '查詢系統稽核日誌',
      summary: '檢視管理員與所有 Application API 金鑰的操作紀錄（預設最新 100 筆）。',
      authNote: '需要 Scope：audit:read',
      snippets: buildTabs(ctx, 'GET', '/api/application/v1/audit-logs'),
    },
  ]
}

export const APPLICATION_API_ERRORS: ApiErrorCodeDoc[] = [
  {
    status: 401,
    title: 'Unauthorized（認證失敗）',
    cause: '未帶 Authorization: Bearer mca_...、誤用個人 mc_ 金鑰、金鑰錯誤或已過期。',
    solution: '請確認使用後台「開發者 API」簽發的 mca_ 金鑰，並檢查是否超過到期日。',
  },
  {
    status: 403,
    title: 'Forbidden（權限或來源受拒）',
    cause: '金鑰已暫停、缺少該端點所需的 Scope，或來源 IP 不在金鑰的 IP/CIDR 白名單內。',
    solution: '呼叫 GET /api/application/v1/meta 確認 scopes 與 allowed_ips；若經反向代理，請於後台設定受信任代理。',
  },
  {
    status: 429,
    title: 'Too Many Requests（超過限流）',
    cause: '單一金鑰每分鐘請求次數超過後台設定的 rate_limit_per_minute。',
    solution: '依據回應標頭 Retry-After 等待後重試，或於管理後台調高每分鐘限流上限。',
  },
  {
    status: 503,
    title: 'Service Unavailable（API 模式未啟用）',
    cause: '管理員尚未在後台開啟「啟用 Application API 模式」開關。',
    solution: '請管理員前往 /admin/application-api 開啟 Application API 模式並儲存。',
  },
]

export const APPLICATION_API_FAQ: ApiFaqItem[] = [
  {
    question: 'Application API（mca_）與個人 API Key（mc_）有什麼差別？',
    answer:
      '個人 API Key（mc_）僅能操作該用戶自己的硬碟檔案、WebDAV 與 S3，嚴格禁止存取管理端點；Application API（mca_）則是由管理員簽發的系統整合金鑰，專門存取 /api/application/v1/* 管理介面。',
  },
  {
    question: '如何搭配計費系統（如 WHMCS／自建商城）自動開通？',
    answer:
      '建議簽發一組僅含 users:read、users:write、drives:read、drives:write、plans:read 的金鑰並綁定伺服器固定 IP。收到訂單後依序呼叫 POST /users（可帶 node_id 同步開硬碟），續費或升級呼叫 PATCH /users/{id} 與 PATCH /drives/{id}，逾期則以 PATCH /users/{id} 設定 is_active: false。',
  },
  {
    question: '每個 Application API 操作都會留下紀錄嗎？',
    answer:
      '會。所有寫入操作皆會自動寫入系統稽核日誌（audit_logs），操作者標記為 app:<金鑰名稱>，且金鑰本身會記錄最後使用時間與來源 IP。',
  },
]
