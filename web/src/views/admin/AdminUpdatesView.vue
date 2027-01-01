<template>
  <div class="max-w-5xl mx-auto space-y-6">
    <!-- 頂部標題與快速檢查按鈕 -->
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold text-slate-900 dark:text-white">系統更新中心</h1>
        <p class="text-sm text-slate-500 dark:text-slate-400 mt-1">
          預設自動追蹤主線最新建置（開發者 push 至 main 即自動產出更新包，免手動發 Release），支援一鍵實裝、版本回滾與外部 Webhook
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="px-4 py-2 text-sm font-medium rounded-xl bg-blue-600 hover:bg-blue-700 text-white disabled:opacity-50 inline-flex items-center gap-2 transition-colors"
          :disabled="checking || isBusy"
          @click="checkUpdates"
        >
          <RefreshCw class="size-4" :class="{ 'animate-spin': checking }" />
          {{ checking ? '檢查中...' : '立即檢查更新' }}
        </button>
      </div>
    </div>

    <!-- 錯誤與成功提示 -->
    <div
      v-if="errorMessage"
      class="p-4 rounded-xl bg-rose-50 dark:bg-rose-950/50 border border-rose-200 dark:border-rose-800 text-sm text-rose-700 dark:text-rose-200"
    >
      {{ errorMessage }}
    </div>
    <div
      v-if="successMessage"
      class="p-4 rounded-xl bg-emerald-50 dark:bg-emerald-950/50 border border-emerald-200 dark:border-emerald-800 text-sm text-emerald-700 dark:text-emerald-200"
    >
      {{ successMessage }}
    </div>

    <!-- 版本與環境狀態摘要 -->
    <div v-if="status" class="grid grid-cols-1 md:grid-cols-3 gap-4">
      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5">
        <div class="text-xs text-slate-500 dark:text-slate-400">目前執行版本</div>
        <div class="flex items-center gap-2 flex-wrap">
          <span class="text-xl font-bold text-slate-900 dark:text-white">v{{ normalizeVer(status.current_version) }}</span>
          <span
            v-if="status.current_commit && status.current_commit !== 'dev'"
            class="px-2 py-0.5 text-xs rounded-md bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-200 font-mono"
          >
            {{ status.current_commit }}
          </span>
          <span
            v-if="status.environment.overlay_active"
            class="px-2 py-0.5 text-xs rounded-full bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300 font-medium"
          >
            熱更新 {{ status.environment.active_release_tag }}
          </span>
          <span
            v-else
            class="px-2 py-0.5 text-xs rounded-full bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300"
          >
            映像原始版
          </span>
        </div>
        <div class="text-xs text-slate-400">目標套件：{{ status.environment.expected_asset }}</div>
      </div>

      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5">
        <div class="text-xs text-slate-500 dark:text-slate-400">部署環境與更新能力</div>
        <div class="flex items-center gap-2 flex-wrap">
          <span class="text-base font-semibold text-slate-900 dark:text-white">{{ deploymentModeLabel }}</span>
          <span class="text-xs text-slate-500">({{ status.environment.os }}/{{ status.environment.arch }})</span>
        </div>
        <div class="text-xs" :class="status.environment.overlay_supported ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'">
          {{ status.environment.overlay_supported ? '支援後台一鍵熱更新與防變磚回滾' : '更新目錄唯讀，建議改用下方 Webhook 模式' }}
        </div>
      </div>

      <div class="p-4 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-1.5">
        <div class="text-xs text-slate-500 dark:text-slate-400">最新可用版本</div>
        <div class="flex items-center gap-2 flex-wrap">
          <template v-if="status.latest_release">
            <span class="text-xl font-bold" :class="status.has_update ? 'text-blue-600 dark:text-blue-400' : 'text-emerald-600 dark:text-emerald-400'">
              {{ status.latest_release.install_key || status.latest_release.tag_name }}
            </span>
            <span
              v-if="status.has_update"
              class="px-2 py-0.5 text-xs rounded-full bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300 font-semibold"
            >
              可升級
            </span>
            <span
              v-else
              class="px-2 py-0.5 text-xs rounded-full bg-emerald-100 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300 font-medium"
            >
              已是最新
            </span>
          </template>
          <span v-else class="text-sm text-slate-500">尚未檢查</span>
        </div>
        <div class="text-xs text-slate-400">
          {{ status.last_checked_at ? `上次檢查：${formatTime(status.last_checked_at)}` : '點擊右上角按鈕檢查最新版本' }}
        </div>
      </div>
    </div>

    <!-- 即時更新進度與步驟日誌 -->
    <div
      v-if="showProgressPanel && status"
      class="p-5 rounded-2xl bg-white dark:bg-slate-900 border shadow-sm space-y-3"
      :class="
        status.state === 'error'
          ? 'border-rose-300 dark:border-rose-800'
          : reconnectPhase === 'reconnected'
            ? 'border-emerald-300 dark:border-emerald-800'
            : 'border-blue-200 dark:border-blue-900/60'
      "
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-sm font-semibold text-slate-900 dark:text-white">
          <CheckCircle2 v-if="reconnectPhase === 'reconnected'" class="size-4 text-emerald-600 dark:text-emerald-400 shrink-0" />
          <Loader2 v-else-if="isBusy || reconnectPhase === 'waiting'" class="size-4 animate-spin text-blue-600 shrink-0" />
          <span>{{ progressHeadingText }}</span>
        </div>
        <div class="flex items-center gap-2">
          <button
            v-if="reconnectPhase === 'reconnected'"
            type="button"
            class="px-3 py-1 text-xs font-semibold rounded-lg bg-emerald-600 hover:bg-emerald-700 text-white transition-colors"
            @click="reloadPageNow"
          >
            立即重新載入
          </button>
          <button
            v-else-if="reconnectPhase === 'waiting' && reconnectAttempts >= 3"
            type="button"
            class="px-3 py-1 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 transition-colors"
            @click="reloadPageNow"
          >
            手動重新整理
          </button>
          <span
            class="text-xs font-semibold tabular-nums"
            :class="reconnectPhase === 'reconnected' ? 'text-emerald-600 dark:text-emerald-400' : 'text-blue-600 dark:text-blue-400'"
          >
            {{ status.progress_percent }}%
          </span>
        </div>
      </div>
      <div class="w-full h-2 rounded-full bg-slate-100 dark:bg-slate-800 overflow-hidden">
        <div
          class="h-full rounded-full transition-all duration-300"
          :class="status.state === 'error' ? 'bg-rose-500' : status.state === 'restarting' || status.state === 'webhook_triggered' ? 'bg-emerald-500' : 'bg-blue-600'"
          :style="{ width: `${Math.max(isBusy ? 5 : 0, status.progress_percent)}%` }"
        />
      </div>
      <div v-if="status.logs.length > 0" class="rounded-xl bg-slate-950 text-slate-200 p-3 font-mono text-xs max-h-40 overflow-y-auto space-y-1">
        <div v-for="(entry, idx) in status.logs" :key="idx" class="flex gap-2">
          <span class="text-slate-500 shrink-0">{{ formatClock(entry.timestamp) }}</span>
          <span :class="entry.level === 'error' ? 'text-rose-400' : entry.level === 'warn' ? 'text-amber-300' : 'text-slate-200'">
            {{ entry.message }}
          </span>
        </div>
      </div>
    </div>

    <!-- 模式一：GitHub Release 一鍵下載實裝 -->
    <section v-if="status" class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="text-lg font-semibold text-slate-900 dark:text-white flex items-center gap-2">
            <Download class="size-5 text-blue-600" />
            模式一：一鍵下載 GitHub Release 並實裝
          </h2>
          <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
            自動下載符合 {{ status.environment.os }}/{{ status.environment.arch }} 的官方發布包，安全解壓至持久化目錄並無縫重啟（不斷開 Cloudflare Tunnel）
          </p>
        </div>
      </div>

      <div v-if="status.latest_release" class="p-4 rounded-xl bg-slate-50 dark:bg-slate-800/60 border border-slate-200 dark:border-slate-700/70 space-y-3">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="space-y-1">
            <div class="flex items-center gap-2 flex-wrap">
              <span class="text-base font-bold text-slate-900 dark:text-white">{{ status.latest_release.name }}</span>
              <span class="px-2 py-0.5 text-xs rounded-md bg-slate-200 dark:bg-slate-700 font-mono">{{ status.latest_release.tag_name }}</span>
              <span v-if="status.latest_release.prerelease" class="px-2 py-0.5 text-xs rounded-md bg-amber-100 text-amber-800 dark:bg-amber-950 dark:text-amber-300">預發行</span>
            </div>
            <div class="text-xs text-slate-500 dark:text-slate-400">
              發布時間：{{ formatTime(status.latest_release.published_at) }}
              <template v-if="status.latest_release.compatible">
                · 套件：{{ status.latest_release.asset_name }}（{{ formatBytes(status.latest_release.asset_size) }}）
              </template>
              <span v-else class="text-rose-500 font-medium">
                · 此版本尚未包含 {{ status.environment.expected_asset }}
              </span>
            </div>
          </div>

          <div class="flex items-center gap-2">
            <a
              v-if="status.latest_release.html_url"
              :href="status.latest_release.html_url"
              target="_blank"
              rel="noopener noreferrer"
              class="px-3 py-2 text-xs rounded-xl border border-slate-300 dark:border-slate-600 hover:bg-slate-100 dark:hover:bg-slate-700"
            >
              查看 Release
            </a>
            <button
              type="button"
              class="px-4 py-2 text-xs font-semibold rounded-xl bg-emerald-600 hover:bg-emerald-700 text-white disabled:opacity-50 transition-colors"
              :disabled="isBusy || !status.environment.overlay_supported || !status.latest_release.compatible"
              @click="applyRelease(status.latest_release.install_key || status.latest_release.tag_name)"
            >
              {{ status.latest_release.is_current ? '重新安裝此版本' : `一鍵實裝 ${status.latest_release.install_key || status.latest_release.tag_name}` }}
            </button>
          </div>
        </div>

        <pre
          v-if="status.latest_release.body"
          class="text-xs whitespace-pre-wrap text-slate-600 dark:text-slate-300 bg-white dark:bg-slate-900/70 rounded-xl p-3 border border-slate-200 dark:border-slate-700 max-h-44 overflow-y-auto"
        >{{ status.latest_release.body }}</pre>
      </div>

      <div v-else class="p-4 rounded-xl bg-slate-50 dark:bg-slate-800/40 text-sm text-slate-500 dark:text-slate-400">
        尚未讀取到 GitHub Releases。請點擊右上角「立即檢查更新」，並確認 GitHub 儲存庫已建立 `v*` Tag 發布版本。
      </div>

      <!-- 歷史 Release 清單（可選指定版本安裝） -->
      <details v-if="status.releases.length > 1" class="text-sm">
        <summary class="cursor-pointer text-xs font-medium text-blue-600 dark:text-blue-400 select-none">
          展開其他可安裝的歷史 Release（共 {{ status.releases.length - 1 }} 個）
        </summary>
        <div class="mt-3 divide-y divide-slate-200 dark:divide-slate-800 border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden">
          <div
            v-for="rel in status.releases.slice(1)"
            :key="rel.tag_name"
            class="p-3 flex flex-wrap items-center justify-between gap-2 bg-white dark:bg-slate-900 text-xs"
          >
            <div>
              <span class="font-semibold text-slate-800 dark:text-slate-100">{{ rel.tag_name }}</span>
              <span class="ml-2 text-slate-500">{{ formatTime(rel.published_at) }}</span>
              <span v-if="!rel.compatible" class="ml-2 text-rose-500">無對應架構套件</span>
            </div>
            <button
              type="button"
              class="px-3 py-1.5 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
              :disabled="isBusy || !status.environment.overlay_supported || !rel.compatible"
              @click="applyRelease(rel.tag_name)"
            >
              安裝此版本
            </button>
          </div>
        </div>
      </details>

      <!-- 本機已安裝版本與一鍵回滾 -->
      <div class="pt-3 border-t border-slate-200 dark:border-slate-800 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="text-sm font-semibold text-slate-800 dark:text-slate-100 flex items-center gap-2">
            <RotateCcw class="size-4 text-amber-600" />
            已安裝本機版本與一鍵回滾
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <button
              v-if="status.environment.previous_release_tag"
              type="button"
              class="px-3 py-1.5 text-xs font-medium rounded-lg bg-amber-600 hover:bg-amber-700 text-white disabled:opacity-50"
              :disabled="isBusy"
              @click="rollback(status.environment.previous_release_tag, false)"
            >
              一鍵回滾上一版 ({{ status.environment.previous_release_tag }})
            </button>
            <button
              v-if="status.environment.overlay_active"
              type="button"
              class="px-3 py-1.5 text-xs font-medium rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
              :disabled="isBusy"
              @click="rollback('', true)"
            >
              還原為映像檔原始版本
            </button>
          </div>
        </div>

        <div v-if="status.installed_releases.length > 0" class="divide-y divide-slate-200 dark:divide-slate-800 border border-slate-200 dark:border-slate-800 rounded-xl overflow-hidden">
          <div
            v-for="item in status.installed_releases"
            :key="item.tag_name"
            class="p-3 flex flex-wrap items-center justify-between gap-2 text-xs"
          >
            <div class="flex items-center gap-2 flex-wrap">
              <span class="font-mono font-semibold text-slate-900 dark:text-white">{{ item.tag_name }}</span>
              <span v-if="item.is_current" class="px-2 py-0.5 rounded-full bg-blue-100 text-blue-700 dark:bg-blue-950 dark:text-blue-300">使用中</span>
              <span v-if="item.is_previous" class="px-2 py-0.5 rounded-full bg-amber-100 text-amber-700 dark:bg-amber-950 dark:text-amber-300">上一版</span>
              <span class="text-slate-400">安裝於 {{ formatTime(item.installed_at) }}</span>
            </div>
            <button
              v-if="!item.is_current"
              type="button"
              class="px-3 py-1 rounded-lg border border-slate-300 dark:border-slate-700 hover:bg-slate-100 dark:hover:bg-slate-800 disabled:opacity-50"
              :disabled="isBusy"
              @click="rollback(item.tag_name, false)"
            >
              切換至此版
            </button>
          </div>
        </div>
        <p v-else class="text-xs text-slate-400">
          目前尚無透過後台下載的本機更新版本（正執行容器映像內建版本）。
        </p>
      </div>
    </section>

    <!-- 模式二：外部 Webhook 更新 & 更新來源設定 -->
    <section v-if="status" class="grid grid-cols-1 lg:grid-cols-2 gap-6">
      <!-- GitHub 來源設定 -->
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
        <h2 class="text-base font-semibold text-slate-900 dark:text-white">更新通道與來源設定</h2>

        <label class="block space-y-1 text-xs">
          <span class="font-medium text-slate-700 dark:text-slate-300">更新通道</span>
          <select
            v-model="form.channel"
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
          >
            <option value="main">主線自動建置（推薦：push 到 main 自動更新，免手動發 Release）</option>
            <option value="release">正式 Release 版本（僅追蹤手動建立的 v* Tag）</option>
          </select>
        </label>

        <label class="block space-y-1 text-xs">
          <span class="font-medium text-slate-700 dark:text-slate-300">GitHub 儲存庫（owner/repo）</span>
          <input
            v-model="form.repo"
            type="text"
            placeholder="HimService/HimCloud"
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
          />
        </label>

        <label class="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
          <input v-model="form.allow_prerelease" type="checkbox" class="rounded" />
          <span>包含預發行版本（Pre-release / RC）</span>
        </label>

        <div class="space-y-1 text-xs">
          <div class="flex items-center justify-between">
            <span class="font-medium text-slate-700 dark:text-slate-300">GitHub Token（選填，用於私有庫或提高 API 限額）</span>
            <button
              v-if="status.settings.has_github_token"
              type="button"
              class="text-rose-500 hover:underline"
              @click="clearGitHubToken = !clearGitHubToken"
            >
              {{ clearGitHubToken ? '取消清除' : '清除已存 Token' }}
            </button>
          </div>
          <input
            v-model="form.github_token"
            type="password"
            autocomplete="off"
            :placeholder="status.settings.has_github_token ? '已設定（留空代表沿用既有 Token）' : 'ghp_...（可留空）'"
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
          />
        </div>
      </div>

      <!-- 模式二：外部 Webhook 設定與觸發 -->
      <div class="p-5 rounded-2xl bg-white dark:bg-slate-900 border border-slate-200 dark:border-slate-800 space-y-4">
        <div class="flex items-center justify-between gap-2">
          <h2 class="text-base font-semibold text-slate-900 dark:text-white flex items-center gap-2">
            <Webhook class="size-4 text-blue-600" />
            模式二：外部 Webhook 更新（Watchtower / Portainer）
          </h2>
        </div>

        <label class="block space-y-1 text-xs">
          <span class="font-medium text-slate-700 dark:text-slate-300">Webhook 網址</span>
          <input
            v-model="form.webhook_url"
            type="url"
            placeholder="https://portainer.example.com/api/webhooks/..."
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
          />
        </label>

        <div class="grid grid-cols-3 gap-2 text-xs">
          <label class="space-y-1">
            <span class="font-medium text-slate-700 dark:text-slate-300">HTTP 方法</span>
            <select
              v-model="form.webhook_method"
              class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
            >
              <option value="POST">POST</option>
              <option value="GET">GET</option>
            </select>
          </label>
          <label class="col-span-2 space-y-1">
            <span class="font-medium text-slate-700 dark:text-slate-300">驗證標頭名稱（選填）</span>
            <input
              v-model="form.webhook_auth_header"
              type="text"
              placeholder="Authorization"
              class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
            />
          </label>
        </div>

        <div class="space-y-1 text-xs">
          <div class="flex items-center justify-between">
            <span class="font-medium text-slate-700 dark:text-slate-300">驗證標頭值（選填）</span>
            <button
              v-if="status.settings.has_webhook_auth_value"
              type="button"
              class="text-rose-500 hover:underline"
              @click="clearWebhookAuth = !clearWebhookAuth"
            >
              {{ clearWebhookAuth ? '取消清除' : '清除已存憑證' }}
            </button>
          </div>
          <input
            v-model="form.webhook_auth_value"
            type="password"
            autocomplete="off"
            :placeholder="status.settings.has_webhook_auth_value ? '已設定（留空代表沿用既有憑證）' : 'Bearer your-watchtower-token'"
            class="w-full px-3 py-2 rounded-xl border border-slate-300 dark:border-slate-700 bg-white dark:bg-slate-950 text-sm"
          />
        </div>

        <label class="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
          <input v-model="form.allow_private_webhook" type="checkbox" class="rounded" />
          <span>允許呼叫內網／本機位址（同主機 Watchtower 或內網 Portainer 請勾選）</span>
        </label>

        <div class="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            class="px-4 py-2 text-xs font-semibold rounded-xl bg-slate-900 dark:bg-blue-600 hover:opacity-90 text-white disabled:opacity-50"
            :disabled="saving"
            @click="saveSettings"
          >
            {{ saving ? '儲存中...' : '儲存更新設定' }}
          </button>
          <button
            type="button"
            class="px-4 py-2 text-xs font-semibold rounded-xl border border-blue-600 text-blue-600 dark:text-blue-400 hover:bg-blue-50 dark:hover:bg-blue-950/40 disabled:opacity-50"
            :disabled="triggeringWebhook || !status.settings.webhook_url"
            @click="triggerWebhook"
          >
            {{ triggeringWebhook ? '觸發中...' : '一鍵觸發 Webhook 更新' }}
          </button>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { CheckCircle2, Download, Loader2, RefreshCw, RotateCcw, Webhook } from 'lucide-vue-next'
