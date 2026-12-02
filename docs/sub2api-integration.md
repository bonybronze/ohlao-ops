# Sub2API 主站联动教程（同服务器 / 不同服务器完整指南）

默认情况下，OHLao Ops 以 **「纯上游监控模式」** 运行。如果你自己运营 **Sub2API** 网关并希望解锁 **倍率倒挂自动守护、分组可用总额度、温和动态调度、经营利润分析与历史日结核账**，可以根据部署架构选择 **场景一（同服务器部署）** 或 **场景二（跨服务器独立部署）**。

---

## 同服务器部署 vs 不同服务器部署对比

| 对比维度 | 场景一：与 Sub2API **同服务器部署** | 场景二：与 Sub2API **不同服务器（跨机）部署** |
| --- | --- | --- |
| **编排模板** | [`deploy/docker-compose.sub2api-shared.yml`](../deploy/docker-compose.sub2api-shared.yml) | [`docker-compose.yml`](../docker-compose.yml) |
| **OPS 自身存储** | 复用 Sub2API 同机 PostgreSQL（新建独立 `ohlao_ops` 库，隔离表结构） | 随编排自带独立 `postgres:18-alpine` 容器（完全物理隔离） |
| **Sub2API 数据库连通** | Docker 内网直连容器名（如 `postgres:5432`），零公网端口 | **严禁 `0.0.0.0:5432` 裸奔公网！** 通过 Tailscale / WireGuard 私网、SSH 隧道或 TLS + 单 IP 白名单连通 |
| **写回主站方式** | 容器内网 HTTP `SUB2API_WRITE_MODE=api`（如 `http://sub2api:8080`） | 公网 HTTPS `SUB2API_WRITE_MODE=api`（如 `https://sub2api.example.com`） |
| **Redis 实时热态** | 可选直连同机 Redis（延迟 <1ms） | 建议保持 `OPS_REDIS_HOT_STATE_ENABLED=false`，自动平滑降级从 PG 查询 |
| **延迟与故障域** | 延迟极低、维护省心；与主站共用宿主机资源 | 主站与监控物理故障隔离、互不抢占 CPU/磁盘 I/O |
| **适用阶段** | 单机主力站（首选推荐） | 多地区集群、独享运维节点或高合规隔离场景 |

> **统一数据边界说明**：OHLao Ops 对 Sub2API 核心流水表与账号资产保持严格只读采集；智能调度与倍率守护需要变更账号/分组状态时，生产强烈推荐使用 `SUB2API_WRITE_MODE=api`（由 Sub2API 自身接口负责更新 DB、刷新 Redis 缓存与写审计日志）。如需完全只读观测，随时可设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true`。

---

## 场景一：与 Sub2API 同服务器部署（推荐 · 零公网暴露）

适用于 Sub2API 已经在本机 Docker Compose 中运行的站长。**不需要暴露任何数据库或管理端端口到公网。**

### 第 1 步：确认 Sub2API 容器网络名与 PostgreSQL 容器名

在 Sub2API 宿主机执行：

```sh
docker ps --format "table {{.Names}}\t{{.Image}}\t{{.Ports}}"
docker network ls
```

记下两项关键信息：
1. Sub2API 所在的 Docker 网络名（典型为 `sub2api_sub2api-network` 或 `sub2api_default`）；
2. Sub2API 所用 PostgreSQL 服务/容器名与库名（典型为 `postgres`、端口 `5432`、库名 `sub2api`）。

### 第 2 步：在现有 PostgreSQL 中为 OPS 创建独立库 `ohlao_ops`

为避免两套系统的表混在一起，同机共用同一 PostgreSQL 实例时请先创建独立数据库（假设主站 PG 用户名为 `sub2api`，按实际替换）：

```sh
docker exec -it <你的PG容器名> psql -U sub2api -d postgres -c "CREATE DATABASE ohlao_ops;"
```

### 第 3 步：配置 `.env`

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env`，按如下模板填写同机联动项：

```env
# 1. 基础安全（必填）
APP_SECRET=请替换为至少32位随机密钥
ADMIN_USERNAME=admin
ADMIN_PASSWORD=请替换为高强度管理员密码

# 2. 加入 Sub2API 同机 Docker 网络
SUB2API_DOCKER_NETWORK=sub2api_sub2api-network

# 3. OHLao Ops 自身数据库（指向同机 PG 里的独立库 ohlao_ops）
OPS_DATABASE_HOST=postgres
OPS_DATABASE_PORT=5432
OPS_DATABASE_USER=sub2api
OPS_DATABASE_PASSWORD=与主站PG相同的密码
OPS_DATABASE_NAME=ohlao_ops
OPS_DATABASE_SSLMODE=disable

# 4. 连接同机 Sub2API 数据库（读取账号、分组与日志指标）
SUB2API_DATABASE_DSN=postgresql://sub2api:你的主站PG密码@postgres:5432/sub2api?sslmode=disable

# 5. 通过同机内网 Admin HTTP API 安全写回（推荐，不经过公网）
SUB2API_WRITE_MODE=api
SUB2API_ADMIN_URL=http://sub2api:8080
SUB2API_ADMIN_API_KEY=填写Sub2API后台生成的管理员APIKey
SUB2API_SCHEDULER_WRITE_DISABLED=false

# 6. 可选：绑定子路径 /ops（与主站域名共用 HTTPS 入口）
OPS_BASE_PATH=/ops

# 7. 可选：启用 Redis 实时热态监控
SUB2API_REDIS_ADDR=redis:6379
OPS_REDIS_HOT_STATE_ENABLED=false
```

