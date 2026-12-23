# OPS 流程与规则

## 模型广场同步边界

按渠道比较前先检查采集完整性。发现分页未结束、业务失败、缺项或空列表时，该渠道本轮报错并保留上次目录，不产生上下架记录；其他渠道继续同步。完整非空列表允许正常缩减（同渠道同分组内偶发重复条目按幂等去重处理）。真实清空与临时空响应无法区分时需人工核实；没有分页或总数字段的静默截断仍无法识别。

本文件是当前实现的规则入口。公共机制只保留一个代码 owner，业务例外归对应流程。历史设计与验收从 Git 和发布记录追溯，不把退役方案继续列为运行规则。

## Runtime and pages

生产是一套 Go API/采集/调度进程，内嵌 React / TypeScript / Vite / Tailwind 前端。**PostgreSQL 18** 是生产默认推荐运行数据库（支持与 Sub2API 共用实例并使用独立库）；同时支持显式配置 `DATABASE_DRIVER=sqlite` 单文件轻量模式，供个人站长或纯上游监控快速免运维试用。Node 只参与构建与前端单测，Python 只用于显式本地校验、隐私审计与发布规划辅助（`scripts/release.py`）。

| 核心 | 工作台 / 智能调控 | `/`、`/autopilot` | 全局余额、官方状态与智能调控态势快览、急需处理告警中心、统一规则配置（倒挂止损+自动调价 / 健康调度 / 成本提权 / 容灾补位+按需AI顾问）、变动待办箱、分组利润容灾矩阵与三源审计回滚 | `frontend/app/page.tsx`、`autopilot-page.tsx` |
| 监控与调度 | 实时监控 | `/runtime`、`/runtime/alerts`、`/status` | 运行总览与异常热态页内切换（`RouteViewTabs`）、官方状态双轨对照、分组时段健康柱与心电图、错误指纹聚类与采集日志 | `frontend/app/runtime-page.tsx`、`runtime-alerts-page.tsx`、`group-status-page.tsx` |
| 监控与调度 | 分组运营 | `/scheduler`（含 `?tab=rates`） | 按分组管理账号启停、成本/倒挂内联标记、一键顺位锁定、单点风险筛选与倍率守卫对照（兼容 `/rates` → `/scheduler?tab=rates` 重定向） | `frontend/app/scheduler-page.tsx` |
| 监控与调度 | 安全防护 | `/security` | 8 维只读安全威胁雷达、可疑 IP 榜、资金/支付异动、白话百科与多渠道报警 | `frontend/app/security-page.tsx` |
| 渠道与倍率 | 渠道管理 | `/channels`、`/channels/key-hub`、`/channels/keys`、`/channels/models`、`/channels/pricing`、`/pools` | 渠道列表与动态、独立全网密钥资产池、单渠道密钥联动（兼容 `?view=inbox` → `/autopilot` 与 `?view=hub` → `/channels/key-hub`）、上游模型广场、实扣成本核验（区别于名义倍率守护）与自有号池总览 | `frontend/app/channels-page.tsx`、`key-hub-page.tsx`、`channel-keys-page.tsx`、`model-plaza-page.tsx`、`real-model-pricing-page.tsx`、`account-pools-page.tsx` |
| 经营与财务 | 经营分析 | `/analysis`、`/analysis/channels` | 多周期经营闭环（明确区分今日实时估值口径与历史日结账本口径）、三口径现金流、渠道毛利排行与 Excel 导出 | `frontend/app/analysis-page.tsx`、`analysis-channels-page.tsx` |
| 经营与财务 | 财务核账 | `/ledger`、`/ledger/subscriptions`、`/ledger/recharges`、`/ledger/recharges/events` | 历史日结确认（含原始差异对比与按需加载明细）、外购成本管理、套餐订阅账与统一充值台账（汇总/明细页内 `RouteViewTabs` 切换） | `frontend/app/ledger-history-page.tsx`、`subscription-ledger-page.tsx`、`recharge-ledger-view.tsx`、`recharge-events-page.tsx` |
| 全局配置 | 系统设置 | `/settings`（`/proxy-pools`、`/captcha`、`/notifications` 均收口至此） | 顶栏齿轮唯一视觉入口；桌面端采用左侧三组导航 Rail（系统运行 / 告警与风控 / 网络与数据，内置出站代理池与 Sub2API 网关底层调度参数）+ 唯一 `sticky` 吸底保存/应用操作栏 | `frontend/app/settings-page.tsx`、`proxy-pools-page.tsx` |