import { apiRequest, formatBytes } from '@/api/client'
import { useConfirm } from '@/composables/useConfirm'
import {
  RECONNECT_INITIAL_DELAY_MS,
  RECONNECT_POLL_INTERVAL_MS,
  RECONNECT_RELOAD_DELAY_MS,
  buildHealthCheckUrl,
  formatReconnectStatusText,
  isHealthPayloadReady,
  shouldShowUpdateProgressPanel,
  type ReconnectPhase,
} from '@/utils/updateReconnect'

interface ReleaseInfo {
  tag_name: string
  install_key?: string
  commit_sha?: string
  name: string
  body: string
  html_url: string
  prerelease: boolean
  published_at: string
  asset_name: string
  asset_url: string
  asset_size: number
  compatible: boolean
  is_newer: boolean
  is_current: boolean
  is_installed: boolean
}

interface InstalledRelease {
  tag_name: string
  installed_at: string
  is_current: boolean
  is_previous: boolean
  binary_path: string
}

interface UpdateStatus {
  current_version: string
  current_commit?: string
  current_build_time?: string
  state: 'idle' | 'checking' | 'downloading' | 'extracting' | 'applying' | 'restarting' | 'webhook_triggered' | 'error'
  progress_percent: number
  stage_message: string
  target_tag: string
  last_error: string
  last_checked_at?: string
  has_update: boolean
  latest_release?: ReleaseInfo
  releases: ReleaseInfo[]
  installed_releases: InstalledRelease[]
  environment: {
    os: string
    arch: string
    expected_asset: string
    deployment_mode: string
    update_root: string
    overlay_supported: boolean
    overlay_active: boolean
    active_release_tag: string
    previous_release_tag: string
    can_self_restart: boolean
  }
  settings: {
    repo: string
    channel: 'main' | 'release'
    allow_prerelease: boolean
    has_github_token: boolean
    webhook_url: string
    webhook_method: 'POST' | 'GET'
    webhook_auth_header: string
    has_webhook_auth_value: boolean
    allow_private_webhook: boolean
  }
  logs: Array<{ timestamp: string; level: string; message: string }>
}

