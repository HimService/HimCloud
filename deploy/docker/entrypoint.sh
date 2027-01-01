#!/usr/bin/env bash
set -euo pipefail

cd /home/container

# 自動建立標準容器目錄結構，確保更新映像或熱更新時不覆蓋使用者資料
mkdir -p config data storage/objects storage/uploads storage/previews storage/versions storage/trash logs backups tmp updates/releases updates/tmp

export DATA_DIR="${DATA_DIR:-/home/container/data}"
export DATABASE_PATH="${DATABASE_PATH:-/home/container/data/panel.db}"
export NODE_DB_PATH="${NODE_DB_PATH:-/home/container/data/node.db}"
export STORAGE_PATH="${STORAGE_PATH:-/home/container/storage}"
export UPDATE_ROOT="${UPDATE_ROOT:-/home/container/updates}"
export MYCLOUD_ENTRYPOINT_SUPERVISED=1

BASE_BIN="/usr/local/bin/mycloud"
BASE_WEB_DIST="/opt/mycloud/web/dist"
RESTART_EXIT_CODE=75
FAST_CRASH_WINDOW_SEC=10

CF_PID=""
APP_PID=""
STOPPING=0

cleanup() {
  STOPPING=1
  echo "[MyCloud] 收到停止訊號，正在安全關閉服務..."
  if [ -n "${APP_PID}" ]; then
    kill -TERM "${APP_PID}" 2>/dev/null || true
    wait "${APP_PID}" || true
  fi
  if [ -n "${CF_PID}" ]; then
    kill -TERM "${CF_PID}" 2>/dev/null || true
    wait "${CF_PID}" || true
  fi
  exit 0
}
trap cleanup SIGTERM SIGINT

if [ "${CLOUDFLARE_ENABLED:-false}" = "true" ] && [ -n "${CLOUDFLARE_TUNNEL_TOKEN:-}" ]; then
  echo "[MyCloud] 正在啟動 Cloudflare Tunnel (cloudflared)..."
  # 透過環境變數傳遞 Token，避免敏感憑證暴露於 /proc/<pid>/cmdline 與 ps 輸出
  TUNNEL_TOKEN="${CLOUDFLARE_TUNNEL_TOKEN}" cloudflared tunnel --no-autoupdate run &
  CF_PID=$!
fi

# 啟動主循環：支援後台一鍵更新後以結束碼 75 無縫重啟（不中斷 Cloudflare Tunnel 與 Pterodactyl 容器）
while true; do
  CURRENT_OVERLAY="${UPDATE_ROOT}/current"
  USING_OVERLAY=0
  BIN_PATH="${BASE_BIN}"
  export WEB_DIST_DIR="${BASE_WEB_DIST}"

  if [ -x "${CURRENT_OVERLAY}/mycloud" ] && [ -f "${CURRENT_OVERLAY}/web/dist/index.html" ]; then
    USING_OVERLAY=1
    BIN_PATH="${CURRENT_OVERLAY}/mycloud"
    export WEB_DIST_DIR="${CURRENT_OVERLAY}/web/dist"
    ACTIVE_TAG=""
    if [ -f "${UPDATE_ROOT}/current.txt" ]; then
      ACTIVE_TAG=$(tr -d '\r\n' < "${UPDATE_ROOT}/current.txt")
    fi
    echo "[MyCloud] 偵測到後台實裝更新版本（${ACTIVE_TAG:-overlay}），啟用熱更新執行檔與前端資源..."
  fi

  START_TS=$(date +%s)

  # 支援 Pterodactyl 傳入自訂 STARTUP 指令或直接依 APP_MODE 啟動（不將展開後的敏感變數印入日誌）
  if [ -n "${STARTUP:-}" ]; then
    MODIFIED_STARTUP=$(echo "${STARTUP}" | sed -e 's/{{/${/g' -e 's/}}/}/g')
    if [ "${USING_OVERLAY}" -eq 1 ]; then
      MODIFIED_STARTUP="${MODIFIED_STARTUP//\/usr\/local\/bin\/mycloud/${BIN_PATH}}"
    fi
    echo "[MyCloud] 執行自訂啟動指令..."
    eval "${MODIFIED_STARTUP}" &
    APP_PID=$!
  else
    MODE="${APP_MODE:-all-in-one}"
    echo "[MyCloud] 以模式 ${MODE} 啟動..."
    "${BIN_PATH}" "${MODE}" &
    APP_PID=$!
  fi

  set +e
  wait "${APP_PID}"
  EXIT_CODE=$?
  set -e
  APP_PID=""

  if [ "${STOPPING}" -eq 1 ]; then
    exit 0
  fi

  # 收到更新器平滑重啟訊號（結束碼 75）時立即以新版本重新啟動
  if [ "${EXIT_CODE}" -eq "${RESTART_EXIT_CODE}" ]; then
    echo "[MyCloud] 收到更新重啟訊號，將於 1 秒後無縫切換至目標版本..."
    sleep 1
    continue
  fi

  # 防變磚保護：若熱更新版本在啟動後 10 秒內異常崩潰，自動回退至原始映像版本並重試一次
  NOW_TS=$(date +%s)
  UPTIME=$((NOW_TS - START_TS))
  if [ "${USING_OVERLAY}" -eq 1 ] && [ "${EXIT_CODE}" -ne 0 ] && [ "${UPTIME}" -lt "${FAST_CRASH_WINDOW_SEC}" ]; then
    echo "[MyCloud] 警告：熱更新版本啟動後 ${UPTIME} 秒即異常結束（exit=${EXIT_CODE}），自動清除 Overlay 並回退至原始映像版本！"
    rm -f "${CURRENT_OVERLAY}" "${UPDATE_ROOT}/current.txt"
    sleep 1
    continue
  fi

  exit "${EXIT_CODE}"
done
