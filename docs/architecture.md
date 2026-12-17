# 系统架构说明

OPS 采用 **单体全栈二进制架构**：前端由 Vite 构建后通过 `//go:embed` 打入 Go HTTP 二进制，运行期零 Node.js 依赖。服务端常驻运行采集和调控任务，浏览器负责管理界面；窗口关闭不影响后台任务。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/server/` | 服务端入口：PG/SQLite 启动初始化、后台定时任务调度与优雅停机收口 |
| `backend/api/` | Gin API 路由、安全响应头与各业务模块（双轨成本核算、历史日结、上游模型广场、全网密钥池、倍率守护/核验/自动调价、智能调控、实时监控与安全防护） |
| `backend/auth/` | 无状态 HMAC-SHA256 Token 鉴权与滑动窗口登录防爆破限流 |
| `backend/channel/` & `connector/` | 统一代理连接、会话复用退避与 `newapi` / `sub2api` / `weixiang` 上游适配 |
| `backend/jobs/` & `scheduler/` | 周期采集、次日 00:01 日结首采、Cron 调度心跳与 CPU 资源守护 |
| `backend/sub2api/` | 主站 PG 只读连接池与 `api` / `db` 双模式调度写回适配器 |
| `backend/storage/` | GORM 模型（PG 30s 超时防护 / SQLite WAL、日结冻结账本、充值台账与模型异动流水） |
| `backend/dispatch/` / `notify/` / `security/` | 自适应调度引擎、7 类通道分级防抖通知与 8 维只读安全巡检 |
| `frontend/` | React 19 + TypeScript + Vite SPA，消费 `@ai-design-system/*`（`v1.23.0`）令牌与组件，支持路由按需加载 |
