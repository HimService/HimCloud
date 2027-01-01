/**
 * 系統更新平滑重啟後的自動重連探測工具。
 * 集中管理健康檢查端點、輪詢間隔與狀態顯示文案，避免硬編碼路徑造成永遠等不到重連。
 */

export const HEALTH_CHECK_PATH = '/health'
export const RECONNECT_INITIAL_DELAY_MS = 2000
export const RECONNECT_POLL_INTERVAL_MS = 1500
export const RECONNECT_RELOAD_DELAY_MS = 1200

export type ReconnectPhase = 'idle' | 'waiting' | 'reconnected'

/**
 * 產生附帶防快取時間戳的健康檢查 URL，避免 CDN 或瀏覽器快取舊回應。
 */
export function buildHealthCheckUrl(nowMs: number = Date.now()): string {
  return `${HEALTH_CHECK_PATH}?_t=${nowMs}`
}

/**
 * 判斷健康檢查回應是否代表新行程已就緒。
 */
export function isHealthPayloadReady(payload: unknown): boolean {
  if (!payload || typeof payload !== 'object') return false
  const record = payload as Record<string, unknown>
  return record.status === 'ok'
}

/**
 * 依據重連階段與探測次數產出清楚的使用者狀態說明。
 */
export function formatReconnectStatusText(
  phase: ReconnectPhase,
  attempts: number,
  fallbackStageMessage: string,
): string {
  if (phase === 'reconnected') {
    return '已重新連線！服務已恢復，正在重新載入頁面套用最新版本...'
  }
  if (phase === 'waiting') {
    return attempts > 0
      ? `服務正在重啟，等待自動重新連線（第 ${attempts} 次探測）...`
      : '服務正在重啟，等待自動重新連線...'
  }
  return fallbackStageMessage
}

/**
 * 判斷是否應顯示「即時更新進度與步驟日誌」面板。
 * - 刷新或初次進入頁面（hasLocalAction = false）時：僅在服務正處於執行中、重啟中或重連階段才顯示，
 *   避免後端殘留的歷史日誌在刷新頁面後仍佔據畫面。
 * - 使用者於當前頁面主動觸發檢查／實裝／回滾／Webhook（hasLocalAction = true）後：顯示該次操作進度與日誌。
 */
export function shouldShowUpdateProgressPanel(params: {
  state: string
  isBusy: boolean
  reconnectPhase: ReconnectPhase
  hasLocalAction: boolean
  logsCount: number
}): boolean {
  if (params.isBusy || params.state === 'restarting' || params.reconnectPhase !== 'idle') {
    return true
  }
  if (!params.hasLocalAction) {
    return false
  }
  return params.state === 'error' || params.state === 'webhook_triggered' || params.logsCount > 0
}

