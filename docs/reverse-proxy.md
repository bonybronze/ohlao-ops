# 反向代理与子路径部署指南

OHLao Ops 默认以根路径 `/` 运行（`VITE_BASE_PATH=/`），可直连 `8418` 端口或绑定独立子域名。如果需要挂在主站域名下的 `/ops/` 子路径，请按如下方式配置。

## 一、独立子域名反代（推荐）

使用默认官方镜像或直接 `docker compose up -d --build`：

- **Caddy 示例**：见 [deploy/caddy.example](../deploy/caddy.example)
- **关键注意事项**：务必禁用代理缓冲（`proxy_buffering off` / `flush_interval -1`），保证采集与健康探活 SSE 实时流不被阻塞。

## 二、子路径 `/ops/` 部署（如与主站同域名）

构建镜像时传入构建参数 `--build-arg VITE_BASE_PATH=/ops/`：

```sh
docker build --build-arg VITE_BASE_PATH=/ops/ -t ohlao-ops:subpath .
```

或直接修改 `.env` 中的 `VITE_BASE_PATH=/ops/` 后启动 `docker compose`。对应的 Nginx 反代配置模板见 [deploy/nginx-subpath.conf.example](../deploy/nginx-subpath.conf.example)。