const { confirm } = useConfirm()
const status = ref<UpdateStatus | null>(null)
const checking = ref(false)
const saving = ref(false)
const triggeringWebhook = ref(false)
const reconnectPhase = ref<ReconnectPhase>('idle')
const reconnectAttempts = ref(0)
const hasLocalAction = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
const clearGitHubToken = ref(false)
const clearWebhookAuth = ref(false)

const form = reactive({
  repo: 'HimService/HimCloud',
  channel: 'main' as 'main' | 'release',
  allow_prerelease: true,
  github_token: '',
  webhook_url: '',
  webhook_method: 'POST' as 'POST' | 'GET',
  webhook_auth_header: '',
  webhook_auth_value: '',
  allow_private_webhook: false,
})

let pollTimer: ReturnType<typeof setInterval> | null = null
let reconnectDelayTimer: ReturnType<typeof setTimeout> | null = null
let reconnectTimer: ReturnType<typeof setInterval> | null = null
let reloadTimer: ReturnType<typeof setTimeout> | null = null

const isBusy = computed(() => {
  const st = status.value?.state
  return st === 'checking' || st === 'downloading' || st === 'extracting' || st === 'applying'
})

const progressHeadingText = computed(() =>
  formatReconnectStatusText(
    reconnectPhase.value,
    reconnectAttempts.value,
    status.value?.stage_message || '',
  ),
)