主工作区与辅助页均在单页常驻悬浮液态玻璃外壳中切换，同时对所有历史兼容路径（如 `/operations` → `/rates`、`/ledger/today` → `/analysis`、`/monitor/runtime` → `/runtime`）保留透明兼容路由。`app-shell.tsx` 持有外壳与独立内容滚动区，`ops-navigation.ts` 统一导航分组与位置标题，`workspace-sidebar.tsx` 持有左侧分组入口、折叠、GitHub 仓外链与版本作者徽章；`monitor-header.tsx` 保留实例切换、刷新、主题切换与添加站点操作。桌面导航可完全隐藏并记住选择，手机使用同一导航的抽屉。切页只替换内容，隐藏导航不触发采集或重新读取数据。前端业务面板与类型按域拆分为 `frontend/features/{operations,ledger,pools,scheduler,settings}/` 与 `frontend/lib/types/`（`api-types.ts` 保留全量 barrel 导出），按路由及重型设置弹窗（`Suspense` + `lazy`）按需加载独立 chunk。

视觉真实消费自研 MIT 开源设计系统 OHLao Craft UI **`@ai-design-system/{tokens,styles,effects,stream,react}@1.23.0`**（锁定 tgz 存于 `frontend/vendor/`）。全站默认启用 **`data-ui-design="liquid-glass"`** 与 **`glacier`（冰川青蓝）配色**，在 `globals.css` 导入 `layered.css` 并将 `--radius-lg`/`--radius-xl` 严格对齐 `--ui-panel-radius`、控件 `--radius`/`--radius-md` 对齐 `--ui-radius`，彻底消除上下圆角/直角混用的几何割裂。`theme-provider.tsx` 与顶栏「外观与主题」菜单支持 6 套 4 字视觉语言（液态玻璃 `liquid-glass` / 经典极简 `base` / 极简线框 `geist` / 轻盈层级 `astryx` / 柔光纸感 `soft` / 硬朗仪表 `industrial`）、6 套配色（冰川青蓝 / 黑金流光 / 中性墨黑 / 钴蓝 / 翡翠绿 / 暮紫）、4 套本地离线字体（极简现代 `geist` / 系统原生 `system` / 雅致衬线 `editorial` / 极客等宽 `mono`）、舒适/紧凑双信息密度、零闪屏明暗/主题切换（`withThemeTransition`）、全站静止自动隐藏双向滑条，以及桌面端无边框窗口拖拽与移动端 `100dvh` 安全区自适应；基础行为复用 `frontend/components/ui` 的 React/Radix 控件，新引导与降级模块（`OnboardingGuide`、`Sub2APIRequiredNotice`）直接消费 `@ai-design-system/react/core` 原语。

未接入 Sub2API 的新站或纯上游监控模式通过 `/api/system/capabilities` 自动识别能力边界：首页仅展示“开始使用 3 步引导”与上游渠道指标，禁用无效的 Sub2API 查询，动态调度、经营闭环、套餐账与账号池页面平滑展示 `Sub2APIRequiredNotice` 接入指南而不出现红框报错。

页面名称和实例范围只在常驻顶栏显示，正文从本页的子导航、筛选或内容开始，不重复标题和“当前实例”横条。全局设置使用“全局配置”范围标记，不显示无效的实例切换。核账筛选与刷新区按内容容器宽度自适应换行，不挤压时间选择器和操作按钮。

渠道卡片按实际可用宽度排列，统计区按卡片自身宽度切换两列/三列，不用窗口宽度推断侧栏内空间。金额完整展示并使用等宽数字，余额详情同时支持鼠标和键盘。表格只在自身容器内横向滚动，统一首尾留白、行高和金额字形。

首次读取显示与内容匹配的骨架和“—”，不把尚未读取冒充零值；刷新保留当前内容，操作反馈使用实际 `fetching` 状态。读取失败显示错误与重试，只有成功的空结果才显示空态。套餐账仅在已接入的主实例读取，不在副实例后台请求主站账目。

## Shared mechanisms

