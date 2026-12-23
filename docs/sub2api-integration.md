# Sub2API 主站联动教程

Sub2API 可以独立承担销售主站，也可与 [NewAPI](newapi-integration.md) 同时接入。作为上游号池使用时，在「号池管理」登记，无需为该池配置销售主站数据库。运营 **Sub2API** 网关并希望开启 **倍率守护、近 50 次抽样核验、自动调价保供、温和调度与双轨核账** 时，可按架构选择 **同机共享** 或 **跨机独立** 部署。

---

## 架构对比

| 对比项 | 场景一：与 Sub2API **同机部署**（推荐） | 场景二：与 Sub2API **跨机独立部署** |
| --- | --- | --- |
| **Compose 模板** | [`deploy/docker-compose.sub2api-shared.yml`](../deploy/docker-compose.sub2api-shared.yml) | [`docker-compose.yml`](../docker-compose.yml) |
| **OPS 库位置** | 复用同机 PG 的独立 `ohlao_ops` 库（隔离表） | 自带独立 `postgres:18-alpine` 容器 |
| **主站 DB 连通** | Docker 内网直连（如 `postgres:5432`），零公网端口 | **禁止 `0.0.0.0:5432` 裸奔公网**，走私网/SSH 隧道/TLS 白名单 |
| **写回方式** | 内网 `SUB2API_WRITE_MODE=api`（如 `http://sub2api:8080`） | HTTPS `SUB2API_WRITE_MODE=api` |
| **Redis 热态** | 可选开启直连同机 Redis | 保持 `OPS_REDIS_HOT_STATE_ENABLED=false`，自动平滑降级走 PG |

> **数据安全边界**：OPS 对主站历史流水表严格只读；常规状态变更优先走主站 Admin HTTP API（`SUB2API_WRITE_MODE=api`），手动模型补入需要 PostgreSQL 事务写权限。要锁定全站只读，设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 并留空 `SUB2API_SCHEDULER_WRITE_SCOPES`。

---

## 场景一：同服务器部署（零公网暴露）

1. **查看 Sub2API 网络与 PG 容器名**：
   ```sh
   docker ps --format "table {{.Names}}\t{{.Image}}\t{{.Ports}}"
   docker network ls
   ```
2. **创建独立库 `ohlao_ops`**：
   ```sh
   docker exec -it <主站PG容器名> psql -U sub2api -d postgres -c "CREATE DATABASE ohlao_ops;"
   ```
3. **配置 `.env`**：
   ```env
   APP_SECRET=替换为32位以上随机密钥
   ADMIN_USERNAME=admin
   ADMIN_PASSWORD=替换为强密码

   SUB2API_DOCKER_NETWORK=sub2api_sub2api-network

   OPS_DATABASE_HOST=postgres
   OPS_DATABASE_PORT=5432
   OPS_DATABASE_USER=sub2api
   OPS_DATABASE_PASSWORD=主站PG密码
   OPS_DATABASE_NAME=ohlao_ops
   OPS_DATABASE_SSLMODE=disable

   SUB2API_DATABASE_DSN=postgresql://sub2api:主站PG密码@postgres:5432/sub2api?sslmode=disable
   SUB2API_WRITE_MODE=api
   SUB2API_ADMIN_URL=http://sub2api:8080
   SUB2API_ADMIN_API_KEY=填写Sub2API管理员APIKey
   SUB2API_SCHEDULER_WRITE_DISABLED=false

   # 可选：挂载到主站 /ops/ 子路径
   OPS_BASE_PATH=/ops
   OPS_REDIS_HOT_STATE_ENABLED=false
   ```
4. **启动并验证**：
   ```sh
   docker compose -f deploy/docker-compose.sub2api-shared.yml up -d
   curl -fsS http://127.0.0.1:8418/healthz
   ```
   若挂于 `/ops/` 下，请按 [`deploy/nginx-subpath.conf.example`](../deploy/nginx-subpath.conf.example) 配置反代，并在反代层屏蔽公开 `/ops/api/ohlao/group-status`（返回 `404`）。

---

## 场景二：跨服务器独立部署

1. **打通安全数据库通道（3 选 1，严禁公网裸放 5432）**：
   - **方案 A（推荐）**：Tailscale / WireGuard 虚拟内网，PG 仅对 OPS 私网 IP `/32` 放行，DSN 使用 `sslmode=require`。
   - **方案 B（零改防火墙）**：在 OPS 宿主机用 `autossh` 将主站 `127.0.0.1:5432` 映射到本地回环 `15432`，容器通过 `host.docker.internal:15432` 连接。
   - **方案 C**：云安全组单 IP `/32` 白名单 + PostgreSQL SSL 强制校验。
2. **（可选）创建主站只读账号**：
   ```sql
   CREATE ROLE ops_readonly WITH LOGIN PASSWORD '强随机密码';
   GRANT CONNECT ON DATABASE sub2api TO ops_readonly;
   GRANT USAGE ON SCHEMA public TO ops_readonly;
   GRANT SELECT ON ALL TABLES IN SCHEMA public TO ops_readonly;
   ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO ops_readonly;
   ```
3. **配置根目录 `docker-compose.yml` 对应 `.env` 并启动**：
   ```env
   APP_SECRET=替换为32位以上随机密钥
   ADMIN_USERNAME=admin
   ADMIN_PASSWORD=替换为强密码
   OPS_DATABASE_PASSWORD=OPS本地PG密码

   SUB2API_DATABASE_DSN=postgresql://ops_readonly:强随机密码@sub2api-pg.internal:5432/sub2api?sslmode=require
   SUB2API_WRITE_MODE=api
   SUB2API_ADMIN_URL=https://sub2api.example.com
   SUB2API_ADMIN_API_KEY=填写Sub2API管理员APIKey
   SUB2API_SCHEDULER_WRITE_DISABLED=false
   OPS_REDIS_HOT_STATE_ENABLED=false
   ```
   ```sh
   docker compose up -d
   ```

