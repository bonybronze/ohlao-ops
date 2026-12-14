# 反向代理与子路径部署指南

OHLao Ops 默认以根路径 `/` 运行（监听 `8418` 端口），可绑定独立子域名；也原生支持**运行时子路径挂载**（`/ops`），同一通用镜像无需重新编译前端资源。

## 一、独立子域名反代（推荐）

使用官方 GHCR 多架构镜像或直接 `docker compose up -d`：

- **Caddy 示例**：见 [`deploy/caddy.example`](../deploy/caddy.example)
- **关键注意事项**：
  1. 务必关闭代理缓冲（Nginx `proxy_buffering off;` / Caddy `flush_interval -1`），否则信道采集、登录测试与批量巡检的 SSE 实时流会被截断或卡住；
  2. 设置 `proxy_read_timeout 300s;`，覆盖大账本回补与并发检查耗时；
  3. **公网安全隔离**：建议在反代层显式拦截未受控探测路由（如公开 `/api/ohlao/group-status` 仅返回 `404`），管理端严格走 JWT 登录与 `/api/ohlao/admin/*` 鉴权。
  4. **可信反代源 IP**：OPS 从 `X-Forwarded-For` / `X-Real-IP` 读取真实客户端 IP（用于登录限速、审计与安全事件）。留空 `server.trustedProxies` 时默认信任回环；容器部署（Docker 端口映射）会自动信任容器默认网关，避免所有用户都被记成容器网关地址。如反代在其它主机/网段，请显式配置，例如 `trustedProxies: ["127.0.0.1/32", "::1/128", "<container-gateway>/32"]`，不要直接信任整个内网段。

## 二、同域名 `/ops/` 子路径部署

直接复用通用镜像（无需设置编译参数），只需在 `.env` 中启用运行时前缀：

```env
OPS_BASE_PATH=/ops
```

然后按标准 Nginx 子路径模板 [`deploy/nginx-subpath.conf.example`](../deploy/nginx-subpath.conf.example) 将 `/ops/` 反代剥离前缀并转发至 `http://127.0.0.1:8418/`（同时透传 `X-Forwarded-Prefix: /ops` 头部，后端会在响应 HTML 时动态注入 `window.__OPS_BASE_PATH__` 与静态资源前缀；Caddy 用法见 [`deploy/caddy.example`](../deploy/caddy.example)）。
