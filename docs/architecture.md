# 系统架构说明

OHLao Ops 采用 **单体全栈二进制架构**：前端由 Vite 构建后通过 `//go:embed` 打入 Go HTTP 二进制，运行期零 Node.js 依赖；桌面端通过 `cmd/desktop` 启动本机免登录 SQLite 服务并承载原生应用窗口。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/server/` | 服务端入口：PG/SQLite 启动初始化、后台定时任务调度与优雅停机收口 |
| `cmd/desktop/` | 跨平台零 CGO 客户端启动器：Win32 无边框窗口（`.exe`/`.cmd`）、macOS 原生 `.app` Bundle（`.command`/`.icns`）与 Linux 便携支持 |
| `backend/api/` | Gin API 路由、安全响应头与各业务模块（实时监控、倍率守护/核验/自动调价、调度、核账） |
| `backend/auth/` | 无状态 HMAC-SHA256 Token 鉴权与滑动窗口登录防爆破限流 |
| `backend/channel/` & `connector/` | 统一代理连接、会话复用退避与 `newapi` / `sub2api` 上游适配 |
| `backend/jobs/` & `scheduler/` | 周期采集、Cron 调度心跳与 CPU 资源守护 |
| `backend/sub2api/` | 主站 PG 连接池与 `api` / `db` 双模式调度写回适配器 |
| `backend/storage/` | GORM 模型（PG 30s 超时防护 / SQLite WAL） |
| `backend/dispatch/` / `notify/` / `security/` | 自适应调度引擎、多渠道防抖通知与 8 维只读安全巡检 |
| `frontend/` | React 19 + TypeScript + Vite SPA，消费 `@ai-design-system/*@1.1.0` 令牌，支持 iOS 主屏幕 PWA 与路由按需加载 |