const showProgressPanel = computed(() => {
  if (!status.value) return false
  return shouldShowUpdateProgressPanel({
    state: status.value.state,
    isBusy: isBusy.value,
    reconnectPhase: reconnectPhase.value,
    hasLocalAction: hasLocalAction.value,
    logsCount: status.value.logs.length,
  })
})

const deploymentModeLabel = computed(() => {
  const mode = status.value?.environment.deployment_mode
  if (mode === 'pterodactyl') return 'Pterodactyl 翼龍容器'
  if (mode === 'docker') return 'Docker 容器'
  return '實體機 / 主機部署'
})

function normalizeVer(v: string): string {
  return (v || '').replace(/^[vV]/, '')
}

function formatTime(iso: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-TW', { hour12: false })
}

function formatClock(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleTimeString('zh-TW', { hour12: false })
}

function syncFormFromStatus(snap: UpdateStatus) {
  form.repo = snap.settings.repo || 'HimService/HimCloud'
  form.channel = snap.settings.channel === 'release' ? 'release' : 'main'
  form.allow_prerelease = Boolean(snap.settings.allow_prerelease)
  form.webhook_url = snap.settings.webhook_url || ''
  form.webhook_method = snap.settings.webhook_method === 'GET' ? 'GET' : 'POST'
  form.webhook_auth_header = snap.settings.webhook_auth_header || ''
  form.allow_private_webhook = Boolean(snap.settings.allow_private_webhook)
  form.github_token = ''
  form.webhook_auth_value = ''
  clearGitHubToken.value = false
  clearWebhookAuth.value = false
}

