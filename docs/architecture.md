# 系统架构说明

OPS 采用 **单体全栈二进制架构**：前端由 Vite 构建后通过 `//go:embed` 打入 Go HTTP 二进制，运行期零 Node.js 依赖。服务端常驻运行采集和调控任务，浏览器负责管理界面；窗口关闭不影响后台任务。

## 分层架构与自动化边界护栏

前后端均采用**严格单向分层**并由 CI 自动校验，防止跨层回流与隐式耦合复发：

- **前端单向 DAG**（`scripts/check-frontend-arch.mjs` / `pnpm check:arch`）：
  `lib/` → `components/ui/` & `components/charts/` → `entities/` → `features/<domain>/` → `components/shell/` → `app/` & `src/`
  - 禁止循环依赖、禁止向上反向导入、禁止跨 feature 横向导入（跨域组合通过 `app/` 路由壳插槽完成，共享语义归 `entities/`）。
  - 禁止在 `app/` 和 `components/` 直接调用 `apiFetch`（HTTP 变更收口至 `features/<domain>/api.ts` 与 `lib/system-api.ts`）。
  - 禁止死指令 `"use client"` 与遗留目录 `components/monitor/`、`components/model-plaza/`、`hooks/`。
- **后端分层与纯净度护栏**（`backend/arch_guard_test.go`）：
  `storage/`（纯持久化） & `modelcatalog/`（纯领域算法，零 DB 依赖） & `config/`（唯一环境变量入口） → `sub2api/` & `newapiadmin/` & `connector/`（外部网关适配） → `controlplane/`（跨循环互斥与写库护栏） & `channel/` & `monitor/` & `dispatch/` & `security/` & `notify/` & `scheduler/` → `api/`（HTTP 路由与 `BackgroundRunner` 生命周期门面） → `appserver/` & `cmd/server/`。
  - 强制禁止 `storage/` / 领域包 / 网关包反向依赖 `backend/api` 或 `gin`。
  - 强制禁止 `backend/api` 与 `backend/sub2api` 直接读取 `os.Getenv` / `os.LookupEnv`（统一经 `backend/config` 读取）。
  - 对 `backend/api` 中的数据库直接依赖设置单向棘轮上限（`sql <= 34`, `gorm <= 23`, `pq <= 14`, `mysql == 0`），只降不升。

## 实例、渠道和号池

- `site` 表示独立实例，`pool` 表示上游号池。主站选择由每个浏览器标签页单独维护。Sub2API 主站的标识为 `main`，NewAPI 使用 `site:<id>`。写入时校验 `X-OPS-Instance` 与目标，主站临时不可用时保留所选实例。
- 前端统一通过 `entities/workspace/instance-gate.tsx`（`<InstanceGate>`）处理副站分流、隔离提示与主站未接入引导。
- `backend/api/pool_gateway.go` 将主站标识和销售对象编号组合成核账对象。`backend/api/instance_overview.go` 汇总已核收入，按 OPS 渠道和日期去重成本，保留待分配项。
- `backend/api/ohlao_supply_discovery.go` 复用上游目录生成差异预览。`ohlao_supply_enroll.go` 在外部变更前记录授权和操作状态。`newapi_supply.go` 负责 NewAPI 销售组、停用渠道和审批。Sub2API 使用账号导入与分组联动。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `cmd/server/` & `backend/appserver/` | 服务端入口与组合根：配置加载、数据库迁移、`BackgroundRunner` 后台任务编排与优雅停机收口 |
| `backend/config/` | 配置文件读写与全仓唯一的运行时环境变量解析入口（`env.go`） |
| `backend/storage/` | 纯 GORM 持久化层（PG 30s 超时防护 / SQLite WAL、日结冻结账本、充值台账与模型异动流水） |
| `backend/modelcatalog/` | 纯领域模型目录算法（无 DB/HTTP 依赖）：厂商推断、模型分类、计费口径识别与跨平台调价差分 |
| `backend/controlplane/` | 跨自治循环统一变更协调器（互斥锁、遥测统计、Sub2API 写库护栏与 `applying` 待核对冻结检查） |
| `backend/sub2api/` | 主站 PG 只读连接池、表结构内省缓存、错误类过滤 SQL、outbox 队列、热态 Redis 连接池与 `api`/`db` 双模式写适配器 |
| `backend/newapiadmin/` | NewAPI 副站 PG/MySQL 双驱动连接池与方言/DSN 解析网关（隔离 `mysql` 驱动依赖） |
| `backend/auth/` | 无状态 HMAC-SHA256 Token 鉴权与滑动窗口登录防爆破限流 |
| `backend/channel/` & `connector/` | 渠道领域服务（`service.go` / `credentials.go` / `operations.go`）与多平台上游协议适配 |
| `backend/dispatch/` | 自适应调度引擎（`service.go` 编排 / `evaluator.go` 纯决策 / `queries.go` 主站查询） |
| `backend/security/` | 8 维只读安全威胁雷达（按 `engine.go`、`detectors_ops.go`、`detectors_sub2_{infra,audit,funds}.go`、`detectors_ip.go`、`posture.go`、`glossary.go` 模块化拆分） |
| `backend/jobs/` & `scheduler/` & `monitor/` & `notify/` | 周期采集、次日 00:01 日结首采、9 类通道分级防抖通知、Cron 调度心跳与 CPU 资源守护 |
| `backend/api/` | Gin HTTP 路由、安全响应头、`BackgroundRunner` 门面与按域拆分的业务处理模块 |
| `frontend/lib/` | 底层共享能力：`api.ts`、`system-api.ts`、`query-engine.ts` + `queries/{channels,system,runtime,scheduler,accounting}.ts`、`demo-mock/`、`types/`、共享 hooks（`use-*.ts`） |
| `frontend/components/` | 通用基础 UI 原语（`ui/`）、图表（`charts/`）与外壳壳层（`shell/`、`app-shell.tsx`、`workspace-sidebar.tsx`） |
| `frontend/entities/` | 跨特性复用的领域展示块与闸门（`workspace/`、`platform/`、`accounting/`、`scheduler/`、`runtime/`、`channels/`） |
| `frontend/features/` | 强内聚业务域模块（`channels/`、`channel-keys/`、`dashboard/`、`ledger/`、`model-plaza/`、`operations/`、`pools/`、`pricing/`、`runtime/`、`scheduler/`、`security/`、`settings/`），各域自带独立 `api.ts` |
| `frontend/app/` & `frontend/src/` | 轻量路由壳、全局弹窗 Provider 与 SPA 入口（消费 `@ai-design-system/*` 令牌与组件，按路由按需分包） |