| 公共流程 | 唯一 owner | 接入入口与边界 |
| --- | --- | --- |
| 双轨库连接与外接池防护 | `backend/storage/storage.go`、`cmd/server/main.go`、`backend/sub2api/db.go` | 默认推荐 PostgreSQL（注入 30s `statement_timeout` 与 `idle_in_transaction_session_timeout` 并配置 `ConnMaxLifetime`/`ConnMaxIdleTime`）；显式允许 `DATABASE_DRIVER=sqlite`（WAL + busy_timeout）轻量单文件模式；外接 Sub2API/NewAPI 池按 DSN 健康复用并在停机时由 `api.CloseExternalDatabases` 关闭 |
| Sub2API 调度写适配器 | `backend/sub2api/writer.go` | 支持 `db`（事务 SQL + `scheduler_outbox`）与 `api`（Admin HTTP API）双模式写入。密钥池按账号版本条件更新模型增量并在同一事务通知 outbox；总写锁下 `model_mapping` 仅允许补入上游模型，`model_mapping_edit` 允许手动增删和改映射，均不放开整表替换或其他写入 |
| 全网密钥池模型编辑 | `backend/api/ohlao_key_hub_models.go`、`frontend/features/channel-keys/model-sync-dialog.tsx` | 单密钥入口按当前实例、渠道、密钥快照和账号凭据摘要限定范围，打开时只读现有配置。手动同步才查上游，批量入口与分组待办共用增量编辑器 |
| 安全头、登录防爆破与可信代理 | `backend/auth/ratelimit.go`、`backend/api/api.go`、`backend/api/auth.go`、`cmd/server/main.go` | 按客户端 IP 滑动窗口限制登录失败（10 分钟 10 次失败拦截返回 HTTP `429` + `Retry-After`，上限 `4096` 桶防内存膨胀）；`TrustedProxies` 未配置时默认仅信任回环与内网 CIDR 防止公网直连伪造 `X-Forwarded-For`；全局注入 `nosniff`/`SAMEORIGIN`/`Referrer-Policy` 及 10MB 请求体上限 |
| 安全威胁巡检与概览缓存 | `backend/security/engine.go`、`backend/api/ohlao_security.go` | 只读巡检 8 维威胁并支持多渠道冷却报警；单次批量查询 `information_schema.tables` + 5 分钟连接池级缓存；`/api/ohlao/security/overview` 提供 10s 短缓存与并发合并，并在 `ack`/手动扫描/保存策略时即时失效 |
| 统一通知策略与运维推送 | `backend/runtimeconfig/runtime.go` (`BuildNotifyPolicy`)、`backend/notify/` | 冷启动与配置热重载共用 `BuildNotifyPolicy`（含 `RateMarginInversionCooldown`、P0/P1/P2 分级、夜间免打扰 Quiet Hours、相关度降噪与 `PublicBaseURL` 深链注入）；Webhook 原生支持 `ops_bot` 与 JSON 转义 `custom_json` 模板 |
| 无人值守止损与全网密钥资产池 | `backend/api/ohlao_autopilot.go`、`backend/api/ohlao_key_hub.go`、`backend/api/ohlao_key_hub_models.go`、`backend/storage/autopilot.go` | 全网跨渠道上游 Key 快照与 Fail-Safe 删/增/改价 diff、折后净毛利止损与 Sub2API `accounts.rate_multiplier` 自动回写、实测暗涨熔断器、分组利润与多上游厂商容灾矩阵、预备池审批与 T1 自动补位、10 分钟爆炸半径熔断护栏、手动预览各账号 `/v1/models` 差异并勾选补入（保留旧模型、别名与通配规则）、一键采纳/一键回滚审计与晨/晚定时值班简报 |
| 上游分组自动接入 | `backend/api/ohlao_channel_group_sync.go`、`backend/storage/channel_group_sync.go`、`frontend/features/channel-keys/group-sync-dialog.tsx` | 每个渠道可配置一条分组自动接入策略（`enabled` + `observe/apply` 模式 + 分组正则 + 目标平台/BaseURL/本地分组/并发/优先级/Key 前缀）；按上游 API Key 分组与已接入账号匹配，只为缺少密钥的新分组创建上游密钥并接入 Sub2API；观察模式只写入预览结果，写入受 `SUB2API_SCHEDULER_WRITE_DISABLED` 总锁约束；已有密钥但未接入的分组会跳过并提示手动接入；单渠道互斥防重入，空分组与断库强制 fail-closed，随 10 分钟 autopilot 周期巡检也可在单渠道页手动预览/执行 |
rontend/features/channel-keys/group-sync-dialog.tsx\ | 每个渠道可配置一条分组自动接入策略（\enabled\ + \observe/apply\ 模式 + 分组正则 + 目标平台/BaseURL/本地分组/并发/优先级/Key 前缀）；按上游 API Key 分组与已接入账号匹配，只为缺少密钥的新分组创建上游密钥并接入 Sub2API；观察模式只写入预览结果，写入受 \SUB2API_SCHEDULER_WRITE_DISABLED\ 总锁约束；已有密钥但未接入的分组会跳过并提示手动接入；单渠道互斥防重入，随 10 分钟 autopilot 周期巡检也可在单渠道页手动预览/执行 |
| 内部屏蔽账号与多站隔离 | `backend/api/accounting_source.go`、`backend/config/config.go`、`backend/storage/owned_sites.go`、`backend/api/owned_site_newapi_snapshot.go` | `accounting.internalUserEmails` 与 `OHLAO_INTERNAL_USER_EMAILS` 联动排重统计并支持界面可视化热更新；`OwnedSite.site_role`（`site` / `pool`）严格隔离独立副站与接入号池；NewAPI 独立实例支持单站加密凭据（Admin HTTP API 读写 / 单站独立 PG 只读 DSN）与 `/pools` 渠道采集，并通过 5 分钟定时站点巡检维持状态新鲜 |
| 系统能力发现接口 | `backend/api/capabilities.go`、`frontend/lib/queries.ts` | `GET /api/system/capabilities` 输出 `app_title`、`version`、`database_driver`、`auth_enabled`、`sub2api_configured`、`sub2api_connected`、`sub2api_writer_mode` 及任务心跳，驱动前端按能力优雅降级 |
| 后台任务生命周期 | `backend/jobs/runner.go`、`cmd/server/main.go` | 统一周期任务注册、心跳观测与受控停止；停机按 `srv.Shutdown` → `jobRunner.Stop` → `sch.Stop` → `cpuGuard.Stop` → `apiDeps.WaitAsync` → `CloseExternalDatabases` → `sqlDB.Close` 顺序收口 |
| 运行热态聚合缓存 | `backend/api/ohlao_hot_state.go` | `loadOHLaoRuntimeHotState` 并发聚合查询并接入 8s TTL 本地缓存 + `singleflight` 合并防击穿，可选由 `jobs.Runner` 后台周期预热 |
| 业务 API 与采集分域 | `backend/api/ohlao_{routes,runtime,scheduler_control}.go`、`ohlao_business_{analysis,attribution,metrics}.go`、`ohlao_rate_{monitor,comparison}.go`、`owned_site_pool_{collectors,adapters}.go` | 按单一职责拆分为清晰模块化 Go 文件，消除超千行耦合文件 |
| 渠道连接准备 | `backend/channel/connection.go` 的 `PrepareConnector` | API、监控、使用记录、充值账单、成本历史共用 connector/凭据/HTTP/代理准备；不提前登录，可先检查能力 |
| 会话准备 | 同文件的 `PrepareSession` + `channel/session_control.go` | 渠道服务、余额/倍率、日统计复用会话和原退避；调用者仍持有超时与业务错误 |
| 渠道并发 | `backend/monitor/collection.go` 的 `RunChannelBatch` | 定时采集、手工全量同步、倍率 Key、充值成本回查、两种日统计共用实时并发配置；API 适配归 `backend/api/collection.go` |
| 自动渠道范围 | `storage.ChannelRepo.ListMonitorEnabled` 与业务范围筛选 | 自动余额/倍率、守护、日结、补采、累计成本回查只联系开启监控且在范围内的渠道 |
| 本地读取与采集分离 | `backend/api/ohlao_rate_monitor_async.go` | 按范围合并后台任务并受 `ShutdownCtx` 与 `asyncWG` 托管，先返回本地证据和任务状态，上游失败保留旧证据 |
| 前端公共读取 | `frontend/lib/queries.ts` 的 `useApi` | 同会话同 URL 合并在途请求；支持 `staleTimeMs` 分层刷新，准静态配置不随 30s tick 盲目轮询；范围/会话变化不显示上一范围数据；`loading` 表示首次等待，`fetching` 表示实际请求 |
| 常规轮询与聚焦节流 | `frontend/lib/refresh-context.tsx` | 全局 30 秒、隐藏页暂停全局轮询、切回聚焦/显隐切换至少 15 秒节流；倍率后台任务有可见页 1 秒状态跟进；账本保留原专用刷新，不额外叠加新定时器 |
| 运行配置 | `backend/config`、`runtimeconfig`、`scheduler` | 配置是频次与并发的事实源，支持标准开源环境变量 `APP_TITLE`、`OPS_GITHUB_TOKEN`、`OPS_AFFILIATE_TOKEN` 并向后兼容历史变量 |
| 自适应调度与 AI 顾问 | `backend/dispatch/service.go`、`backend/api/ohlao_adaptive.go`、`ohlao_ai_advisor.go` | 收敛为 `observe`（演练预览）/ `priority`（自动调权）/ `full`（调权+临停）三档，彻底退役 Shadow 影子重放；支持保守/平衡/激进预设、分组灰度生效、动态短窗、`half_open` 主动探活（默认关闭，`observe` 与非灰度分组严禁探测，内置 10 分钟账号冷却并跳过 404 模型不匹配误判；健康探活按账号 `credentials.model_mapping` 与近期调用自动选模，未解析模型则跳过不发空请求）、低余额前瞻降权、一键回滚人工基线、审计流水（`adaptive_dispatch_events`）及 AI 顾问默认仅按需诊断（`auto_schedule=false`）+ 单条建议一键采纳 |