### 第 4 步：启动容器并配置反代安全边界

```sh
docker compose -f deploy/docker-compose.sub2api-shared.yml up -d
```

检查健康状态：

```sh
docker ps --filter name=ohlao-ops
curl -fsS http://127.0.0.1:8418/healthz
# 启用 OPS_BASE_PATH=/ops 时亦支持直连 http://127.0.0.1:8418/ops/healthz
```

若挂在主站域名 `/ops/` 下，请按 [`deploy/nginx-subpath.conf.example`](../deploy/nginx-subpath.conf.example) 或 [`deploy/caddy.example`](../deploy/caddy.example) 配置反代，并**务必在反代层拦截未授权探测路由**：
- 公网访问 `/ops/api/ohlao/group-status` 应直接由 Nginx/Caddy 返回 `404`；
- `/ops/api/ohlao/admin/*` 始终要求管理员 JWT 登录（匿名请求返回 `401`）。

---

## 场景二：与 Sub2API 不同服务器（跨机独立）部署

适用于 **OPS 单独跑在运维小鸡 / 监控机器上**，与线上业务网关 Sub2API 物理分离的架构。

- **OPS 服务器**：使用根目录 [`docker-compose.yml`](../docker-compose.yml)，自带独立 `postgres:18-alpine` 保存 OHLao Ops 全部监控历史、上游渠道与日账数据；
- **Sub2API 主站服务器**：只需对外暴露加密的数据库安全通道（**绝不直接开放未加密的 5432 到 `0.0.0.0/0`**）及原有 HTTPS Admin API。

### 第 1 步：先打通两台服务器之间安全的 PostgreSQL 通道（3 选 1）

> **安全警示**：**千万不要在公网上把 PostgreSQL `5432` 直接对 `0.0.0.0/0` 放行。** 请优先使用以下任意一种加密隔离方案：

#### 方案 A（首选）：Tailscale / WireGuard 内网组网

1. 两台机器分别加入同一 Tailscale / Headscale / WireGuard 虚拟内网；
2. 假设 Sub2API 服务器私网主机名为 `sub2api-pg.internal`（请替换为你的私网地址），在 Sub2API 主机的 PostgreSQL 中仅监听私网接口并在 `pg_hba.conf` 仅放行 OPS 节点的私网 CIDR（例如 `<OPS私网IP>/32`）配合 `scram-sha-256`；
3. 则 OPS 的 `.env` 直接填：
   ```env
   SUB2API_DATABASE_DSN=postgresql://ops_readonly:强密码@sub2api-pg.internal:5432/sub2api?sslmode=require
   ```

#### 方案 B（主站零改防火墙，极简加密）：SSH 端口转发隧道

如果你不想在 Sub2API 宿主机开放任何额外端口，可在 OPS 服务器上用专用低权限 SSH 密钥把主站 PG 的 `127.0.0.1:5432` 安全映射到本地（推荐配合 `autossh` 守护断线重连）：

```sh
# 在 OPS 宿主机建立只读本地转发（建议放入 systemd / autossh 常驻）
autossh -M 0 -N -f \
  -o "ServerAliveInterval 30" -o "ServerAliveCountMax 3" -o "ExitOnForwardFailure=yes" \
  -i /path/to/tunnel_private_key \
  -L 0.0.0.0:15432:127.0.0.1:5432 root@<Sub2API服务器IP>
```

并在 OPS 宿主机的防火墙仅允许 `docker0` / 本机回环访问 `15432` 端口（拒绝公网入站）。容器内 `.env` 可使用 `host.docker.internal:15432`（需在 Compose 对应服务下添加 `extra_hosts: ["host.docker.internal:host-gateway"]`）或宿主机 Docker 网桥 IP（如 `172.17.0.1:15432`）：

```env
SUB2API_DATABASE_DSN=postgresql://ops_readonly:强密码@host.docker.internal:15432/sub2api?sslmode=disable
```

#### 方案 C：云厂商安全组单 IP 白名单 + PostgreSQL TLS 证书校验

如果两台机器都在云上且强制 TLS，可在 Sub2API 宿主机启用 PostgreSQL SSL，安全组规则将 `5432` 源 IP 严格锁定为 `<OPS服务器公网IP>/32`，并在 DSN 中强制开启 TLS：

```env
SUB2API_DATABASE_DSN=postgresql://ops_readonly:强密码@pg-internal.example.com:5432/sub2api?sslmode=require
```

### 第 2 步：（可选但推荐）在 Sub2API PostgreSQL 创建专用账号

