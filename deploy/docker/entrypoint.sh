#!/usr/bin/env bash
set -euo pipefail

cd /home/container

# 自動建立標準容器目錄結構，確保更新映像時不覆蓋使用者資料
mkdir -p config data storage/objects storage/uploads storage/previews storage/versions storage/trash logs backups tmp

export DATA_DIR="${DATA_DIR:-/home/container/data}"
export DATABASE_PATH="${DATABASE_PATH:-/home/container/data/panel.db}"
export NODE_DB_PATH="${NODE_DB_PATH:-/home/container/data/node.db}"
export STORAGE_PATH="${STORAGE_PATH:-/home/container/storage}"
export WEB_DIST_DIR="${WEB_DIST_DIR:-/opt/mycloud/web/dist}"

CF_PID=""
APP_PID=""

cleanup() {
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

# 支援 Pterodactyl 傳入自訂 STARTUP 指令或直接依 APP_MODE 啟動（不將展開後的敏感變數印入日誌）
if [ -n "${STARTUP:-}" ]; then
  MODIFIED_STARTUP=$(echo "${STARTUP}" | sed -e 's/{{/${/g' -e 's/}}/}/g')
  echo "[MyCloud] 執行自訂啟動指令..."
  eval "${MODIFIED_STARTUP}" &
  APP_PID=$!
else
  MODE="${APP_MODE:-all-in-one}"
  echo "[MyCloud] 以模式 ${MODE} 啟動..."
  /usr/local/bin/mycloud "${MODE}" &
  APP_PID=$!
fi

wait "${APP_PID}"
