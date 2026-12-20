# 部署与运维说明

## CI/CD 与发行链路

- `.github/workflows/ci.yml`（`Verify OPS`）：运行 `scripts/release.py audit`、部署回滚模拟测试 `scripts/test-release-deploy.py`、前端 Vitest / Typecheck / Build、`go vet ./...`、`go test -race` 与镜像构建校验。
- `.github/workflows/publish-image.yml`：推入 `v*` 标签后自动构建并推送多架构镜像（`linux/amd64` / `linux/arm64`）至 `ghcr.io/margetrp-hub/ohlao-ops`。
- `scripts/release.py`：本地统一维护入口（`audit` / `verify` / `plan`）。

## 生产更新与回滚（`deploy/ops-release-deploy.sh`）

单实例更新会重建应用容器，存在短暂不可用窗口。

1. 校验目标镜像、宿主机架构与 `org.opencontainers.image.revision`。
2. 对正在运行的 PostgreSQL 执行在线一致性备份（`pg_dump --format=custom` + `pg_restore --list` 校验），并快照编排文件与环境变量到 `$OPS_APP_DIR/backups/`。
3. 仅重建 `app` 服务并等待 `/healthz` 就绪；若健康检查超时自动回滚上一版镜像与编排（保留实时数据库写入，不回灌旧快照）。
4. 成功后默认只保留当前版本与最近一份回滚镜像。

## 宿主机一键更新守护（仅手动触发，不自动更新）

OPS 不把 `/var/run/docker.sock` 挂载进容器，也不在后台无人值守自动升级。若希望在设置页「应用信息」中直接点击「一键更新」触发升级，在宿主机执行一次安装即可：

```bash
sudo ./deploy/install-host-updater.sh
```

安装脚本会注册零常驻开销的 `systemd.path`（`ops-self-update.path` + `ops-self-update.service`），监听 `$OPS_APP_DIR/data/update-request.json` 并在管理员手动点击「一键更新」后拉取官方 GHCR 镜像、执行 `ops-release-deploy.sh` 自动备份与切换，并把进度写回 `update-status.json`。未安装该宿主机守护时，界面会自动降级展示可复制的手动升级命令。

同一台宿主机运行多个 OPS 实例（自定义容器名、端口、本地镜像名或使用已有本地镜像）时，可通过环境变量隔离安装：

```bash
sudo OPS_APP_DIR=/root/ohlao-canvas \
  OPS_UPDATER_UNIT=ohlao-canvas-self-update \
  OPS_CONTAINER_NAME=ohlao-canvas \
  OPS_IMAGE_REPO=ohlao-canvas \
  OPS_SKIP_PULL=1 \
  OPS_HEALTH_PORT=8418 \
  ./deploy/install-host-updater.sh
```

- `OPS_UPDATER_UNIT`：systemd 单元名前缀（默认 `ops-self-update`），多实例必须不同；
- `OPS_CONTAINER_NAME`：目标容器名（默认 `ohlao-ops`）；
- `OPS_IMAGE_REPO`：宿主机本地镜像仓库名（默认 `ohlao-ops`，目标镜像为 `<repo>:<tag>`）；
- `OPS_GHCR_IMAGE_REPO`：远端拉取镜像仓库（默认 `ghcr.io/margetrp-hub/ohlao-ops`）；
- `OPS_SKIP_PULL=1`：跳过远端拉取，直接使用已构建好的本地 `<repo>:<tag>` 镜像；
- `OPS_HEALTH_PORT`：容器内健康检查端口（默认 `8418`）；
- `OPS_COMPOSE_FILE`：显式指定 compose 文件；若同目录存在 `docker-compose.override.yml`，部署脚本会一并合并并把两处 `app.image` 同步为目标镜像。

## 运行模式

- **生产模式（PostgreSQL 18）**：使用 `deploy/docker-compose.ohlao.production.yml`，复用同机共享网络与独立库 `ohlao_ops`，默认绑定回环端口并通过 Nginx/Caddy 反代暴露 `/ops/`。
- **单文件试用（SQLite）**：设置 `DATABASE_DRIVER=sqlite`，使用 `docker-compose.sqlite.yml`。