async function fetchStatus(syncForm = false) {
  try {
    const res = await apiRequest<UpdateStatus>('/api/v1/admin/updates/status')
    status.value = res
    if (syncForm) syncFormFromStatus(res)
    if (res.state === 'restarting') {
      stopPolling()
      startReconnectWatch()
    } else if (!isBusy.value) {
      stopPolling()
    }
  } catch (err) {
    if (isBusy.value || status.value?.state === 'restarting') {
      // 服務重啟瞬間短暫斷線屬正常現象，轉交自動重連監聽
      stopPolling()
      startReconnectWatch()
      return
    }
    errorMessage.value = err instanceof Error ? err.message : '無法讀取系統更新狀態'
  }
}

function startPolling() {
  if (pollTimer !== null) return
  pollTimer = setInterval(() => {
    void fetchStatus(false)
  }, 1200)
}

function stopPolling() {
  if (pollTimer !== null) {
    clearInterval(pollTimer)
    pollTimer = null
  }
}

function clearReconnectTimers() {
  if (reconnectDelayTimer !== null) {
    clearTimeout(reconnectDelayTimer)
    reconnectDelayTimer = null
  }
  if (reconnectTimer !== null) {
    clearInterval(reconnectTimer)
    reconnectTimer = null
  }
  if (reloadTimer !== null) {
    clearTimeout(reloadTimer)
    reloadTimer = null
  }
}