并发上限按每轮任务生效，不宣称为整个进程的全局上限。取消停止排队，已开始的工作遵守同一 context；倍率和日统计回执保留未执行渠道的身份与取消错误。同类监控轮次互斥、同渠道采集锁和会话登录锁仍由原 owner 分别维护。

前端继续使用已有的 800ms 完成响应共享窗口，没有延长缓存或裁剪数据。倍率单选/多选共用 `/channels/rates` 批量读取；倍率守护页使用已有 `view=rates` 轻量路径；经营分析今日视图使用 `view=business` 轻量路径（跳过逐 Key 倍率明细），多周期分析与历史日结列表使用 `daily-accounting-closures?include_details=false` 仅返回日汇与 `channel_summary`，单日明细通过 `GET /ohlao/daily-accounting-closures/:id` 按需读取；渠道真实采购成本优先由渠道快照裁定，不再因订阅折算差额误标 `cost_disputed`；套餐账启用 30s 内存缓存并纳入 Sub2API 活跃 `user_subscriptions`；充值对账默认仅列活跃渠道（`include_archived=true` 可切回）并以 `-$0.50` 作为余额倒挂容差。

登录配置由 `config.AuthEnvironmentOverrides` 统一环境字段归属；启动和 `LoadRuntime` 热应用共用同一解析规则，未设置环境的字段继续采用文件值。设置页显示有效值并锁定环境控制项，不返回环境密码/签名密钥；保存只修改文件拥有的字段，不把环境值写回文件。`LoadFile` 仍供持久化编辑使用，其他调度/业务配置热应用优先级不变。解析或鉴权构建失败时保留当前登录服务，修正配置后可重新应用；环境未改变的有效会话不因热应用失效。

