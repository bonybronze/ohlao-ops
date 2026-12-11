# 快速开始

OHLao Ops 采用 **服务端常驻 + 浏览器管理**，提供三种 Docker 部署路线，可纯上游独立监控，也可联动 Sub2API 主站。关闭浏览器不会停止后台任务。从 v1.7.5 起停止维护和分发桌面客户端。

## 一、部署选型

| 方式 | 适用场景 | 入口 / 命令 | 默认端口 |
| --- | --- | --- | --- |
| **SQLite 容器试用** | 1C1G 轻量服务器纯上游监控 | `docker compose -f docker-compose.sqlite.yml up -d` | `8418` |
| **PostgreSQL 独立部署** | 长期运行、多上游核账或跨机连 Sub2API | `docker compose up -d` | `8418` |
| **Sub2API 同机共享** | 与 Sub2API 共用 Docker 网络，零公网暴露 | `docker compose -f deploy/docker-compose.sub2api-shared.yml up -d` | `127.0.0.1:8418` |

---

## 二、服务端 Docker 启动

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env` 填入必填密钥（`APP_SECRET`、`ADMIN_PASSWORD`、`OPS_DATABASE_PASSWORD`），或拉取预构建镜像：
```sh
docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.7.5
docker compose up -d
```

打开 `http://<服务器IP>:8418` 登录即可。若挂载到主站 `/ops/` 子路径，见 [反向代理指南](reverse-proxy.md) 与 [Sub2API 联动教程](sub2api-integration.md)。

---

## 三、首次使用 3 步配置

1. **导入上游**：工作台点「一键登录同步」输入站点 URL 与账密自动导入；或在「渠道管理」添加 `sk-...` API Key。
2. **绑定告警**：在「系统设置 → 通知」配置 Telegram、飞书、企微、钉钉或 Webhook。
3. **（可选）联动 Sub2API**：配置 `.env` 的 `SUB2API_DATABASE_DSN` 与 `SUB2API_ADMIN_API_KEY`，解锁倍率守护、近 50 次抽样核验、自动调价保供、动态调度与日结核账。

## 常见问题

- **`/ops/` 子路径白屏或 SSE 卡顿**：确认 `.env` 设置 `OPS_BASE_PATH=/ops`，反代关闭 `proxy_buffering off;`（详见 `deploy/nginx-subpath.conf.example`）。
- **只看不写主站数据**：设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true`，或保持调度与自动调价在 `observe` 模式。