function reloadPageNow() {
  clearReconnectTimers()
  window.location.reload()
}

async function probeServiceHealth() {
  if (reconnectPhase.value !== 'waiting') return
  reconnectAttempts.value += 1
  try {
    const res = await fetch(buildHealthCheckUrl(), { cache: 'no-store' })
    if (!res.ok) return
    const payload = await res.json().catch(() => null)
    if (!isHealthPayloadReady(payload)) return

    // 確認服務已恢復：先於畫面顯示「已重新連線」與日誌，再短暫延遲自動重載套用新前端
    clearReconnectTimers()
    reconnectPhase.value = 'reconnected'
    successMessage.value = '服務已重新連線！正在重新載入頁面以套用最新版本...'
    if (status.value) {
      status.value = {
        ...status.value,
        logs: [
          ...status.value.logs,
          {
            timestamp: new Date().toISOString(),
            level: 'info',
            message: '服務已重新連線，正在自動重新載入頁面套用最新版本...',
          },
        ],
      }
    }
    reloadTimer = setTimeout(() => {
      window.location.reload()
    }, RECONNECT_RELOAD_DELAY_MS)
  } catch {
    // 尚在重啟中，繼續等待下一次探測
  }
}

function startReconnectWatch() {
  if (reconnectPhase.value !== 'idle') return
  reconnectPhase.value = 'waiting'
  reconnectAttempts.value = 0
  // 等待舊行程完成關閉，再定時探測 /health，恢復後明確顯示「已重新連線」並自動重新載入
  reconnectDelayTimer = setTimeout(() => {
    reconnectDelayTimer = null
    void probeServiceHealth()
    reconnectTimer = setInterval(() => {
      void probeServiceHealth()
    }, RECONNECT_POLL_INTERVAL_MS)
  }, RECONNECT_INITIAL_DELAY_MS)
}

