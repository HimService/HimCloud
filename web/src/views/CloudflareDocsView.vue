<template>
  <div class="max-w-5xl mx-auto space-y-6 pb-10">
    <!-- 頁首與麵包屑 -->
    <div class="flex flex-wrap items-start justify-between gap-4">
      <div>
        <div class="flex items-center gap-2 text-xs text-slate-500 mb-1">
          <RouterLink to="/admin/features" class="hover:text-blue-600 transition-colors">功能與限制</RouterLink>
          <span>/</span>
          <RouterLink to="/admin/features/cloudflare" class="hover:text-blue-600 transition-colors">
            Cloudflare 隧道與防護
          </RouterLink>
          <span>/</span>
          <span>欄位設定手冊</span>
        </div>
        <h1 class="text-2xl font-bold flex items-center gap-2.5">
          <ShieldCheck class="size-6 text-blue-600 dark:text-blue-400" />
          <span>Cloudflare 隧道防護與 Turnstile 設定指南（Docs）</span>
        </h1>
        <p class="text-sm text-slate-500 mt-1">
          完整說明「真實 IP 信任代理」與「Cloudflare Turnstile 人機驗證」每一個欄位的勾選原則、填寫範例與預覽診斷流程。
        </p>
      </div>

      <RouterLink
        to="/admin/features/cloudflare"
        class="inline-flex items-center gap-2 px-4 py-2 rounded-xl border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 text-sm font-medium transition-colors"
      >
        <ArrowLeft class="size-4" />
        <span>返回 Cloudflare 設定頁</span>
      </RouterLink>
    </div>

    <!-- 快速目錄導覽 -->
    <nav class="p-4 rounded-2xl bg-slate-50 dark:bg-slate-900/70 border border-slate-200 dark:border-slate-800 flex flex-wrap items-center gap-3 text-xs font-medium">
      <span class="text-slate-500">快速跳轉：</span>
      <a href="#trusted-proxy" class="px-2.5 py-1 rounded-lg bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 hover:border-blue-500 text-slate-700 dark:text-slate-200">
        1. 真實 IP 信任代理
      </a>
      <a href="#turnstile" class="px-2.5 py-1 rounded-lg bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 hover:border-blue-500 text-slate-700 dark:text-slate-200">
        2. Cloudflare Turnstile 人機驗證
      </a>
      <a href="#dry-run-workflow" class="px-2.5 py-1 rounded-lg bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 hover:border-blue-500 text-slate-700 dark:text-slate-200">
        3. 草稿預覽測試與一鍵修復
      </a>
      <a href="#faq" class="px-2.5 py-1 rounded-lg bg-white dark:bg-slate-800 border border-slate-200 dark:border-slate-700 hover:border-blue-500 text-slate-700 dark:text-slate-200">
        4. 常見錯誤與排錯
      </a>
    </nav>

    <!-- 區塊 1：真實 IP 信任代理 -->
    <section
      id="trusted-proxy"
      class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5 scroll-mt-6"
    >
      <div class="space-y-1">
        <h2 class="text-lg font-bold flex items-center gap-2">
          <Network class="size-5 text-blue-600 dark:text-blue-400" />
          <span>1. 真實 IP 信任代理（防止限流誤封與 IP 偽造）</span>
        </h2>
        <p class="text-sm text-slate-500">
          當流量經過 Cloudflare Tunnel（<code>cloudflared</code>）或反向代理時，MyCloud 看到的 TCP 連線來源會是代理主機的 IP。
          唯有將該代理列入受信任清單，系統才會採信 <code>CF-Connecting-IP</code> 還原訪客真實 IP；否則所有訪客都會被記成同一個代理 IP，一人密碼輸入錯誤就可能連坐封鎖全站。
        </p>
      </div>

      <!-- 情境速查表 -->
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs border-collapse">
          <thead>
            <tr class="border-b border-slate-200 dark:border-slate-800 text-slate-500">
              <th class="py-2.5 pr-4 font-semibold">你的部署架構</th>
              <th class="py-2.5 pr-4 font-semibold">建議勾選 / 填寫項目</th>
              <th class="py-2.5 font-semibold">說明</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 dark:divide-slate-800/80 text-slate-700 dark:text-slate-300">
            <tr>
              <td class="py-3 pr-4 font-medium">同機部署 / Pterodactyl 容器內建 <code>cloudflared</code></td>
              <td class="py-3 pr-4">
                勾選 <strong>信任本機 cloudflared 迴路（127.0.0.1 / ::1）</strong>
              </td>
              <td class="py-3">Tunnel 目標設為 <code>http://127.0.0.1:&lt;埠號&gt;</code> 時直接生效，最安全。</td>
            </tr>
            <tr>
              <td class="py-3 pr-4 font-medium"><code>cloudflared</code> 位於另一台區網主機（例如 <code>192.168.0.61</code>）</td>
              <td class="py-3 pr-4">
                在「額外受信任代理」填入 <code class="font-mono font-semibold text-blue-600 dark:text-blue-400">192.168.0.61/32</code>
              </td>
              <td class="py-3">僅信任該台固定 IP 主機，建議於路由器綁定 DHCP 固定 IP。</td>
            </tr>
            <tr>
              <td class="py-3 pr-4 font-medium">Docker Compose 獨立 <code>cloudflared</code> / Nginx / Caddy 容器</td>
              <td class="py-3 pr-4">
                在「額外受信任代理」填入容器內網 CIDR（如 <code class="font-mono font-semibold text-blue-600 dark:text-blue-400">172.17.0.0/16</code>）
              </td>
              <td class="py-3">可直接先跑一次診斷，系統會偵測實際來源 IP 並提供一鍵加入按鈕。</td>
            </tr>
            <tr>
              <td class="py-3 pr-4 font-medium">未使用 Tunnel，直接透過 Cloudflare Orange Cloud 代理連回公網 IP</td>
              <td class="py-3 pr-4">
                勾選 <strong>信任 Cloudflare 官方邊緣 IPv4 / IPv6 網段</strong>
              </td>
              <td class="py-3">同時務必在主機防火牆限制僅允許 Cloudflare IP 連線，防止繞過 CDN 偽造標頭。</td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- 逐欄說明 -->
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4 pt-2">
        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40 space-y-1.5">
          <h3 class="text-sm font-semibold">☑ 信任本機 cloudflared 迴路（127.0.0.1 / ::1）</h3>
          <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
            自動信任 <code>127.0.0.1/32</code> 與 <code>::1/128</code>。當 <code>cloudflared</code> 與 MyCloud 位於同一台機器且 Tunnel Service 指向 <code>127.0.0.1</code> 時勾選即可，<strong>不需</strong>再手動填到下方輸入框。
          </p>
        </div>

        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 bg-slate-50/60 dark:bg-slate-950/40 space-y-1.5">
          <h3 class="text-sm font-semibold">☑ 信任 Cloudflare 官方邊緣 IPv4 / IPv6 網段</h3>
          <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
            自動信任 Cloudflare 公開的官方邊緣節點 CIDR。若你是用 <strong>Cloudflare Tunnel</strong>，連線來源其實是內網的 <code>cloudflared</code> 而非 CF 邊緣公網 IP，通常<strong>不需要</strong>勾選此項。
          </p>
        </div>
      </div>

      <!-- 額外受信任代理 IP / CIDR 規範 -->
      <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-3">
        <h3 class="text-sm font-semibold">✎ 額外受信任代理 IP / CIDR（逗號或空白分隔）</h3>
        <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
          可填入一筆或多筆 IPv4、IPv6 或 CIDR 網段，多筆之間請以<strong>半形逗號（<code>,</code>）或空白</strong>分隔。安全原則為「最小範圍授權」：單一主機請優先使用 <code>/32</code>（IPv4）或 <code>/128</code>（IPv6），避免隨意放寬到整個區網 <code>/24</code>。
        </p>
        <div class="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
          <div class="p-3 rounded-lg bg-emerald-50/80 dark:bg-emerald-950/30 border border-emerald-200 dark:border-emerald-900/60 space-y-1">
            <p class="font-semibold text-emerald-800 dark:text-emerald-300">✅ 正確填寫範例</p>
            <ul class="space-y-1 font-mono text-emerald-900 dark:text-emerald-200">
              <li>192.168.0.61/32</li>
              <li>172.17.0.0/16, 10.0.0.2/32</li>
              <li>172.18.0.0/16 192.168.1.10</li>
            </ul>
          </div>
          <div class="p-3 rounded-lg bg-rose-50/80 dark:bg-rose-950/30 border border-rose-200 dark:border-rose-900/60 space-y-1">
            <p class="font-semibold text-rose-800 dark:text-rose-300">❌ 常見錯誤寫法</p>
            <ul class="space-y-1 text-rose-900 dark:text-rose-200">
              <li><code class="font-mono">127.0.0.1/::1</code>（不可用斜線合併兩組 IP；本機請勾選上方迴路選項）</li>
              <li><code class="font-mono">http://192.168.0.61:8080</code>（不可包含協定與埠號）</li>
              <li><code class="font-mono">0.0.0.0/0</code>（極度危險！等於允許全世界偽造真實 IP）</li>
            </ul>
          </div>
        </div>
      </div>
    </section>

    <!-- 區塊 2：Cloudflare Turnstile 人機驗證 -->
    <section
      id="turnstile"
      class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-5 scroll-mt-6"
    >
      <div class="space-y-1">
        <h2 class="text-lg font-bold flex items-center gap-2">
          <Bot class="size-5 text-blue-600 dark:text-blue-400" />
          <span>2. Cloudflare Turnstile 人機驗證</span>
        </h2>
        <p class="text-sm text-slate-500">
          Turnstile 是 Cloudflare 提供的免費、免點選圖片的智慧人機驗證服務，可有效攔截自動化腳本惡意註冊、濫發重設密碼信件或暴力猜測分享密碼。
        </p>
      </div>

      <!-- 金鑰取得步驟 -->
      <div class="p-4 rounded-xl bg-blue-50/70 dark:bg-blue-950/30 border border-blue-200 dark:border-blue-900/60 space-y-2 text-xs text-slate-700 dark:text-slate-200">
        <p class="font-semibold text-sm text-blue-900 dark:text-blue-200">如何取得 Site Key 與 Secret Key？</p>
        <ol class="list-decimal list-inside space-y-1 leading-relaxed">
          <li>登入 <strong>Cloudflare Dashboard</strong>，左側選單進入 <strong>Turnstile</strong> → 點擊 <strong>Add widget</strong>。</li>
          <li><strong>Hostname Management</strong>：加入你的 MyCloud 對外網域（例如 <code>cloud.himserver.com</code>）。</li>
          <li><strong>Widget Mode</strong>：建議選擇 <strong>Managed（託管模式）</strong>，大多數正常用戶可無感通過。</li>
          <li>建立完成後，將頁面顯示的 <strong>Site Key</strong> 與 <strong>Secret Key</strong> 複製貼回 MyCloud 設定頁即可。</li>
        </ol>
      </div>

      <!-- 開關與金鑰欄位 -->
      <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-1.5">
          <h3 class="text-sm font-semibold">☑ 啟用 Turnstile</h3>
          <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
            Turnstile 總開關。勾選後必須同時填妥 <strong>Site Key</strong> 與 <strong>Secret Key</strong>，否則診斷會回報異常且公開頁面將保守阻擋提交。
          </p>
        </div>

        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-1.5">
          <h3 class="text-sm font-semibold">✎ Site Key（公開金鑰）</h3>
          <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
            格式通常為 <code class="font-mono">0x4AAAAAAA...</code>，由前端瀏覽器載入驗證小工具使用，屬於公開識別碼。
          </p>
        </div>

        <div class="p-4 rounded-xl border border-slate-200 dark:border-slate-800 space-y-1.5">
          <h3 class="text-sm font-semibold">🔒 Secret Key（機密金鑰）</h3>
          <p class="text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
            僅供 MyCloud 後端向 Cloudflare 驗證 Token 真偽，切勿外洩。<strong>已儲存後再次編輯其他選項時，此欄留空即可保持原金鑰不變。</strong>
          </p>
        </div>
      </div>

      <!-- 保護範圍勾選建議 -->
      <div class="space-y-2">
        <h3 class="text-sm font-semibold">各保護頁面的勾選建議</h3>
        <div class="overflow-x-auto">
          <table class="w-full text-left text-xs border-collapse">
            <thead>
              <tr class="border-b border-slate-200 dark:border-slate-800 text-slate-500">
                <th class="py-2.5 pr-4 font-semibold">勾選項目</th>
                <th class="py-2.5 pr-4 font-semibold">套用頁面</th>
                <th class="py-2.5 pr-4 font-semibold">建議狀態</th>
                <th class="py-2.5 font-semibold">用途說明</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100 dark:divide-slate-800/80 text-slate-700 dark:text-slate-300">
              <tr>
                <td class="py-2.5 pr-4 font-medium">保護自助註冊</td>
                <td class="py-2.5 pr-4 font-mono">/register</td>
                <td class="py-2.5 pr-4"><span class="px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300 font-semibold">強烈建議勾選</span></td>
                <td class="py-2.5">開放公開註冊時必開，防止機器人大量建立垃圾帳號佔用空間。</td>
              </tr>
              <tr>
                <td class="py-2.5 pr-4 font-medium">保護忘記密碼</td>
                <td class="py-2.5 pr-4 font-mono">/forgot-password</td>
                <td class="py-2.5 pr-4"><span class="px-2 py-0.5 rounded-full bg-emerald-100 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300 font-semibold">強烈建議勾選</span></td>
                <td class="py-2.5">開放郵件重設密碼時必開，防止機器人狂發重設信耗盡 SMTP 發信額度。</td>
              </tr>
              <tr>
                <td class="py-2.5 pr-4 font-medium">保護公開分享密碼頁</td>
                <td class="py-2.5 pr-4 font-mono">/s/:token</td>
                <td class="py-2.5 pr-4"><span class="px-2 py-0.5 rounded-full bg-blue-100 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300 font-semibold">建議勾選</span></td>
                <td class="py-2.5">保護有設定提取密碼的公開分享連結，防止腳本暴力破解密碼。</td>
              </tr>
              <tr>
                <td class="py-2.5 pr-4 font-medium">保護帳密登入（進階）</td>
                <td class="py-2.5 pr-4 font-mono">/login</td>
                <td class="py-2.5 pr-4"><span class="px-2 py-0.5 rounded-full bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300 font-semibold">選用（預設關閉）</span></td>
                <td class="py-2.5">一般情況靠真實 IP 限流與 2FA 已足夠；僅在遭受大規模撞庫攻擊時建議開啟。</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- 區塊 3：預覽測試與一鍵修復流程 -->
    <section
      id="dry-run-workflow"
      class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4 scroll-mt-6"
    >
      <h2 class="text-lg font-bold flex items-center gap-2">
        <Wrench class="size-5 text-blue-600 dark:text-blue-400" />
        <span>3. 草稿預覽測試（Dry-Run）與一鍵修復流程</span>
      </h2>
      <ol class="list-decimal list-inside space-y-2 text-xs text-slate-600 dark:text-slate-300 leading-relaxed">
        <li>
          <strong>未儲存也能先測</strong>：當你修改了任一欄位但尚未點擊儲存時，診斷按鈕會自動變成<strong>「預覽診斷（未儲存草稿）」</strong>。點擊後系統會在記憶體中模擬新設定進行檢測，不會影響線上使用者。
        </li>
        <li>
          <strong>異常卡片一鍵修復</strong>：若診斷發現來源代理 IP 未受信任（例如 <code>192.168.0.61</code>），該異常卡片下方會直接出現<strong>一鍵修復按鈕</strong>，點擊即可自動填入正確 CIDR（如 <code>192.168.0.61/32</code>）並立刻重新預覽驗證。
        </li>
        <li>
          <strong>確認全綠再套用</strong>：預覽報告頂部會顯示琥珀色提示橫幅，確認「真實用戶端 IP 解析」已顯示為你的真實外網 IP 且狀態轉為「通過」後，點擊橫幅上的<strong>「立即儲存並套用」</strong>即可正式生效並自動複測。
        </li>
      </ol>
    </section>

    <!-- 區塊 4：FAQ -->
    <section
      id="faq"
      class="p-6 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-3 scroll-mt-6"
    >
      <h2 class="text-lg font-bold">4. 常見錯誤與排錯（FAQ）</h2>
      <div class="space-y-3 text-xs text-slate-600 dark:text-slate-300">
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-950/50 border border-slate-200 dark:border-slate-800 space-y-1">
          <p class="font-semibold text-slate-900 dark:text-slate-100">
            Q：為什麼我按了測試，改完設定卻好像沒生效？
          </p>
          <p>
            A：若報告上方顯示「預覽模式」琥珀色橫幅，代表設定目前僅在預覽測試階段、尚未寫入正式環境。請記得點擊橫幅上的「立即儲存並套用」或頁面右上角的「儲存此功能設定」。
          </p>
        </div>
        <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-950/50 border border-slate-200 dark:border-slate-800 space-y-1">
          <p class="font-semibold text-slate-900 dark:text-slate-100">
            Q：cloudflared 與 MyCloud 明明在同一台機器，為何來源連線卻是 192.168.x.x？
          </p>
          <p>
            A：通常是因為 Cloudflare Zero Trust 後台把 Tunnel 的 Public Hostname Service 填成了 <code>http://192.168.x.x:埠號</code>。建議改為 <code>http://127.0.0.1:埠號</code> 並勾選「信任本機 cloudflared 迴路」，或在額外受信任代理中加入該區網 IP（加上 <code>/32</code>）。
          </p>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ArrowLeft, Bot, Network, ShieldCheck, Wrench } from 'lucide-vue-next'
</script>
