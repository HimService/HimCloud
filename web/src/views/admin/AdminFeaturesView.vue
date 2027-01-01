<template>
  <div class="max-w-5xl mx-auto space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold">功能開關與限制中心</h1>
        <p class="text-sm text-slate-500 mt-1">
          集中控管自助註冊、邀請碼、離線下載限制、SMTP 郵件、協議開關與 Prometheus 監控端點，儲存後即時生效
        </p>
      </div>
      <button
        type="button"
        :disabled="saving"
        class="px-5 py-2.5 rounded-xl bg-blue-600 hover:bg-blue-700 disabled:opacity-60 text-white text-sm font-semibold shadow-sm"
        @click="saveAll"
      >
        {{ saving ? '儲存中...' : '儲存全部設定' }}
      </button>
    </div>

    <div v-if="notice" class="p-3.5 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 text-emerald-700 dark:text-emerald-300 text-sm">
      {{ notice }}
    </div>
    <div v-if="errorMsg" class="p-3.5 rounded-xl bg-rose-50 dark:bg-rose-950/50 text-rose-700 dark:text-rose-300 text-sm">
      {{ errorMsg }}
    </div>

    <!-- 1. 自助註冊與邀請碼設定 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-semibold text-base">自助註冊設定</h2>
          <p class="text-xs text-slate-500 mt-0.5">控制訪客是否可自行註冊帳號，以及是否強制使用邀請碼</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="form.registration.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>開放自助註冊</span>
        </label>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-3 gap-4 pt-2">
        <label class="flex items-center gap-2 text-sm p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.registration.require_invite" type="checkbox" class="size-4 accent-blue-600" />
          <span>強制需填寫邀請碼</span>
        </label>
        <label class="flex items-center gap-2 text-sm p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.registration.auto_create_drive" type="checkbox" class="size-4 accent-blue-600" />
          <span>註冊後自動建立預設硬碟</span>
        </label>
        <div>
          <label class="block text-xs text-slate-500 mb-1">預設儲存方案</label>
          <select
            v-model="form.registration.default_plan_id"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option v-for="p in plans" :key="p.id" :value="p.id">{{ p.name }} ({{ p.storage_limit_gb }} GB)</option>
          </select>
        </div>
      </div>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label class="block text-xs text-slate-500 mb-1">允許註冊的 Email 網域白名單（逗號分隔，留空不限）</label>
          <input
            v-model="regAllowedDomainsText"
            type="text"
            placeholder="例如：company.com, edu.tw"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">封鎖註冊的 Email 網域黑名單（逗號分隔）</label>
          <input
            v-model="regBlockedDomainsText"
            type="text"
            placeholder="例如：tempmail.com, mailinator.com"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
      </div>

      <!-- 邀請碼管理 -->
      <div class="pt-4 border-t border-slate-100 dark:border-slate-800 space-y-3">
        <h3 class="text-sm font-semibold">邀請碼管理</h3>
        <form class="grid grid-cols-1 sm:grid-cols-5 gap-2" @submit.prevent="createInvite">
          <input
            v-model="newInvite.code"
            type="text"
            placeholder="自訂代碼（留空自動產生）"
            class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
          <select
            v-model="newInvite.plan_id"
            class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950"
          >
            <option value="">套用預設方案</option>
            <option v-for="p in plans" :key="p.id" :value="p.id">{{ p.name }}</option>
          </select>
          <input
            v-model.number="newInvite.max_uses"
            type="number"
            min="0"
            placeholder="可用次數（0不限）"
            class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
          <input
            v-model.number="newInvite.expires_in_days"
            type="number"
            min="0"
            placeholder="有效天數（0永久）"
            class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
          <button type="submit" class="px-4 py-2 rounded-lg bg-slate-900 dark:bg-blue-600 text-white text-sm font-medium">
            簽發邀請碼
          </button>
        </form>

        <div class="overflow-x-auto">
          <table class="w-full text-xs text-left">
            <thead class="text-slate-500 border-b border-slate-200 dark:border-slate-800">
              <tr>
                <th class="py-2 pr-3">邀請碼</th>
                <th class="py-2 pr-3">已用 / 上限</th>
                <th class="py-2 pr-3">到期時間</th>
                <th class="py-2 pr-3">狀態</th>
                <th class="py-2 text-right">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
              <tr v-if="invites.length === 0">
                <td colspan="5" class="py-4 text-center text-slate-400">尚未建立任何邀請碼</td>
              </tr>
              <tr v-for="inv in invites" :key="inv.id">
                <td class="py-2.5 pr-3 font-mono font-semibold select-all">{{ inv.code }}</td>
                <td class="py-2.5 pr-3">{{ inv.used_count }} / {{ inv.max_uses === 0 ? '不限' : inv.max_uses }}</td>
                <td class="py-2.5 pr-3">{{ inv.expires_at ? new Date(inv.expires_at).toLocaleString('zh-TW') : '永久有效' }}</td>
                <td class="py-2.5 pr-3">
                  <span
                    class="px-2 py-0.5 rounded-full"
                    :class="inv.revoked ? 'bg-rose-100 text-rose-700 dark:bg-rose-950 dark:text-rose-300' : 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'"
                  >
                    {{ inv.revoked ? '已撤銷' : '有效' }}
                  </span>
                </td>
                <td class="py-2.5 text-right space-x-2">
                  <button type="button" class="text-blue-600 hover:underline" @click="copyText(inv.code)">複製</button>
                  <button v-if="!inv.revoked" type="button" class="text-rose-600 hover:underline" @click="revokeInvite(inv.id)">撤銷</button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 2. 離線下載開關與限制 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-semibold text-base">離線下載（Remote Download）限制</h2>
          <p class="text-xs text-slate-500 mt-0.5">允許使用者貼上 HTTP/HTTPS 連結由伺服器背景代抓至硬碟，並內建 SSRF 防護</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="form.remote_download.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用離線下載</span>
        </label>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-4">
        <div>
          <label class="block text-xs text-slate-500 mb-1">單檔大小上限（MiB，0 依方案上限）</label>
          <input
            v-model.number="form.remote_download.max_file_size_mb"
            type="number"
            min="0"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">每人同時下載任務上限（1～20）</label>
          <input
            v-model.number="form.remote_download.max_concurrent_per_user"
            type="number"
            min="1"
            max="20"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">單次任務逾時秒數（30～7200）</label>
          <input
            v-model.number="form.remote_download.timeout_seconds"
            type="number"
            min="30"
            max="7200"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
      </div>

      <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
        <input v-model="form.remote_download.block_private_ip" type="checkbox" class="size-4 accent-blue-600" />
        <span>啟用 SSRF 防護：封鎖存取內網與本機 IP（127.0.0.1 / 10.x / 192.168.x / 169.254.x）</span>
      </label>

      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label class="block text-xs text-slate-500 mb-1">允許下載網域白名單（逗號分隔，留空不限）</label>
          <input
            v-model="rdlAllowedDomainsText"
            type="text"
            placeholder="例如：github.com, releases.ubuntu.com"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">封鎖下載網域黑名單（逗號分隔）</label>
          <input
            v-model="rdlBlockedDomainsText"
            type="text"
            placeholder="例如：malicious.example"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent"
          />
        </div>
      </div>
    </section>

    <!-- 3. 協議與安全開關 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <h2 class="font-semibold text-base">系統安全與協議全域開關</h2>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.security.instant_upload_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用同節點 SHA-256 秒傳與去重</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.security.password_reset_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用忘記密碼郵件重設（需同步啟用 SMTP）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.security.webdav_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 WebDAV 掛載介面（支援 PUT/MOVE/COPY）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.security.s3_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 S3 相容物件介面</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.security.s3_sigv4_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用標準 AWS S3 SigV4（ListObjectsV2 / Multipart）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.remote_download.batch_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>離線下載：允許批次貼上多個連結</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.remote_download.allow_custom_headers" type="checkbox" class="size-4 accent-blue-600" />
          <span>離線下載：允許自訂 HTTP Header</span>
        </label>
      </div>
    </section>

    <!-- 3.5 進階儲存、資料可靠性與高可用開關 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div>
        <h2 class="font-semibold text-base">進階儲存、資料可靠性與高可用（可獨立開關）</h2>
        <p class="text-xs text-slate-500 mt-0.5">單獨控制 Node 靜態加密、多節點副本同步、Bit-Rot 巡檢、孤兒物件 GC 與外部 S3/R2 後端</p>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-sm">
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.storage.at_rest_encryption_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 Node 端 AES-256-GCM 靜態加密</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.storage.replication_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用多節點副本同步（Replication）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.integrity.scrub_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用定期 Bit-Rot SHA-256 物件巡檢</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.integrity.orphan_gc_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用孤兒實體物件自動清理（Orphan GC）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.storage.external_s3_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用外部 S3 / R2 / B2 物件儲存後端</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.redeem.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用空間／方案兌換碼系統（Redeem Code）</span>
        </label>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 pt-2">
        <div>
          <label class="block text-xs text-slate-500 mb-1">Bit-Rot 巡檢間隔（小時）</label>
          <input v-model.number="form.integrity.scrub_interval_hours" type="number" min="1" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">孤兒物件保護期（小時）</label>
          <input v-model.number="form.integrity.orphan_gc_grace_hours" type="number" min="0" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">副本目標數量（2～5）</label>
          <input v-model.number="form.storage.replication_factor" type="number" min="2" max="5" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
      </div>

      <div v-if="form.storage.external_s3_enabled" class="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <input v-model="form.storage.external_s3_endpoint" type="text" placeholder="S3 Endpoint URL (例: https://xxx.r2.cloudflarestorage.com)" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.storage.external_s3_bucket" type="text" placeholder="Bucket 名稱" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.storage.external_s3_region" type="text" placeholder="Region (例: auto)" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.storage.external_s3_access_key" type="text" placeholder="Access Key ID" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.storage.external_s3_secret_key" type="password" :placeholder="form.storage.has_external_s3_secret ? 'Secret Key（已設定，留空不變）' : 'Secret Access Key'" class="sm:col-span-2 px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
    </section>

    <!-- 3.6 配額預警、事件通知、搜尋、介面、認證與外部外掛開關 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div>
        <h2 class="font-semibold text-base">通知、搜尋、認證與外部外掛開關</h2>
        <p class="text-xs text-slate-500 mt-0.5">所有外部整合皆為可選外掛，未啟用時不佔用任何外部依賴</p>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-3 text-sm">
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.notifications.quota_alert_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>配額預警通知（80%/95%）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.notifications.event_webhook_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>事件驅動通知（Telegram/Webhook）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.search.tags_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>檔案標籤系統（Tags）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.search.fts_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>SQLite FTS5 全文檢索</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.ui.i18n_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>多語系切換（繁中／英文）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.ui.pwa_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>PWA 漸進式網頁應用支援</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.auth.oidc_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>OIDC / OAuth2 單一登入</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.auth.passkey_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>WebAuthn Passkey 無密碼登入</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.shares.watermark_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>分享浮水印與僅檢視禁止下載</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.media.webp_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>WebP 現代圖片縮圖</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.media.ffmpeg_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>FFmpeg 影片縮圖／轉碼（選配）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.integrations.wopi_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>WOPI Office 線上協作（選配）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.integrations.clamav_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>ClamAV 上傳掃毒（選配）</span>
        </label>
        <label class="flex items-center gap-2.5 p-3 rounded-xl bg-slate-50 dark:bg-slate-800/60 cursor-pointer">
          <input v-model="form.integrations.aria2_enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>aria2 RPC 離線下載（選配）</span>
        </label>
      </div>

      <div v-if="form.notifications.event_webhook_enabled" class="grid grid-cols-1 sm:grid-cols-3 gap-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <input v-model="form.notifications.telegram_bot_token" type="password" :placeholder="form.notifications.has_telegram_token ? 'Telegram Bot Token（已設定）' : 'Telegram Bot Token'" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.notifications.telegram_chat_id" type="text" placeholder="Telegram Chat ID" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.notifications.generic_webhook_url" type="text" placeholder="通用 Webhook URL (POST JSON)" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>

      <div v-if="form.auth.oidc_enabled" class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <input v-model="form.auth.oidc_provider_name" type="text" placeholder="顯示名稱（例：Google / Authentik）" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.auth.oidc_issuer_url" type="text" placeholder="OIDC Issuer URL" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.auth.oidc_client_id" type="text" placeholder="OIDC Client ID" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-model="form.auth.oidc_client_secret" type="password" :placeholder="form.auth.has_oidc_client_secret ? 'OIDC Client Secret（已設定）' : 'OIDC Client Secret'" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>

      <div v-if="form.media.ffmpeg_enabled || form.integrations.wopi_enabled || form.integrations.clamav_enabled || form.integrations.aria2_enabled" class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <input v-if="form.media.ffmpeg_enabled" v-model="form.media.ffmpeg_path" type="text" placeholder="FFmpeg 執行檔路徑（預設 ffmpeg）" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-if="form.integrations.wopi_enabled" v-model="form.integrations.wopi_server_url" type="text" placeholder="OnlyOffice / Collabora WOPI URL" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-if="form.integrations.clamav_enabled" v-model="form.integrations.clamav_addr" type="text" placeholder="ClamAV clamd TCP 位址（預設 127.0.0.1:3310）" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        <input v-if="form.integrations.aria2_enabled" v-model="form.integrations.aria2_rpc_url" type="text" placeholder="aria2 JSON-RPC URL（例：http://127.0.0.1:6800/jsonrpc）" class="px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
    </section>

    <!-- 4. SMTP 郵件伺服器 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-semibold text-base">SMTP 外寄郵件設定</h2>
          <p class="text-xs text-slate-500 mt-0.5">用於發送忘記密碼重設連結與系統通知</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="form.smtp.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 SMTP</span>
        </label>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-4">
        <div class="sm:col-span-2">
          <label class="block text-xs text-slate-500 mb-1">SMTP 主機</label>
          <input v-model="form.smtp.host" type="text" placeholder="smtp.gmail.com" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">連接埠</label>
          <input v-model.number="form.smtp.port" type="number" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">SMTP 帳號</label>
          <input v-model="form.smtp.username" type="text" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">
            SMTP 密碼 {{ form.smtp.has_password ? '（已設定，留空不變）' : '' }}
          </label>
          <input v-model="form.smtp.password" type="password" placeholder="留空保留原密碼" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">寄件者位址（From）</label>
          <input v-model="form.smtp.from" type="text" placeholder="MyCloud <noreply@example.com>" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 items-center">
        <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
          <input
            v-model="form.smtp.use_starttls"
            type="checkbox"
            class="size-4 accent-blue-600"
            @change="onToggleStarttls"
          />
          <span>使用 STARTTLS（587）</span>
        </label>
        <label class="inline-flex items-center gap-2 text-sm cursor-pointer">
          <input
            v-model="form.smtp.use_tls"
            type="checkbox"
            class="size-4 accent-blue-600"
            @change="onToggleTls"
          />
          <span>使用直連 TLS/SMTPS（465）</span>
        </label>
        <div>
          <input v-model="form.smtp.public_base_url" type="text" placeholder="網站對外網址（選填，供郵件連結用）" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
        </div>
      </div>

      <div class="space-y-1.5 pt-2 border-t border-slate-100 dark:border-slate-800">
        <div class="flex flex-wrap gap-2">
          <input v-model="smtpTestTo" type="email" placeholder="輸入收件人信箱以測試寄信" class="flex-1 min-w-[220px] px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
          <button
            type="button"
            :disabled="testingSMTP || !smtpTestTo.trim()"
            class="px-4 py-2 rounded-lg border border-slate-300 dark:border-slate-700 text-sm font-medium hover:bg-slate-50 dark:hover:bg-slate-800 disabled:opacity-50"
            @click="sendTestSMTP"
          >
            {{ testingSMTP ? '寄送中...' : '發送測試郵件' }}
          </button>
        </div>
        <p class="text-xs text-slate-400">提示：測試郵件將使用「已儲存」的 SMTP 設定寄出，修改參數後請先點擊頂部「儲存全部設定」。</p>
      </div>
    </section>

    <!-- 5. Prometheus /metrics 監控 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-semibold text-base">Prometheus 監控端點（GET /metrics）</h2>
          <p class="text-xs text-slate-500 mt-0.5">輸出節點在線數、硬碟容量、HTTP 請求數、秒傳次數與 Go 執行期指標</p>
        </div>
        <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
          <input v-model="form.metrics.enabled" type="checkbox" class="size-4 accent-blue-600" />
          <span>啟用 /metrics</span>
        </label>
      </div>
      <div>
        <label class="block text-xs text-slate-500 mb-1">
          選用 Bearer Token 保護 {{ form.metrics.has_token ? '（已設定，留空不變）' : '（留空代表無需認證，建議搭配防火牆或設定 Token）' }}
        </label>
        <input v-model="form.metrics.bearer_token" type="password" placeholder="輸入保護 /metrics 的 Bearer Token" class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent" />
      </div>
    </section>

    <!-- 6. Cloudflare 免費隧道真實 IP 防護、Turnstile 與專屬診斷 -->
    <section class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="font-semibold text-base">Cloudflare 免費隧道防護與專屬診斷</h2>
          <p class="text-xs text-slate-500 mt-0.5">管理真實 IP（CF-Connecting-IP）受信任代理、Turnstile 人機驗證，並即時檢測 100 MiB／防快取／隧道合規狀態</p>
        </div>
        <button
          type="button"
          :disabled="runningCFDiag"
          class="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-700 text-white text-sm font-medium disabled:opacity-50"
          @click="runCloudflareDiagnostics"
        >
          {{ runningCFDiag ? '診斷中...' : '執行 CF 隧道診斷' }}
        </button>
      </div>

      <!-- 真實 IP 受信任代理設定 -->
      <div class="space-y-3 pt-2 border-t border-slate-100 dark:border-slate-800">
        <h3 class="text-sm font-semibold">真實 IP 信任代理（防止限流誤封與 IP 偽造）</h3>
        <div class="flex flex-wrap gap-6 text-sm">
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.trust_local_cloudflared" type="checkbox" class="size-4 accent-blue-600" />
            <span>信任本機 cloudflared 迴路（127.0.0.1 / ::1）</span>
          </label>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.trust_cloudflare_cidrs" type="checkbox" class="size-4 accent-blue-600" />
            <span>信任 Cloudflare 官方邊緣 IPv4 / IPv6 網段</span>
          </label>
        </div>
        <div>
          <label class="block text-xs text-slate-500 mb-1">額外受信任代理 IP / CIDR（逗號或空白分隔，例如 Docker Bridge 網段 172.17.0.0/16）</label>
          <input
            v-model="cfExtraProxiesText"
            type="text"
            placeholder="例如：172.17.0.0/16, 10.0.0.2"
            class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono"
          />
        </div>
      </div>

      <!-- Cloudflare Turnstile 人機驗證 -->
      <div class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
        <div class="flex items-center justify-between">
          <div>
            <h3 class="text-sm font-semibold">Cloudflare Turnstile 人機驗證</h3>
            <p class="text-xs text-slate-500">免費防機器人驗證，保護公開登入、註冊、忘記密碼與分享密碼輸入頁</p>
          </div>
          <label class="inline-flex items-center gap-2 text-sm font-medium cursor-pointer">
            <input v-model="form.cloudflare.turnstile_enabled" type="checkbox" class="size-4 accent-blue-600" />
            <span>啟用 Turnstile</span>
          </label>
        </div>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs text-slate-500 mb-1">Site Key（公開金鑰）</label>
            <input v-model="form.cloudflare.turnstile_site_key" type="text" placeholder="0x4AAAAAAA..." class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono" />
          </div>
          <div>
            <label class="block text-xs text-slate-500 mb-1">
              Secret Key {{ form.cloudflare.has_turnstile_secret ? '（已儲存，留空不變）' : '（伺服器端機密金鑰）' }}
            </label>
            <input v-model="form.cloudflare.turnstile_secret_key" type="password" placeholder="0x4AAAAAAA..." class="w-full px-3 py-2 text-sm rounded-lg border border-slate-300 dark:border-slate-700 bg-transparent font-mono" />
          </div>
        </div>
        <div class="flex flex-wrap gap-5 text-sm">
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.turnstile_protect_register" type="checkbox" class="size-4 accent-blue-600" />
            <span>保護自助註冊</span>
          </label>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.turnstile_protect_forgot" type="checkbox" class="size-4 accent-blue-600" />
            <span>保護忘記密碼</span>
          </label>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.turnstile_protect_share" type="checkbox" class="size-4 accent-blue-600" />
            <span>保護公開分享密碼頁</span>
          </label>
          <label class="inline-flex items-center gap-2 cursor-pointer">
            <input v-model="form.cloudflare.turnstile_protect_login" type="checkbox" class="size-4 accent-blue-600" />
            <span>保護帳密登入（進階）</span>
          </label>
        </div>
      </div>

      <!-- 即時診斷報告 -->
      <div v-if="cfReport" class="space-y-3 pt-4 border-t border-slate-100 dark:border-slate-800">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
          <div class="flex flex-wrap items-center gap-3 text-slate-600 dark:text-slate-300">
            <span>來源連線：<strong class="font-mono">{{ cfReport.request.remote_ip }}</strong></span>
            <span>解析真實 IP：<strong class="font-mono text-blue-600 dark:text-blue-400">{{ cfReport.request.resolved_ip }}</strong>（{{ cfReport.request.source_header }}）</span>
            <span v-if="cfReport.request.cf_ray">CF-Ray：<strong class="font-mono">{{ cfReport.request.cf_ray }}</strong></span>
          </div>
          <span
            class="px-2.5 py-0.5 rounded-full font-semibold"
            :class="cfReport.summary === 'healthy' ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300' : cfReport.summary === 'action_required' ? 'bg-rose-100 text-rose-700 dark:bg-rose-950/60 dark:text-rose-300' : 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'"
          >
            {{ cfReport.summary === 'healthy' ? '狀態良好' : cfReport.summary === 'action_required' ? '需立即修正' : '建議調整' }}
          </span>
        </div>

        <div class="space-y-2">
          <div
            v-for="chk in cfReport.checks"
            :key="chk.id"
            class="p-3 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40 space-y-1"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="text-sm font-medium">{{ chk.title }}</span>
              <span
                class="text-xs px-2 py-0.5 rounded-full font-semibold shrink-0"
                :class="chk.status === 'pass' ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300' : chk.status === 'fail' ? 'bg-rose-100 text-rose-700 dark:bg-rose-950/60 dark:text-rose-300' : 'bg-amber-100 text-amber-700 dark:bg-amber-950/60 dark:text-amber-300'"
              >
                {{ chk.status === 'pass' ? '通過' : chk.status === 'fail' ? '異常' : '注意' }}
              </span>
            </div>
            <p class="text-xs text-slate-600 dark:text-slate-300">{{ chk.detail }}</p>
            <p v-if="chk.recommendation" class="text-xs text-blue-600 dark:text-blue-400">建議：{{ chk.recommendation }}</p>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { apiRequest } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import { copyToClipboard } from '@/utils/clipboard'

const { confirmDelete } = useConfirm()

interface FeatureSettings {
  registration: {
    enabled: boolean
    require_invite: boolean
    default_plan_id: string
    auto_create_drive: boolean
    allowed_email_domains: string[]
    blocked_email_domains: string[]
  }
  remote_download: {
    enabled: boolean
    max_file_size_mb: number
    max_concurrent_per_user: number
    timeout_seconds: number
    allowed_domains: string[]
    blocked_domains: string[]
    block_private_ip: boolean
    batch_enabled: boolean
    allow_custom_headers: boolean
  }
  smtp: {
    enabled: boolean
    host: string
    port: number
    username: string
    password?: string
    has_password?: boolean
    from: string
    use_tls: boolean
    use_starttls: boolean
    public_base_url: string
  }
  security: {
    password_reset_enabled: boolean
    instant_upload_enabled: boolean
    webdav_enabled: boolean
    s3_enabled: boolean
    s3_sigv4_enabled: boolean
  }
  metrics: {
    enabled: boolean
    bearer_token?: string
    has_token?: boolean
  }
  integrity: {
    scrub_enabled: boolean
    scrub_interval_hours: number
    orphan_gc_enabled: boolean
    orphan_gc_grace_hours: number
  }
  notifications: {
    quota_alert_enabled: boolean
    quota_warn_percent: number
    quota_crit_percent: number
    event_webhook_enabled: boolean
    telegram_bot_token?: string
    has_telegram_token?: boolean
    telegram_chat_id: string
    generic_webhook_url: string
    notify_on_request_upload: boolean
    notify_on_node_offline: boolean
    notify_on_integrity_error: boolean
  }
  redeem: {
    enabled: boolean
  }
  search: {
    tags_enabled: boolean
    fts_enabled: boolean
  }
  ui: {
    i18n_enabled: boolean
    default_locale: string
    pwa_enabled: boolean
  }
  auth: {
    oidc_enabled: boolean
    oidc_provider_name: string
    oidc_issuer_url: string
    oidc_client_id: string
    oidc_client_secret?: string
    has_oidc_client_secret?: boolean
    oidc_auto_register: boolean
    passkey_enabled: boolean
    passkey_rp_id: string
    passkey_rp_origin: string
  }
  shares: {
    watermark_enabled: boolean
    default_watermark_text: string
  }
  media: {
    webp_enabled: boolean
    ffmpeg_enabled: boolean
    ffmpeg_path: string
    hls_transcode_enabled: boolean
  }
  integrations: {
    wopi_enabled: boolean
    wopi_server_url: string
    clamav_enabled: boolean
    clamav_addr: string
    clamav_quarantine_on_detect: boolean
    aria2_enabled: boolean
    aria2_rpc_url: string
    aria2_secret?: string
    has_aria2_secret?: boolean
  }
  storage: {
    at_rest_encryption_enabled: boolean
    replication_enabled: boolean
    replication_factor: number
    external_s3_enabled: boolean
    external_s3_endpoint: string
    external_s3_bucket: string
    external_s3_region: string
    external_s3_access_key: string
    external_s3_secret_key?: string
    has_external_s3_secret?: boolean
  }
  cloudflare: {
    trust_local_cloudflared: boolean
    trust_cloudflare_cidrs: boolean
    extra_trusted_proxies: string[]
    turnstile_enabled: boolean
    turnstile_site_key: string
    turnstile_secret_key?: string
    has_turnstile_secret?: boolean
    turnstile_protect_login: boolean
    turnstile_protect_register: boolean
    turnstile_protect_forgot: boolean
    turnstile_protect_share: boolean
  }
}

interface CloudflareDiagnosticReport {
  checked_at: string
  summary: 'healthy' | 'warning' | 'action_required'
  request: {
    remote_ip: string
    resolved_ip: string
    source_header: string
    via_cloudflare: boolean
    cf_ray?: string
    cf_country?: string
    trusted_proxy_hit: boolean
  }
  checks: Array<{
    id: string
    title: string
    status: 'pass' | 'warn' | 'fail'
    detail: string
    recommendation?: string
  }>
}

interface InviteItem {
  id: string
  code: string
  plan_id?: string
  max_uses: number
  used_count: number
  expires_at?: string
  revoked: boolean
}

interface PlanItem {
  id: string
  name: string
  storage_limit_gb: number
}

const form = ref<FeatureSettings>({
  registration: { enabled: false, require_invite: true, default_plan_id: 'plan-free', auto_create_drive: true, allowed_email_domains: [], blocked_email_domains: [] },
  remote_download: { enabled: false, max_file_size_mb: 2048, max_concurrent_per_user: 2, timeout_seconds: 600, allowed_domains: [], blocked_domains: [], block_private_ip: true, batch_enabled: true, allow_custom_headers: false },
  smtp: { enabled: false, host: '', port: 587, username: '', password: '', from: '', use_tls: false, use_starttls: true, public_base_url: '' },
  security: { password_reset_enabled: false, instant_upload_enabled: true, webdav_enabled: true, s3_enabled: true, s3_sigv4_enabled: false },
  metrics: { enabled: false, bearer_token: '' },
  integrity: { scrub_enabled: false, scrub_interval_hours: 168, orphan_gc_enabled: false, orphan_gc_grace_hours: 24 },
  notifications: { quota_alert_enabled: false, quota_warn_percent: 80, quota_crit_percent: 95, event_webhook_enabled: false, telegram_bot_token: '', telegram_chat_id: '', generic_webhook_url: '', notify_on_request_upload: true, notify_on_node_offline: true, notify_on_integrity_error: true },
  redeem: { enabled: false },
  search: { tags_enabled: true, fts_enabled: true },
  ui: { i18n_enabled: true, default_locale: 'zh-TW', pwa_enabled: true },
  auth: { oidc_enabled: false, oidc_provider_name: 'SSO 單一登入', oidc_issuer_url: '', oidc_client_id: '', oidc_client_secret: '', oidc_auto_register: false, passkey_enabled: false, passkey_rp_id: '', passkey_rp_origin: '' },
  shares: { watermark_enabled: false, default_watermark_text: 'MyCloud 機密預覽' },
  media: { webp_enabled: true, ffmpeg_enabled: false, ffmpeg_path: 'ffmpeg', hls_transcode_enabled: false },
  integrations: { wopi_enabled: false, wopi_server_url: '', clamav_enabled: false, clamav_addr: '127.0.0.1:3310', clamav_quarantine_on_detect: true, aria2_enabled: false, aria2_rpc_url: '', aria2_secret: '' },
  storage: { at_rest_encryption_enabled: false, replication_enabled: false, replication_factor: 2, external_s3_enabled: false, external_s3_endpoint: '', external_s3_bucket: '', external_s3_region: 'auto', external_s3_access_key: '', external_s3_secret_key: '' },
  cloudflare: { trust_local_cloudflared: false, trust_cloudflare_cidrs: false, extra_trusted_proxies: [], turnstile_enabled: false, turnstile_site_key: '', turnstile_secret_key: '', turnstile_protect_login: false, turnstile_protect_register: true, turnstile_protect_forgot: true, turnstile_protect_share: false },
})

const regAllowedDomainsText = ref('')
const regBlockedDomainsText = ref('')
const rdlAllowedDomainsText = ref('')
const rdlBlockedDomainsText = ref('')
const cfExtraProxiesText = ref('')
const cfReport = ref<CloudflareDiagnosticReport | null>(null)
const runningCFDiag = ref(false)

const plans = ref<PlanItem[]>([])
const invites = ref<InviteItem[]>([])
const newInvite = ref({ code: '', plan_id: '', max_uses: 1, expires_in_days: 7 })
const smtpTestTo = ref('')
const saving = ref(false)
const testingSMTP = ref(false)
const notice = ref('')
const errorMsg = ref('')

function parseCSV(text: string): string[] {
  return text.split(/[\s,]+/).map((s) => s.trim()).filter(Boolean)
}

async function load() {
  const [featRes, planRes, invRes] = await Promise.all([
    apiRequest<{ features: FeatureSettings }>('/api/v1/admin/features'),
    apiRequest<{ plans: PlanItem[] }>('/api/v1/admin/plans'),
    apiRequest<{ invites: InviteItem[] }>('/api/v1/admin/invites'),
  ])
  form.value = {
    ...form.value,
    ...featRes.features,
    cloudflare: featRes.features.cloudflare || form.value.cloudflare,
  }
  regAllowedDomainsText.value = (featRes.features.registration.allowed_email_domains || []).join(', ')
  regBlockedDomainsText.value = (featRes.features.registration.blocked_email_domains || []).join(', ')
  rdlAllowedDomainsText.value = (featRes.features.remote_download.allowed_domains || []).join(', ')
  rdlBlockedDomainsText.value = (featRes.features.remote_download.blocked_domains || []).join(', ')
  cfExtraProxiesText.value = (form.value.cloudflare.extra_trusted_proxies || []).join(', ')
  plans.value = planRes.plans || []
  invites.value = invRes.invites || []
}

async function saveAll() {
  saving.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    form.value.registration.allowed_email_domains = parseCSV(regAllowedDomainsText.value)
    form.value.registration.blocked_email_domains = parseCSV(regBlockedDomainsText.value)
    form.value.remote_download.allowed_domains = parseCSV(rdlAllowedDomainsText.value)
    form.value.remote_download.blocked_domains = parseCSV(rdlBlockedDomainsText.value)
    form.value.cloudflare.extra_trusted_proxies = parseCSV(cfExtraProxiesText.value)
    const res = await apiRequest<{ features: FeatureSettings; message: string }>('/api/v1/admin/features', {
      method: 'PUT',
      body: JSON.stringify({ features: form.value }),
    })
    form.value = res.features
    notice.value = res.message || '設定已儲存'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '儲存設定失敗'
  } finally {
    saving.value = false
  }
}