async function checkUpdates() {
  errorMessage.value = ''
  successMessage.value = ''
  hasLocalAction.value = true
  checking.value = true
  try {
    const res = await apiRequest<UpdateStatus>('/api/v1/admin/updates/check', { method: 'POST' })
    status.value = res
    successMessage.value = res.has_update
      ? `偵測到新版本 ${res.latest_release?.tag_name || ''}！`
      : '版本檢查完成。'
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '檢查更新失敗'
    await fetchStatus(false)
  } finally {
    checking.value = false
  }
}

async function saveSettings() {
  errorMessage.value = ''
  successMessage.value = ''
  saving.value = true
  try {
    const res = await apiRequest<{ message: string }>('/api/v1/admin/updates/settings', {
      method: 'PUT',
      body: JSON.stringify({
        settings: {
          repo: form.repo.trim(),
          channel: form.channel,
          allow_prerelease: form.allow_prerelease,
          github_token: form.github_token.trim(),
          webhook_url: form.webhook_url.trim(),
          webhook_method: form.webhook_method,
          webhook_auth_header: form.webhook_auth_header.trim(),
          webhook_auth_value: form.webhook_auth_value.trim(),
          allow_private_webhook: form.allow_private_webhook,
        },
        clear_github_token: clearGitHubToken.value,
        clear_webhook_auth: clearWebhookAuth.value,
      }),
    })
    successMessage.value = res.message || '系統更新設定已儲存'
    await fetchStatus(true)
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '儲存更新設定失敗'
  } finally {
    saving.value = false
  }
}

