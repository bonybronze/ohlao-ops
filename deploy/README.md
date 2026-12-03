# 部署与运维说明

## CI/CD 与发行链路

- `.github/workflows/ci.yml`（`Verify OPS`）：运行 `scripts/release.py audit`、部署回滚模拟测试 `scripts/test-release-deploy.py`、前端 Vitest / Typecheck / Build、`go vet ./...`、`go test -race` 与镜像构建校验。
- `.github/workflows/publish-image.yml`：推入 `v*` 标签后自动构建并推送多架构镜像（`linux/amd64` / `linux/arm64`）至 `ghcr.io/margetrp-hub/ohlao-ops`。
- `.github/workflows/release-desktop.yml`：推入 `v*` 标签后自动编译并上传桌面端压缩包、Windows 独立 `.exe` 与便携 `.cmd`。
- `scripts/release.py`：本地统一维护入口（`audit` / `verify` / `plan`）。

## 生产零停机更新（`deploy/ops-release-deploy.sh`）

1. 校验目标镜像、宿主机架构与 `org.opencontainers.image.revision`。
2. 对正在运行的 PostgreSQL 执行在线一致性备份（`pg_dump --format=custom` + `pg_restore --list` 校验），并快照编排文件与环境变量到 `$OPS_APP_DIR/backups/`。
3. 仅重建 `app` 服务并等待 `/healthz` 就绪；若健康检查超时自动回滚上一版镜像与编排（保留实时数据库写入，不回灌旧快照）。
4. 成功后默认只保留当前版本与最近一份回滚镜像。

## 运行模式

- **生产模式（PostgreSQL 18）**：使用 `deploy/docker-compose.ohlao.production.yml`，复用同机共享网络与独立库 `ohlao_ops`，默认绑定回环端口并通过 Nginx/Caddy 反代暴露 `/ops/`。
- **单文件试用（SQLite）**：设置 `DATABASE_DRIVER=sqlite`，可使用 `docker-compose.sqlite.yml` 或桌面端双击直装运行。
