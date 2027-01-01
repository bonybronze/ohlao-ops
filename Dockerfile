# 一体化镜像：前端 build → 嵌入 Go 二进制 → alpine 运行时
#
# 三阶段构建：
#   1) frontend-builder — node + pnpm 跑 `vite build`，产物在 /web/dist
#   2) go-builder       — 把 dist 拷到 web/dist，go build 通过 //go:embed 嵌入二进制
#   3) runtime          — 极小 alpine 镜像只放一个静态二进制
#
# 由于第二阶段需要 frontend 产物，构建 context 必须是 repo 根目录：
#   docker build -t ohlao-ops:dev .
#   或在 docker-compose 里写 context: .

# ---------- Stage 1: 前端 ----------
FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend-builder
WORKDIR /web

# pnpm-workspace.yaml 用了 allowBuilds: 这种 pnpm 10.4+ 才支持的字段，
# corepack 默认的 pnpm shim 版本可能太旧，显式 pin 一个已知兼容版本。
RUN corepack enable && corepack prepare pnpm@10.4.0 --activate

# 先拷依赖清单走缓存层
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
COPY frontend/vendor/ ./vendor/
RUN pnpm install --frozen-lockfile

# 再拷源码，build 产物在 /web/dist
COPY frontend/ ./
RUN pnpm build

# ---------- Stage 2: 后端 ----------
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS go-builder
WORKDIR /src
ARG TARGETOS
ARG TARGETARCH

# 先 go.mod / go.sum 走缓存
COPY go.mod go.sum ./
RUN go mod download

# 仅拷贝后端编译所需源码，避免无关文件变动破坏 Go 层缓存
COPY backend/ ./backend/
COPY cmd/ ./cmd/
COPY web/ ./web/

# 关键：把前端 dist 替换掉占位的 web/dist，让 //go:embed 抓到真东西
RUN rm -rf ./web/dist
COPY --from=frontend-builder /web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
        -trimpath \
        -ldflags="-s -w" \
        -o /out/upstream-ops \
        ./cmd/server

# ---------- Stage 3: 运行时 ----------
FROM alpine:3.23
LABEL org.opencontainers.image.authors="ohlao" \
      org.opencontainers.image.vendor="ohlao" \
      org.opencontainers.image.source="https://github.com/ohlao/ohlao-ops"
RUN apk add --no-cache ca-certificates postgresql18-client tzdata wget && \
    addgroup -S -g 10001 ops && \
    adduser -S -u 10001 -G ops -h /app -s /sbin/nologin ops && \
    mkdir -p /app/data && \
    chown -R ops:ops /app
WORKDIR /app
COPY --from=go-builder /out/upstream-ops /usr/local/bin/upstream-ops
RUN ln -s /usr/local/bin/upstream-ops /usr/local/bin/ohlao-ops
USER 10001:10001
EXPOSE 8418
ENTRYPOINT ["upstream-ops"]
CMD ["-config", "/app/data/config.yaml"]