若你希望彻底做到**数据库只读 + 写回全走 Admin API**，可在 Sub2API 主站 PG 创建一个只读观察角色（当启用 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 且采用 `SUB2API_WRITE_MODE=api` 时，OPS 无需写主站 `accounts` 表；注意只有当你开启直写 `db` 模式且执行倍率守护数据库锁表时才需要写权限）：

```sql
CREATE ROLE ops_readonly WITH LOGIN PASSWORD '请替换为强随机密码';
GRANT CONNECT ON DATABASE sub2api TO ops_readonly;
GRANT USAGE ON SCHEMA public TO ops_readonly;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO ops_readonly;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO ops_readonly;
```

### 第 3 步：配置跨机 `.env` 并启动独立版编排

在 **OPS 服务器**上执行：

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env`（使用根目录 [`docker-compose.yml`](../docker-compose.yml)）：

```env
# 1. OPS 自身独立数据库与管理安全
APP_SECRET=请替换为至少32位随机密钥
ADMIN_USERNAME=admin
ADMIN_PASSWORD=请替换为高强度管理员密码
OPS_DATABASE_PASSWORD=请替换为OPS本地PG强密码

# 2. 跨机连接 Sub2API 数据库（填上一步准备的安全隧道 / 私网地址）
SUB2API_DATABASE_DSN=postgresql://ops_readonly:强密码@sub2api-pg.internal:5432/sub2api?sslmode=require

# 3. 跨机通过公网 HTTPS Admin API 执行写回（不要走未加密 HTTP）
SUB2API_WRITE_MODE=api
SUB2API_ADMIN_URL=https://sub2api.example.com
SUB2API_ADMIN_API_KEY=填写Sub2API后台生成的管理员APIKey

# 4. 如需只看不写，改为 true
SUB2API_SCHEDULER_WRITE_DISABLED=false

# 5. 跨机部署不建议跨公网暴露 Redis 6379，保持关闭自动平滑降级走 PG 即可
OPS_REDIS_HOT_STATE_ENABLED=false
```

启动服务：

```sh
docker compose up -d
```

访问 `http://<OPS服务器IP>:8418`（生产环境建议前挂 Nginx/Caddy 开启 HTTPS）。

---

## 场景三：上线自检与排障排查清单

登录后可调用能力自检接口核对连通性（或直接在页面「实时监控 / 系统设置」查看状态灯）：

```sh
curl -fsS http://127.0.0.1:8418/api/system/capabilities
```

重点关注返回字段：
- `database_driver`：生产应为 `"postgres"`；
- `sub2api_connected`：`true` 表示跨机或同机主站 PG 连通正常；
- `sub2api_writer_mode`：生产应为 `"api"`（代表调度与倍率调整走主站官方 Admin API 并发一致写入）；
- `scheduler_write_disabled`：确认是否符合你的预期（观测模式 `true` / 允许执行 `false`）。

### 常见排障对照

| 现象 | 常见原因 | 排查方式 |
| --- | --- | --- |
| `sub2api_connected: false` | 同机网络不在同一 bridge；或跨机防火墙/TLS/`pg_hba.conf` 拦截 | 同机检查 `SUB2API_DOCKER_NETWORK`；跨机在 OPS 容器内执行 `nc -zv <host> 5432` 与查看 `docker logs ohlao-ops` |
| 调度提示「演练仅观测 / 只读禁用」 | 未配置 `SUB2API_ADMIN_API_KEY` 或开启了 `SUB2API_SCHEDULER_WRITE_DISABLED=true`，或分组未放开手动开档位 | 检查 `.env` 中写回参数，并在「动态调度」中手动为目标分组开启 `priority` / `full` 档位 |
| 跨机启用后热态页面显示 `Redis 未配置` | 跨机未暴露 Redis `6379` 属于正常设计 | 如已开启 `OPS_REDIS_HOT_STATE_ENABLED=true`，请改回 `false`，所有监控图表会自动平滑回退到 PostgreSQL 查询 |

---

## 四、联动后解锁的核心能力

| 模块 | 路径 | 能力说明 |
| --- | --- | --- |
| **工作台告警中心** | `/` | 一屏聚合渠道耗尽/异常、分组不可用、倍率倒挂、打码余额与高错率账号，支持一键点击直达处理 |
| **倍率守护** | `/rates` | 每分钟比对主站分组倍率与上游真实 Key 倍率，发现倒挂立即自动暂停/豁免可调，并按 5 类未知归因定位未覆盖原因 |
| **温和智能调度** | `/scheduler` | 保留站长手动开档位控制权；参考 Sub2API 原生调度新增原生冷却避让、EWMA 抗抖、OAuth 配额感知、组基线相对 TTFT 与**分组可用总额度**（按渠道严格去重） |
| **状态监控 & 实时监控** | `/status` / `/runtime` | 24 时段健康柱条、可选错误忽略过滤与 P50/P90 延迟/缓存分布双环图 |
| **经营分析 & 财务核账** | `/analysis` / `/ledger` | 消费利润 vs 三口径现金流实收闭环，历史日结、套餐账与充值对账防重队列 |
