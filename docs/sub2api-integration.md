# Sub2API 主站联动教程

默认运行在「纯上游监控模式」。运营 **Sub2API** 网关并希望开启 **倍率守护、近 50 次抽样核验、自动调价保供、温和调度与双轨核账** 时，可按架构选择 **同机共享** 或 **跨机独立** 部署。

---

## 架构对比

| 对比项 | 场景一：与 Sub2API **同机部署**（推荐） | 场景二：与 Sub2API **跨机独立部署** |
| --- | --- | --- |
| **Compose 模板** | [`deploy/docker-compose.sub2api-shared.yml`](../deploy/docker-compose.sub2api-shared.yml) | [`docker-compose.yml`](../docker-compose.yml) |
| **OPS 库位置** | 复用同机 PG 的独立 `ohlao_ops` 库（隔离表） | 自带独立 `postgres:18-alpine` 容器 |
| **主站 DB 连通** | Docker 内网直连（如 `postgres:5432`），零公网端口 | **禁止 `0.0.0.0:5432` 裸奔公网**，走私网/SSH 隧道/TLS 白名单 |
| **写回方式** | 内网 `SUB2API_WRITE_MODE=api`（如 `http://sub2api:8080`） | HTTPS `SUB2API_WRITE_MODE=api` |
| **Redis 热态** | 可选开启直连同机 Redis | 保持 `OPS_REDIS_HOT_STATE_ENABLED=false`，自动平滑降级走 PG |

> **数据安全边界**：OPS 对主站历史流水表严格只读；状态变更统一走主站 Admin HTTP API（`SUB2API_WRITE_MODE=api`），随时可通过 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 锁定全站只读。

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