function onToggleStarttls() {
  if (form.value.smtp.use_starttls) {
    form.value.smtp.use_tls = false
  }
}

function onToggleTls() {
  if (form.value.smtp.use_tls) {
    form.value.smtp.use_starttls = false
  }
}

async function reloadInvites() {
  const invRes = await apiRequest<{ invites: InviteItem[] }>('/api/v1/admin/invites')
  invites.value = invRes.invites || []
}

async function createInvite() {
  errorMsg.value = ''
  try {
    await apiRequest('/api/v1/admin/invites', {
      method: 'POST',
      body: JSON.stringify(newInvite.value),
    })
    newInvite.value.code = ''
    // 僅重載邀請碼清單，避免覆蓋管理員在本頁尚未儲存的其他設定修改
    await reloadInvites()
    notice.value = '已簽發新邀請碼'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '簽發邀請碼失敗'
  }
}

async function revokeInvite(id: string) {
  const target = invites.value.find((item) => item.id === id)
  const confirmed = await confirmDelete({
    title: '撤銷邀請碼',
    message: `確定要永久撤銷邀請碼「${target?.code || id}」嗎？`,
    detail: '撤銷後此邀請碼將立即失效，且無法重新啟用。',
    confirmText: '確認撤銷',
  })
  if (!confirmed) return
  errorMsg.value = ''
  try {
    await apiRequest(`/api/v1/admin/invites/${id}`, { method: 'DELETE' })
    await reloadInvites()
    notice.value = '已撤銷邀請碼'
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '撤銷邀請碼失敗'
  }
}

async function sendTestSMTP() {
  if (!smtpTestTo.value.trim()) return
  testingSMTP.value = true
  notice.value = ''
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ message: string }>('/api/v1/admin/smtp/test', {
      method: 'POST',
      body: JSON.stringify({ to: smtpTestTo.value.trim() }),
    })
    notice.value = res.message
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '測試寄信失敗'
  } finally {
    testingSMTP.value = false
  }
}

async function copyText(v: string) {
  errorMsg.value = ''
  const ok = await copyToClipboard(v)
  if (!ok) {
    errorMsg.value = '無法存取剪貼簿，請手動選取複製邀請碼'
    return
  }
  notice.value = `已複製邀請碼：${v}`
}

async function runCloudflareDiagnostics() {
  runningCFDiag.value = true
  errorMsg.value = ''
  try {
    const res = await apiRequest<{ report: CloudflareDiagnosticReport }>('/api/v1/admin/diagnostics/cloudflare')
    cfReport.value = res.report
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '執行 Cloudflare 隧道診斷失敗'
  } finally {
    runningCFDiag.value = false
  }
}

onMounted(() => {
  void load()
})
</script>