## Collection and accounting

真实入口为次日北京时间 00:01 日结首采、手工同步和核账页手动重采。`monitor` 采集，`scheduler` 定时触发，API 编排人工入口，`storage/accounting_collection.go` 判断昨日是否已有首采或确认账，`api/ohlao_daily_accounting*.go` 持有校验与确认规则。

| 状态转换 | 事实源及外部效果 | 失败、未知与恢复 |
| --- | --- | --- |
| 选择渠道 → 会话准备 → 联系上游 | 当前渠道配置、连接与会话 owner | 关闭监控不自动登录；单渠道失败不阻断其他渠道 |
| 逐页采集 → 立即保存 | `channel_usage_records`，唯一 `(channel_id, upstream_usage_id)` | 第二页失败保留第一页；重跑按 ID 去重，不声称支持上游没有的游标续传 |
| 明细/统计 → 校验 → 日账确认 | 原始快照、金额/条数、已确认日账 | 部分或失败不能自动确认为完整日；成功时事务创建缺失日账 |
| 首采成功/部分/失败 → 冻结 | 首次快照及状态永久保留 | 均不自动重试，重启不重新排队，历史缺口由人工决定 |
| 已冻结 → 人工重采 | 首次快照、核对账与最新重采分别保留 | 列表、趋势和渠道详情对照首次冻结账；完整重采可明确选择采用，版本和快照变化拒绝写入，不完整重采不能采用 |

