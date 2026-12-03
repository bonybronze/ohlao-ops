# 快速开始

OHLao Ops 支持 **桌面端直接运行** 与 **三种服务端 Docker 部署路线**，可纯上游独立使用，也可与 Sub2API 深度联动。

## 一、部署选型

| 方式 | 适用场景 | 入口文件 / 命令 | 默认端口 |
| --- | --- | --- | --- |
| **桌面端（免 Docker）** | 本机直观管理，内置 SQLite 与原生无边框窗口 | 下载 Release `.exe` / `.cmd` | `18418` (本机) |
| **SQLite 容器试用** | 1C1G 服务器纯上游监控与倍率告警 | `docker compose -f docker-compose.sqlite.yml up -d` | `8418` |
| **PostgreSQL 独立部署** | 长期运行、多上游核账或跨机连 Sub2API | `docker compose up -d` | `8418` |
| **Sub2API 同机共享** | 与同机 Sub2API 共用 Docker 网络，零公网暴露 | `docker compose -f deploy/docker-compose.sub2api-shared.yml up -d` | `127.0.0.1:8418` |

---

## 二、桌面版启动（Windows / macOS / Linux）

1. 前往 [GitHub Releases](https://github.com/margetrp-hub/ohlao-ops/releases/latest) 下载对应安装包：
   - **Windows 直装**：直接运行 `ohlao-ops-desktop-v1.2.3-windows-amd64.exe`（默认将配置存于 `%APPDATA%\OHLaoOps`）。
   - **Windows 便携模式**：将 `ohlao-ops-desktop-portable.cmd` 放在 `.exe` 同目录双击运行（或解压 `.zip` 后双击 `.cmd`），所有数据保存在程序同级 `data/` 目录。
   - **macOS / Linux**：解压 `tar.gz` 后运行 `./ohlao-ops-desktop`（支持 `-portable` 参数）。
2. 本地源码打包全平台桌面端：
   ```sh
   python scripts/build-desktop.py --all --version v1.2.3
   ```

---

## 三、服务端 Docker 启动

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

修改 `.env` 中的必填密钥：
```env
APP_SECRET=请替换为至少32位随机密钥
ADMIN_USERNAME=admin
ADMIN_PASSWORD=请替换为高强度管理员密码
OPS_DATABASE_PASSWORD=请替换为数据库强密码
```

可选使用官方预构建多架构镜像（无需本地编译）：
```sh
docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.2.3
```

按选定方案执行 `docker compose up -d` 后，打开 `http://你的服务器IP:8418` 登录即可。如需挂到主站 `/ops/` 子路径，请参考 [反向代理指南](reverse-proxy.md) 与 [Sub2API 联动教程](sub2api-integration.md)。

---

## 四、首次登录 3 步配置

1. **导入上游渠道**：在工作台点「一键登录同步」输入任意 Sub2API / NewAPI 站点 URL 与账密即可自动发现并导入；也可在「渠道管理」手工粘贴 `sk-...` API Key（零会话推荐）。
2. **配置告警出口**：在「系统设置 → 通知」绑定 Telegram、飞书、企微、钉钉或 Webhook。
3. **（可选）联动 Sub2API**：在 `.env` 配置主站 `SUB2API_DATABASE_DSN` 与 `SUB2API_ADMIN_API_KEY`，解锁倍率守护、上游倍率核验、自动调价保供、动态调度与日结核账。

## 常见问题

- **挂到 `/ops/` 子路径白屏或 404**：确认 `.env` 设置了 `OPS_BASE_PATH=/ops`，且反代模板按 `deploy/nginx-subpath.conf.example` 配置（SSE 需 `proxy_buffering off;`）。
- **只看建议不改主站数据**：设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true`，或将自动调价/动态调度保持在 `observe` 模式。
