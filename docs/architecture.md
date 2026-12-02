# 系统架构说明

OHLao Ops 采用 **单体全栈二进制架构**：前端通过 Vite 构建后以 `//go:embed` 嵌入 Go HTTP 服务二进制，运行期零 Node.js 依赖。

## 后端分层（`backend/`）

| 包路径 | 职责边界 |
| --- | --- |
| `cmd/server/` | 进程装配、双轨数据库启动检查（`postgres` / `sqlite`）、统一后台任务初始化与优雅停机顺序收口 |
| `backend/api/` | Gin HTTP 路由、安全响应头与 10MB 请求体防护、`/api/system/capabilities` 能力探测，及按业务垂直拆分的路由/运行时/倍率/调度/核账模块 |
| `backend/auth/` | 无状态 HMAC-SHA256 Token 鉴权及基于客户端 IP 的滑动窗口登录防爆破限流器（`LoginRateLimiter`） |
| `backend/channel/` 与 `connector/` | 统一连接/代理准备（`PrepareConnector`）、会话复用与指数退避（`PrepareSession`），支持 `newapi` 与 `sub2api` 连接器 |
| `backend/jobs/` | 托管后台周期任务的统一调度器（`Runner`），提供心跳追踪与 `Stop()` 超时取消 |
| `backend/sub2api/` | Sub2API 连接池（`DBPool`）与双模式调度写适配器（`api` HTTP API 与 `db` 事务 + outbox） |
| `backend/storage/` | GORM 存储模型、PG 会话/语句 30s 超时防护与 SQLite WAL 并发控制 |
| `backend/monitor/` / `scheduler/` / `dispatch/` / `notify/` / `security/` | 渠道并发采集、Cron 调度、自适应降级引擎、多平台告警去抖分发与 8 维只读安全威胁巡检（含表探测缓存） |

## 前端架构（`frontend/`）

- **设计系统**：消费自研开源 `@ai-design-system/{tokens,styles,effects,stream,react}@1.1.0`（在 `globals.css` 导入 `layered.css`），统一所有表面与控件的 `--ui-panel-radius` / `--ui-radius`，默认启用「液态玻璃 · 冰川（`liquid-glass` + `glacier`）」，支持实时切换 6 套视觉语言（`liquid-glass` / `base` / `geist` / `astryx` / `industrial` / `editorial`）与 4 套配色（`glacier` / `classic` / `obsidian` / `black-gold`）。
- **信息架构**：4 分组工作区覆盖总览（`/`）、实时监控（`/runtime`、`/runtime/alerts`、`/status`、`/pools`）、动态调度（`/scheduler`）、安全防护（`/security`）、倍率守护（`/rates`）、渠道管理（`/channels`）、经营分析（`/analysis`、`/analysis/channels`）、财务核账（`/ledger`、`/ledger/subscriptions`、`/ledger/recharges`、`/ledger/recharges/events`）及全局设置与辅助能力（`/settings`、`/proxy-pools`、`/captcha`、`/notifications`），各主路由按需懒加载独立分包，全面兼容旧版路径重定向。
- **请求合并**：`frontend/lib/queries.ts` 提供同 URL 在途去重、800ms 短窗复用、15s 聚焦刷新节流与准静态 `staleTimeMs` 分层策略。