仅日结 cron 采集昨日后冻结，默认 `0 1 0 * * *`，时区为 Asia/Shanghai。旧 `dailyReconcileCron` 配置仅保留读取兼容，不注册任务。常规余额轮采集今日 Sub2API 明细，不触发历史采集或日结。显式审计保留原完整审计链路。

操作者可从历史页手动重采。SSE 断开或超时保留已保存页和失败记录，不自动续采。旧 `next_retry_at` 和 `consecutive_failures` 数据库字段保留兼容，不参与调度。上游日统计失败时保留已有日成本及错误，不用不完整的今日计数快照替换历史成本。回执不确定时先读回账目和任务状态。

已保存记录不会因上游返回空列表或删除账单而删除。既未采到、上游又已删除的数据，仍需上游导出、已有备份或明确的人工对账；空响应不能证明历史消费为零。

## Guard and grouping

倍率扫描、规则判定与写入继续归 `backend/api/ohlao_rate_guard*.go`。共用连接/并发机制，不和账目确认混成一个流程。

| 状态 | 含义 | 证据、处理入口与后续 |
| --- | --- | --- |
| `unknown` | 没有有效扫描 | 显示无有效扫描；进入“动态调度”检查是否启用 |
| `healthy` | 本轮完成且覆盖正常 | 最近执行、覆盖率、实际 cron 推导的下轮计划 |
| `degraded` | 本轮执行，但渠道错误/关系未覆盖 | 分开展示运行状态、异常渠道和未覆盖数；详情显示错误、异常起点和最后成功；检查渠道打开原编辑器，倍率明细进入倍率守护页 |
| `partial` | 本轮未处理完 | 保留关系/旧暂停迁移进度与游标；下轮重新核验后续跑 |
| `failed` | 本轮执行失败 | 保留最近扫描，不借用旧轮次处理数量；进入实时监控查看错误，下轮按原规则重试 |
| `stale` | 已超过执行窗口 | 至少三分钟或实际 cron 下一次后两分钟仍未更新；进入实时监控核查，计划时间不冒充执行时间 |
| `disabled` | 写入关闭，仅观测 | 继续比较，不自动移除或恢复关系，保留明确提示 |

投影归 `api/ohlao_rate_guard_status.go`，只存一行最新快照，不新增无限历史表；并向后兼容输出 `inverted_accounts`、`unknown_breakdown`（5 类结构化归因：`channel_disabled`、`channel_fetch_error`、`no_channel_match`、`unmapped_key`、`missing_upstream_ratio`，五者之和等于 `unknown_relations`）与 `unknown_samples`（最多 30 条采样）。渠道错误复用现有诊断，恢复即清除。UI 归 `frontend/components/monitor/rate-guard-status.tsx`，展示倒挂账号、5 类归因计数、「检查渠道 / 管理渠道 Key」跳转与「应急放行倒挂来源」自动/手动开关（直接对接 `/ohlao/scheduler/adaptive`）。连续失败计数保留 API 兼容，不再混作醒目的执行失败次数；刷新失败保留旧快照并提示，刷新按钮只读，不触发守护写入。

## Retained exceptions