---

## 上线自检与常见排障

自检命令：`curl -fsS http://127.0.0.1:8418/api/system/capabilities`（确认 `database_driver: "postgres"`、`sub2api_connected: true`、`sub2api_writer_mode: "api"`）。

| 现象 | 常见原因 | 排查方式 |
| --- | --- | --- |
| `sub2api_connected: false` | 同机 Docker 网络未对齐，或跨机防火墙/`pg_hba.conf` 拦截 | 核对 `SUB2API_DOCKER_NETWORK` 或容器内测试 `5432` 连通性并查看 `docker logs ohlao-ops` |
| 提示「仅观测 / 只读禁用」 | 未设 `SUB2API_ADMIN_API_KEY`、开启只读开关或分组未切换 `priority`/`full` | 检查 `.env` 写回参数并在「动态调度」确认分组档位 |
| 跨机提示 `Redis 未配置` | 跨机不暴露 Redis `6379` 的正常设计 | 确认 `OPS_REDIS_HOT_STATE_ENABLED=false`，图表自动走 PG 查询 |

## 智能调控与倍率核验的执行边界

在「智能调控 → 分组利润容灾矩阵 → 准入与货源」按销售组维护必需模型和售价依据。未指定模型时参考近 7 日请求。独立来源按模型分别统计，当前有效专属价和保守毛利参与准入与提拔复核。扫描存量目录后，操作者按供应商、销售组和最高成本授权，复用已有账号或将新账号导入备用池。新账号不直接加入销售组，撤回备用标记会保留账号及共享 Key。

双主站下在顶栏选择 Sub2API 后执行账号操作。号池核账关联填写本主站账号 ID。另一站的同号 NewAPI 渠道应独立登记。详见[双主站核账示例](../README.md#分站核账)。

未开启智能调控自动执行，或模式为 Observe 时，只采集、核验并生成待办；倍率守护不会自动摘组或恢复分组。新安装默认关闭自动执行。启用后仍须满足对应动作开关、组锁、豁免、凭据一致性和操作次数限制；自动调价继续由它自己的启用开关与 Apply 模式控制。手工采纳待办属于显式操作。

倍率核验分别保留上游原始实扣、标称倍率、充值倍率换算和折扣后本地成本。按次图片计费不进入 Token 倍率判断。Fast/长上下文溢价、多个 Key 混合、过期样本、无法可靠配对的请求不会作为自动暗涨熔断的确凿证据。自动恢复须同时满足绝对差价与折扣后净毛利阈值，避免反复摘组和恢复。

自动写入及手工采纳/回滚先持久化原状态，再执行变更。超时或最终审计保存失败时标记结果待核对，冻结后续自动调控；在执行审计核对 Sub2API 实际状态后解除冻结。组内优先级只修改对应分组；不支持时返回错误，不回退修改全局优先级。回滚会核查部分当前字段是否与动作结果一致，凭据轮换或后续修改冲突须人工处理。

“小时亏损上限”尚未接入实际亏损账本，本版拒绝保存非零保护值。独立厂商判断使用渠道主机名，能力标签来自配置和名称推断；它们不能证明供应链独立或模型实际能力，预备池需预先核准。

## 手动同步上游模型

在顶栏切换到 Sub2API 主站，打开「渠道管理 → 全网密钥池」。

- **单条密钥**：点击已接入密钥的名称或掩码，直接编辑，不需要再选账号。打开弹窗只读这条密钥当前绑定的账号配置，不查上游。若绑定多个账号，括号显示配置该条目的账号占比，各账号保留自己的其他设置。
- **模型白名单**：搜索勾选、手填名称或逐个移除。「同步最新支持模型」补入当前版本的平台预设；「同步上游支持的模型」按各账号自己的 `/v1/models` 补入缺项，不覆盖已有别名和通配规则。「清除所有模型」只清空白名单草稿，不清除别名。
- **模型映射**：添加、修改或删除「请求模型 → 实际模型」。请求名可带末尾 `*`，实际名必须完整。同名条目属于白名单。手填名称和映射无需上游在线。
- **批量操作**：列表上方「同步上游模型」检查主站在用、可调度的 API Key 账号，不受列表分页或筛选影响。可搜索账号或模型，再选择要编辑的账号。「全选匹配项」跳过空映射和检查失败的账号。空映射可能代表不限制模型，补入后可能只允许所选模型。智能调控的空映射待办只预览对应分组的空映射账号。

两个入口均跳过 `FREE` / `PACKET-FREE-` 前缀账号。仅「保存」写入变更，关闭弹窗丢弃草稿。保存时校验账号版本，单条密钥还校验当前绑定和凭据摘要；由上游补入的新增项会再次校验上游列表。每个账号与其 `scheduler_outbox` 通知在一个事务内提交，失败不影响其他账号。遇到超时、版本冲突或部分失败，先重新读取配置，不要直接重发写请求。

总写锁开启时仍能预览。保留 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 时，可按需设置 `SUB2API_SCHEDULER_WRITE_SCOPES` 并重建 OPS 容器：`model_mapping` 仅放行上游新增项；`model_mapping_edit` 还允许手动增删白名单与编辑映射。两者均不放行整表替换、倍率或调度状态修改。未启用总写锁时无需额外授权。此功能不会定时写入存量账号，旧字段 `auto_model_sync_enabled` 始终关闭，不影响模型广场目录采集和新建账号的原有初始化流程。
