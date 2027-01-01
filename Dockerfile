# syntax=docker/dockerfile:1

# 階段 1：建置 Vue 3 + TypeScript 前端（使用宿主持機原生架構建置靜態檔，避免 QEMU 模擬拖慢數十倍）
FROM --platform=$BUILDPLATFORM node:20-slim AS web-builder
WORKDIR /src/web
RUN corepack enable && corepack prepare pnpm@9.15.9 --activate
COPY web/package.json web/pnpm-lock.yaml* web/.npmrc* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

# 階段 2：建置零 CGO 的 Go 單一執行檔（使用原生 Go 交叉編譯支援 linux/amd64 與 linux/arm64，免 QEMU 模擬）
FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG APP_COMMIT=dev
ARG APP_BUILD_TIME=""
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -ldflags="-s -w -X github.com/mycloud/mycloud/internal/shared/version.Commit=${APP_COMMIT} -X github.com/mycloud/mycloud/internal/shared/version.BuildTime=${APP_BUILD_TIME}" \
    -o /out/mycloud ./cmd/mycloud

# 階段 2.5：固定版本的官方 cloudflared 映像（避免未驗證雜湊的 latest 下載）
FROM cloudflare/cloudflared:2025.2.1 AS cloudflared-bin

# 階段 3：Pterodactyl 相容執行映像（內建 cloudflared，無須特權容器或 Docker Socket）
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -m -d /home/container -s /bin/bash container

COPY --from=cloudflared-bin /usr/local/bin/cloudflared /usr/local/bin/cloudflared

COPY --from=go-builder /out/mycloud /usr/local/bin/mycloud
COPY --from=web-builder /src/web/dist /opt/mycloud/web/dist
COPY deploy/docker/entrypoint.sh /entrypoint.sh
RUN chmod +x /usr/local/bin/mycloud /entrypoint.sh

USER container
ENV USER=container HOME=/home/container WEB_DIST_DIR=/opt/mycloud/web/dist
WORKDIR /home/container

EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]
