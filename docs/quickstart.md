# 快速开始

OPS 在服务端持续采集数据，浏览器用于管理。先部署 OPS，再按实际业务添加零个、一个或两个销售主站。OPS 自己的数据库与销售主站数据库分开管理。

## 1. 选择部署方式

| 方式 | 适用场景 | 模板 |
| --- | --- | --- |
| 独立 PostgreSQL | 长期运行，单 NewAPI、单 Sub2API 或两站并行 | [docker-compose.yml](../docker-compose.yml) |
| SQLite | 单容器体验和上游监控 | [docker-compose.sqlite.yml](../docker-compose.sqlite.yml) |
| 共享 Sub2API 网络 | 同机复用 PostgreSQL 服务，预先为 OPS 创建独立数据库 | [同机配置](sub2api-integration.md) |

## 2. 启动服务

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env`，将 `APP_SECRET` 和 `ADMIN_PASSWORD` 分别换成独立的随机值。使用 PostgreSQL 时另设 `OPS_DATABASE_PASSWORD`。`openssl rand -hex 32` 可生成一个随机值，每项单独生成一次。妥善保存 `APP_SECRET`，恢复已有凭据时需要原值。

使用预构建镜像时，在 `.env` 中设置以下变量。首次运行建议先开启主站写保护。以下端口写法适用于根目录的两个模板。

```dotenv
OPS_IMAGE=ghcr.io/margetrp-hub/ohlao-ops:v1.11.6
OPS_PORT=127.0.0.1:8418
SUB2API_SCHEDULER_WRITE_DISABLED=true
```

默认 PostgreSQL 方案使用以下命令。SQLite 试用时，在每个 `docker compose` 后追加 `-f docker-compose.sqlite.yml`。轻量模板仅传入基础参数，若要启用主站写保护等可选项，需确认容器实际接收到对应环境变量。

```sh
docker compose config --quiet
docker compose pull
docker compose up -d --no-build
docker compose ps
curl -fsS http://127.0.0.1:8418/healthz
```

在服务器本机打开 `http://127.0.0.1:8418`，用配置的管理员账号登录。远程访问可用 SSH 隧道或 [HTTPS 反向代理](reverse-proxy.md)。挂载到 `/ops/` 时设置 `OPS_BASE_PATH=/ops` 并重建应用容器。服务端默认监听 `8418`。

## 3. 配置主站和上游

1. **选择销售主站。** [NewAPI](newapi-integration.md) 在顶栏添加独立实例，使用 Admin API 读取渠道和日志，或配置只读数据库。[Sub2API](sub2api-integration.md) 配置 `SUB2API_DATABASE_DSN`，按需另配 Admin API。两者均配置后，可在顶栏切换主站，工作台、渠道和密钥随所选主站更新。
2. **登记采购渠道。** 在「渠道管理」录入上游，核对余额、折扣率和模型目录，刷新全网密钥池。仅管理上游时可以跳过主站配置。
3. **关联号池。** 在「号池管理」添加 NewAPI、Sub2API 或其他号池。为每个主站分别填销售渠道 ID 或账号 ID，再按需要关联 OPS 渠道与上游 Key。用两个主站分别查看同一池的区间客户扣费。
4. **检查准入策略。** 在「智能调控」选择销售组，核对必需模型、独立来源和最低售价，先做全量扫描。启用写入前核对主站、权限、额度和成本上限。授权入备用池与正式放量分开执行。
5. **设置告警。** 在系统设置配置通知通道，验证消息送达。检查运行总览、渠道余额和账单时间范围。

### 同一个上游账号给两个主站使用

- **只用 Key 直连**　切换到各主站，各自添加渠道并填写不同的 API Key。直连不需要账号密码，也不授予上游账号的密钥管理权限。
- **需要管理密钥**　先在上游查看 Key 的数字 ID。在已有渠道编辑「本站管理的 Key ID」，例如 `12, 13`。保存后切到另一主站，用同一上游账号新建渠道，填 `35`。每站刷新密钥池，核对列表与数量。若上游有多个入口，请在「关联 URL」登记别名。
- **变更分配**　先解除要移出 Key 的销售关联、备用审批及号池绑定，再从原渠道移出。留空代表管理整个账号的 Key。共用账号时两站都要指定范围。移出不会删除上游 Key。共用钱包、账号限额与账号状态仍会影响两站。

## 常见问题

- **NewAPI 只有查看权限**　检查是否采用数据库直连、是否启用全局主站写保护，以及 Admin API 的读写权限。部分渠道操作还要求单独核验 Key。
- **双站收入显示待核**　检查站点连接、用户角色和日志是否完整。成本待分配时核对主站关联、Key 和日账，不要将待核金额当成零。
- **使用了本地构建镜像**　检查 `OPS_IMAGE` 是否取消注释，执行 `docker compose config --images` 核对具体镜像。单独执行 `docker pull` 不会修改 Compose 的镜像选择。
- **升级与恢复**　先备份 OPS 数据库、配置、密钥和旧镜像。参阅[部署与回滚](../deploy/README.md)。