async function applyRelease(tagName: string) {
  const ok = await confirm({
    title: `確認實裝系統更新 ${tagName}`,
    message: `系統將下載 ${tagName} 並替換執行檔與前端資源，完成後會自動平滑重啟服務（約需 3~10 秒，使用者資料不受影響）。確定要立即執行嗎？`,
    confirmText: '開始實裝更新',
    severity: 'warning',
  })
  if (!ok) return

  errorMessage.value = ''
  successMessage.value = ''
  hasLocalAction.value = true
  try {
    const res = await apiRequest<{ message: string; status: UpdateStatus }>('/api/v1/admin/updates/apply', {
      method: 'POST',
      body: JSON.stringify({ tag_name: tagName }),
    })
    status.value = res.status
    successMessage.value = res.message
    startPolling()
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '啟動更新失敗'
  }
}

async function rollback(tagName: string, restoreBaseImage: boolean) {
  const label = restoreBaseImage ? '容器映像檔原始版本' : `版本 ${tagName}`
  const ok = await confirm({
    title: `確認回滾至${label}`,
    message: `系統將切換執行指標至${label}並平滑重啟服務。確定要執行回滾嗎？`,
    confirmText: '確認回滾並重啟',
    severity: 'danger',
  })
  if (!ok) return

  errorMessage.value = ''
  successMessage.value = ''
  hasLocalAction.value = true
  try {
    const res = await apiRequest<{ message: string; status: UpdateStatus }>('/api/v1/admin/updates/rollback', {
      method: 'POST',
      body: JSON.stringify({
        tag_name: tagName,
        restore_base_image: restoreBaseImage,
      }),
    })
    status.value = res.status
    successMessage.value = res.message
    startReconnectWatch()
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '回滾失敗'
  }
}

async function triggerWebhook() {
  const ok = await confirm({
    title: '確認觸發外部更新 Webhook',
    message: '即將呼叫您設定的外部更新 Webhook（例如 Watchtower 或 Portainer）以重新拉取映像檔並重建容器。確定要繼續嗎？',
    confirmText: '觸發 Webhook',
    severity: 'warning',
  })
  if (!ok) return

  errorMessage.value = ''
  successMessage.value = ''
  hasLocalAction.value = true
  triggeringWebhook.value = true
  try {
    const res = await apiRequest<{ message: string; status: UpdateStatus }>('/api/v1/admin/updates/webhook', {
      method: 'POST',
    })
    status.value = res.status
    successMessage.value = res.message
  } catch (err) {
    errorMessage.value = err instanceof Error ? err.message : '觸發 Webhook 失敗'
    await fetchStatus(false)
  } finally {
    triggeringWebhook.value = false
  }
}

onMounted(async () => {
  await fetchStatus(true)
  if (isBusy.value) {
    startPolling()
  }
})

onUnmounted(() => {
  stopPolling()
  clearReconnectTimers()
})
</script>