| 例外 | owner 与保留原因 | 不合并的边界 |
| --- | --- | --- |
| 人工渠道操作 | `channel.Service` 与各 API | 自动跳过关闭监控；显式登录测试/核对仍可选它，不自动重新启用监控 |
| 强制测试/未保存凭据 | `channel/session_control.go`、原登录测试入口 | 显式测试绕过退避，改凭据解除旧退避，取消不算失败；普通采集不强制登录 |
| 会话退避 | 会话 owner | 登录 1/2/4/8/15 分钟；历史日账失败仅由操作者手动重采 |
| 可选上游能力 | connector 与 `PrepareConnector` 调用者 | 不支持使用明细、充值账单、成本历史时先返回能力错误，不为了检查能力先登录 |
| 主站账号健康测试 | `api/ohlao_scheduler_health.go` | 对主站账号发送真实模型探测，保留每批最多四个及原请求超时；不是渠道登录采集，不套用渠道 worker 配置 |
| 上游数据口径 | NewAPI/Sub2API connector、核账服务 | 日汇总、原始明细、充值账单各用真实能力；钱包原始金额与归一成本分开，乘/除倍率和非北京时间重置不硬合并 |
| 保护和人工决定 | 守护/分组 owner | 人工暂停、永久豁免、未知倍率保护、特殊定价、旧暂停迁移和部分执行游标均保留；页面刷新不能修改它们 |
| 金钱与关系写入 | 兑换/充值 connector、分组事务 | 不加入通用 HTTP 自动重试；分组沿用操作 ID/事务回执；充值/兑换结果未知先查上游账单/余额，不能因页面超时重复提交 |
| 历史确认账 | 日结 owner | 首次冻结和已确认金额保留；重采单独留存，人工明确选择完整数据后才能替换核对账 |
| 外部只读站点依赖 | owned-site/只读数据源 | OPS 同机迁移不代表关联站点也迁移；只读外部数据源不是第二个 OPS 服务/库 |

新增例外应写在负责它的业务入口和此表，说明触发条件、事实源、责任人/下轮处理窗口和可达动作。不用一个通用重试器吞掉“未执行、已执行但回执未知、人工暂停、已确认”的区别。

## Retention and retirement

使用明细只在对应总账已确认后，按七天窗口、每日凌晨（`0 25 4 * * *`）清理。监控日志、调度审计流水、AI 顾问记录默认保留 14 天，余额与打码余额快照保留 30 天，通知与公告保留 30 天（`0` 表示永久保留），不等同于财务账本保留策略。

已归档历史日不会再被自动补采拉回。人工明确重采是例外，应带日期和核对目的，不加入常规全站扫描。

彻底退役 Shadow Mode 影子重放与孤儿统计表（历史配置 `mode: shadow` 自动降级为 `observe`）、遗留财务接口与表（`ohlao_ledger.go`、`ohlao_usage_ledger.go`、`usage-ledger/{capture,backfill,reconcile}`、`channel-cost-history/sync`、`ohlao_usage_ledger_adjustments` 及 7 个废弃前端视图），`v0.1.5` 全仓整理进一步清理 31 个零引用前端组件与重复 hooks、卸载 21 个未使用第三方 npm 依赖、清除孤立后台启动入口（`StartOHLaoAIAdvisor`、`StartOHLaoRuntimeHotStateCollector` 等）与历史一次性脚本 `bulk_close_daily_accounting.py`，清理重复连接初始化、手写 4/6/8 worker 循环、多选倍率逐渠道请求、旧版混用直角/圆角几何覆盖、以及与公开项目无关的私人部署硬编码。旧实现可从 Git 恢复；不删除渠道、凭据、账本、人工调整或恢复备份。

生产保留当前程序及一份可恢复回滚材料，数据库备份保留当前及上一份。应用回滚继续用当前 PostgreSQL，不把备份覆盖到已有新写入的库。`deploy/` 与 `scripts/test-release-deploy.py` 持有部署/失败回滚流程。

## Verification

公共机制验收覆盖真实 Service 会话复用/退避/凭据恢复、并发上限、关闭监控不登录、取消回执、日结失败恢复、按需 `include_details=false` 摘要与单日详情查询、充值对账活跃渠道默认过滤及合理差额不再误判 `cost_disputed`、登录 IP 限流防护和已确认历史保护。前端通过 `frontend/vitest.config.ts` 覆盖导航拆分、设计系统圆角 token 对齐、首页 3 步新手引导、倍率守护 5 类未知归因、多周期经营分析与按需号池折叠、充值对账 `-$0.50` 容差及优雅降级组件。

固定验收命令见 `README.md`、`.github/workflows/ci.yml` 与单入口脚本 `scripts/release.py`（`audit` 脱敏扫描；`verify` 依次执行 `audit`、`go vet`、`go test ./backend/... ./cmd/...`、`pnpm test`、`pnpm typecheck` 与 `pnpm build`）。CI 使用 PostgreSQL 18.4，`.github/workflows/publish-image.yml` 负责自动发布多架构 GHCR 容器镜像。
