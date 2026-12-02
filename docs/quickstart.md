# 快速开始（3 分钟跑起来）

OHLao Ops 支持 **三种开箱部署路线**：既可以不接任何主站、10 秒拉起做纯上游监控，也可以与你的 **Sub2API** 网关**同服务器部署**或**跨服务器独立部署**。

---

## 一、先选一种适合你的部署路线

| 路线 | 适用场景 | 编排文件 | 是否需要 Sub2API | 默认端口 |
| --- | --- | --- | --- | --- |
| **路线 A1：SQLite 极速试用** | 1C1G 小鸡体验纯上游余额、倍率变动与买卡密快捷跳转 | [`docker-compose.sqlite.yml`](../docker-compose.sqlite.yml) | 不需要 | `8418` |
| **路线 A2：PostgreSQL 独立站（推荐）** | 长期运行、多上游对账，或后续跨机连接远程 Sub2API | [`docker-compose.yml`](../docker-compose.yml) | 可选（跨机接入见[联动教程](sub2api-integration.md#场景二与-sub2api-不同服务器跨机独立部署)） | `8418` |
| **路线 B：与 Sub2API 同机共用网络** | Sub2API 已在同一台主机用 Docker Compose 运行，零公网暴露直连主站 | [`deploy/docker-compose.sub2api-shared.yml`](../deploy/docker-compose.sub2api-shared.yml) | 需要（同机低延迟互通） | `127.0.0.1:8418` |

---

## 二、准备环境变量（通用）

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

打开 `.env`，至少修改以下 3 个核心安全参数（可用 `openssl rand -hex 32` 生成高强度随机串）：

```env
APP_SECRET=请替换为至少32位随机密钥
ADMIN_USERNAME=admin
ADMIN_PASSWORD=请替换为高强度管理员密码
OPS_DATABASE_PASSWORD=请替换为数据库强密码
```

> 使用 **路线 A1（SQLite）** 时不需要配置 `OPS_DATABASE_PASSWORD`；使用官方预编译镜像可直接从 GitHub Container Registry 拉取：
> ```sh
> docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.1.8
> ```
> 若在 `.env` 中设置 `OPS_IMAGE=ghcr.io/margetrp-hub/ohlao-ops:v1.1.8`，启动时无需本机编译即可直接拉起。

### 路线 D：跨平台桌面版（零 Docker 双击即用）

- **直接下载运行**：前往 GitHub Releases 下载对应系统压缩包（`ohlao-ops-desktop-v1.1.8-*`），解压后直接运行桌面可执行文件即可自动初始化本地 SQLite 数据库并拉起无边框原生独立应用窗口（默认回环免登录；支持顶栏拖拽、八方向缩放与右上角原生三键控制；数据默认保存在系统配置目录，如 Windows `%APPDATA%\OHLaoOps`、macOS/Linux `~/.config/ohlao-ops`，也可追加 `-portable` 参数把数据保存在程序同级目录）。
- **源码本地构建**：在仓库根目录运行 `python scripts/build-desktop.py --version v1.1.8`（可选 `--target windows/amd64`、`--target darwin/arm64`、`--target linux/amd64`）。

---

## 三、按路线一键启动

### 路线 A1：SQLite 单容器体验（30 秒）

```sh
docker compose -f docker-compose.sqlite.yml up -d
```

启动后访问 `http://你的服务器IP:8418`。

> 注意：SQLite 版仅适合个人小规模监控，不建议承载高频并发或高吞吐 Sub2API 联动；后续迁移到 PostgreSQL 建议先导出配置并在独立 PG 库验证后再切换。

### 路线 A2：PostgreSQL 18 标准独立部署（纯上游或跨机连 Sub2API）

```sh
docker compose up -d
```

- 启动后默认包含 `postgres:18-alpine` 与 `app` 两个容器，访问 `http://你的服务器IP:8418`。
- 如果要从这台独立服务器连接另一台机器上的 Sub2API，请继续阅读 [Sub2API 同机 / 跨机部署完整教程](sub2api-integration.md)。

### 路线 B：与 Sub2API 同服务器部署

若 Sub2API 已在同机运行，请先按 [同机共享 Docker 网络部署步骤](sub2api-integration.md#场景一与-sub2api-同服务器部署推荐--零公网暴露) 在现有 PostgreSQL 中创建独立库 `ohlao_ops` 并确认网络名称，然后执行：

```sh
docker compose -f deploy/docker-compose.sub2api-shared.yml up -d
```

默认安全绑定在宿主 `127.0.0.1:8418`，配合 Nginx 或 Caddy 反代到域名根路径 `/` 或子路径 `/ops/`（在 `.env` 设置 `OPS_BASE_PATH=/ops` 即可免重编挂载子路径，详见 [反向代理指南](reverse-proxy.md)）。

---

## 四、首次登录后 3 步上手

1. **开箱一键登录并自动同步（推荐），或手工添加首个上游渠道**：
   - 在**工作台向导**点击「一键登录同步」或前往「渠道管理 → 一键导入」，直接输入任意 **Sub2API / NewAPI** 站点的 URL、管理员或普通账号与密码；系统会自动识别平台类型：管理员账号将批量扫描并导入所有外部上游渠道，普通账号则自动按单渠道导入并同步最新余额与倍率；
   - 如需手工配置，**推荐优先选择「API Key / Token（免登录 · 推荐）」**：直接粘贴 `sk-...` 或 NewAPI 32 位系统访问令牌，0 登录会话、永不因反复刷新触发上游 `429` 或会话堆积；
   - 若经常需要给上游买卡密，可在「外部充值 / 买卡密地址」选填发卡网 URL，保存后渠道卡片会直接出现**买卡密**快捷跳转按钮；
   - 若上游采用自定义汇率（默认 **`1 刀 = ¥1.00 RMB`**），可在渠道表单或「倍率守护 → 真实模型价格」页面随时微调并在真实消费抓取后自动核算官价几折与 RMB 毛利。
2. **配置告警通知通道**：
   - 前往「系统设置 → 通知渠道」，配置 Telegram Bot、飞书、企业微信、钉钉、Email 或 Webhook；
   - 开启余额不足预警、耗尽速度预警、渠道异常或倍率倒挂推送；所有急需处理异常也会实时聚合显示在**工作台**首页，点击即可直达排查。
3. **（可选）接入 Sub2API 主站联动**：
   - 前往 [Sub2API 联动教程](sub2api-integration.md) 配置数据库只读通道与 Admin API，解锁 **倍率倒挂守护、分组可用总额度、柔和智能调度、经营分析与财务核账**。

---

## 五、常见问题（FAQ）

- **1. 挂载到 `/ops/` 子路径打开是白屏或 404？**
  确认 `.env` 中已设置 `OPS_BASE_PATH=/ops`，且反代模板按 [`deploy/nginx-subpath.conf.example`](../deploy/nginx-subpath.conf.example) 完整转发 `/ops/`；SSE 接口需关闭 `proxy_buffering`。
- **2. 同机或跨机如何先只看不改主站数据？**
  在 `.env` 中设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true`，或将智能调度设为 `observe`（演练仅观测）模式，全站只读采集并计算拟议策略，绝不写回 Sub2API 账号状态。
- **3. 启动报 `APP_SECRET` / `OPS_DATABASE_PASSWORD is required`？**
  说明尚未复制 `.env.example` 为 `.env` 或对应变量留空；补全强随机值后重启 `docker compose up -d`。
