# OPS

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release: v1.11.0](https://img.shields.io/badge/Release-v1.11.0-059669.svg)](https://github.com/margetrp-hub/ohlao-ops/releases/tag/v1.11.0)
![QQ交流群: 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

API 中转站全栈运维、**双轨成本核算**、价格风控、安全防护与无人值守调控工作台（MIT License）。采用 **Go 单体二进制内嵌 React 19 前端** 架构，运行期零 Node.js 依赖，通过多架构 Docker 镜像常驻后台，使用浏览器跨平台管理。

支持三种运行与搭配模式：
- **纯上游独立模式**（零网关依赖，SQLite / PostgreSQL）：多上游余额与消耗监测、模型广场跨站比价与异动追踪、全网密钥资产盘点、在线兑换卡密、代理池与打码调度、多渠道充值台账与告警推送。
- **单 NewAPI 独立主站 / 多实例管理模式**（零 Sub2API 依赖，免数据库 Admin API 或单站独立 PG）：把 NewAPI 同时纳管为**独立主/副站**、**上游渠道**或**号池节点**，兼容 NewAPI v0.x 与 v1.0+（JWT 自动续期 / 访问令牌），无 Sub2API 时自动切入主站视角，直接解锁 **运行总览、异常告警与渠道启停/测速/刷余额**、**24 时段渠道健康监控 + 官方状态双轨对照**、**经营总览/渠道毛利排行/历史日结 CSV 导出**、**全网密钥池与单渠道密钥管理**、**上游模型广场比价**、**充值台账** 与 **号池管理**（详见 [NewAPI 搭配指南](docs/newapi-integration.md)）。
- **Sub2API 深度联动模式**（只读主站库 + Admin API 写回）：完整解锁 **双轨成本核算与历史日结**、**上游倍率实扣抽样核验**、**倍率守护与自动调价保供**、**无人值守智能调控与一键回滚**、**自适应动态调度**、**24 时段心电图监控** 与 **8 维安全防护雷达**。

![OPS 液态玻璃 · 冰川工作台](docs/images/theme-liquid-glass.png)

---

## 核心功能全景

### 1. 成本核算与双轨经营财务（`/analysis`、`/analysis/channels`、`/ledger/*`）

中转站日常经营最难算清「账面赚了多少」与「口袋净剩多少」的差额。OPS 内置完整的 **消耗核算 × 现金收支** 双轨财务体系：

- **双轨经营总览（`/analysis`）**：
  - **消耗核算口径（Accrual / Usage）**：自动分离 **客户营业收入** 与 **管理员/内部自用消耗**（不把自用混入营收）；上游标称消耗按各渠道配置的 **真实充值折扣率** 折算为实际渠道成本，并叠加 **手动外购成本**，精确计算 `渠道毛利 = 客户收入 − 渠道成本`、`经营利润 = 客户收入 − 渠道成本 − 外购成本` 与真实毛利率（当某日上游成本未核定时，自动标示「预估毛利」并隐藏失真毛利率）。
  - **现金收支口径（Cashflow · 折后实付）**：入账侧按 **余额充值 / 订阅套餐** 汇总实收现金，并支持一键勾选或剥离 **在线支付 / CDK 兑换 / 管理员手动调账 / 赠金（含返现转入、满赠、优惠码）** 四类来源；出账侧按 `00:00` 边界累计充值差值统计 **上游折后实付充值**（自动显示折扣节省额与分渠道实付明细）与 **手动外购支出**，实时核出净现金流结余。
- **渠道毛利排行与归因核账（`/analysis/channels`）**：按渠道汇总活跃天数、请求量、客户收入、管理员内耗、上游折后成本、渠道毛利与毛利率，快速定位亏损/倒挂渠道；支持未归类上游账号手工归因、手动外购支出录入、月度调账隔离（`monthly_adjustment` 不污染日结）及单渠道人工对账确认。
- **历史日结与不可变账本（`/ledger`）**：
  - 北京时间次日 `00:01` 自动首采并冻结原始日结快照；手动重采单独留存并清晰标注「较原始」差额。
  - **防上游日志截断保护**：针对滚动清理日志的上游，若重采历史日成本骤降超 `10%` 且差额 `≥ $1`，自动拦截报错并保留本地冻结账本；残缺首采在完整重采成功后自动切换对账基准，支持人工最终确认与 **一键导出 Excel（`.xlsx`）**。
  - 采集链优先使用 Sub2API `/api/v1/usage/stats` 权威聚合统计，不支持时自动降级分页并具备断点续采、跳过在途临时单与 `HTTP 429` 退避能力。
- **套餐账与充值台账（`/ledger/subscriptions`、`/ledger/recharges`、`/ledger/recharges/events`）**：追踪 Sub2API 订阅订单实收与套餐用量流水；汇总各渠道期初/期末余额、期间充值增量与消耗勾稽；逐笔审计充值变动与修正事件。

### 2. 价格风控、无人值守智能调控与动态调度（`/channels/pricing`、`/rates/*`、`/autopilot`、`/scheduler`）

- **上游倍率实扣核验（`/channels/pricing`）**：剔除改价前旧账单，按每个上游分组最新倍率抽取近 50 次真实请求精确配对，分别保留上游原始实扣、标称倍率、充值折扣换算与本地折后成本；自动剥离按次生图计费，兼容 272K 长上下文与 Fast 阶梯波动，一眼揪出上游「暗涨 / 虚标」。
- **倍率守护（`/rates`）**：持续比对上下游折后成本与售卖倍率，倒挂来源可自动暂停或告警；提供 5 类未知归因、豁免规则与应急兜底开关。
- **自动调价保供（`/rates/auto-pricing`）**：主力低价号缺货时，按可用最低成本锚点自动跟随上游加价保供不断流，主力恢复后自动回落原价。
- **无人值守智能调控（`/autopilot`）**：
  - **变动待办箱**：统一归拢暗涨止损、优先级倒挂整组重排、贵杂号拖累、单点容灾、客户样本亏损与低毛利建议；支持一键采纳、一键忽略（5 秒撤销窗）与一键清理。
  - **分组利润容灾矩阵 & 预备池补位**：可视化各分组盈利与多供应商冗余状态，经核准的预备池密钥支持 T1 自动补位。
  - **安全护栏与一键回滚**：新装默认关闭自动执行；写入前先持久化原状态并走事务 Outbox，配备 10 分钟爆炸半径熔断、分组编排锁、手工操作保护及全量执行审计回滚（详见 [执行边界](docs/sub2api-integration.md)）。
- **动态调度与 AI 顾问（`/scheduler`）**：支持分组级 `Observe` / `Priority` / `Full` 三档切换、去重可用额度统计、调度事件回滚与 AI 策略顾问。

### 3. 上游渠道、模型广场比价与全网密钥资产池（`/channels/*`）

- **多上游连接器与渠道管理（`/channels`）**：原生适配 **NewAPI / OneAPI 系、Sub2API、微象** 上游；统一配置渠道充值折扣率、自动同步余额/倍率/公告、在线兑换卡密（含只读 Key 自解释引导与 `401` 续期重试），并集成出站代理池与 4 家验证码打码平台（**2Captcha / CapSolver / Anti-Captcha / YesCaptcha**）。
- **上游模型广场（`/channels/models`）**：跨渠道大小写不敏感聚合比价，按分组倍率与渠道折扣折算实价并标出全网最低价与价差倍数；自动拉取主站基准官价尺，偏离官价整格标红并标注偏差倍数，兼容 **峰谷官价**（如 DeepSeek 高低峰）与国产模型 **1:1 人民币直标 / 美元汇率折算** 口径；提供 **72 小时异动颜色追踪**（涨价/降价/新增/配置变更/下架）与 14 天变更流水，并支持采集完整性保护防止误报下架。
- **全网密钥池与单渠道密钥（`/channels/key-hub`、`/channels/keys`）**：跨渠道统一盘点全部上游 Key，基于明文/掩码唯一指纹自动关联 Sub2API 账号与已绑分组；支持新建上游密钥一键推送至 Sub2API、批量改组/停启用/3 选 1 安全联动删除、低价未接入发现与失效密钥清理。

### 4. 实时运行监控、安全防护与多通道通知（`/runtime/*`、`/status`、`/pools`、`/security`、`/settings`）

- **实时运行监控与号池（`/runtime`、`/runtime/alerts`、`/status`、`/pools`）**：展示 QPS / TPS / Token / 请求与缓存分布、延迟 P50 & P90 分位条与抖动比、错误指纹聚类与热态账号追踪；`/status` 提供 **24 时段分组健康柱 + 吐字/首字心电图 + 轻量协议指纹摘要**，联动 **OpenAI / Anthropic / Google 官方状态页** 双轨对照（官方波动时防误杀上游）；`/pools` 纳管 CPA / Codex2API 开源号池。
- **实时安全防护与威胁响应中心（`/security`）**：默认统计 **近 24 小时**（可切 `15m / 1h / 6h`），每 2 分钟执行 8 维只读巡检（服务器异常 / DDoS / 字典爆破 / 批量注册 / 资金异动 / 支付回调 / Key 盗刷复用 / 高危管理审计）。具备实盘降噪校准（豁免正常高频付费用户、窗口缩放与峰值流速门控、拆分登录密码与 Token 刷新、排除 Cloudflare 边缘 IP 并按 `/24` 归并）、证据化可疑 IP 归因、可信 IP/CIDR 白名单、状态机防刷屏通知、Nginx 一键封禁片段及内置新手白话状态码百科。
- **7 类通知通道与值班简报**：支持 **Telegram、飞书、钉钉、企业微信、Server酱³、邮件（SMTP）、自定义 Webhook**，内置 P0/P1/P2 分级路由、夜间免打扰（Quiet Hours）、晨/晚定时值班简报与通知深链直达卡片。
- **多实例隔离与高效交互**：支持主/副站多实例切换、代理池与系统配置备份恢复；全站支持 `Ctrl/⌘+K` 命令面板、`/` 聚焦搜索、`G+*` 弦键导航、`?` 快捷键速查，以及 6 套视觉语言、独立配色与 `13px~19px` 字号无级滑块。

---

## 导航路由速查

| 模块 | 路由 | 核心能力 |
| --- | --- | --- |
| **工作台** | `/` | 全局态势、今日盈亏快览、官方状态与急需处理告警 |
| **智能调控** | `/autopilot` | 无人值守变动待办箱、分组利润容灾矩阵与一键回滚 |
| **运行总览** | `/runtime` | 流量与延迟分位、Sub2API 热态或 NewAPI 独立实例监控与渠道操作 |
| **异常告警** | `/runtime/alerts` | 错误指纹聚类、热态账号追踪 / NewAPI 异常日志与停用渠道恢复 |
| **状态与号池** | `/status`<br>`/pools` | 24 时段分组心电图与官方状态双轨对照；CPA / Codex2API / NewAPI 号池总账 |
| **调度与安全** | `/scheduler`<br>`/security` | Observe / Priority / Full 自适应调度与 AI 顾问；8 维只读安全雷达与可疑 IP 归因 |
| **渠道与密钥** | `/channels`<br>`/channels/key-hub`<br>`/channels/keys` | 上游接入与折扣配置、全网密钥资产池、单渠道密钥创建与跨站同步 |
| **比价与核验** | `/channels/models`<br>`/channels/pricing` | 上游模型广场官价对照与 72h 异动追踪；实扣倍率抽样核验防暗涨 |
| **倍率与调价** | `/rates`<br>`/rates/auto-pricing` | 倍率守护防倒挂、未知归因与豁免、缺号自动调价保供 |
| **经营分析** | `/analysis`<br>`/analysis/channels` | 消耗核算 × 折后现金流双轨总览、分渠道毛利排行与归因对账 |
| **财务核账** | `/ledger`<br>`/ledger/subscriptions` | 不可变历史日结与 Excel 导出；Sub2API 订阅套餐流水与用量账本 |
| **充值台账** | `/ledger/recharges`<br>`/ledger/recharges/events` | 活跃渠道充值余额勾稽（支持 Sub2API 与 NewAPI）及逐笔变动审计 |
| **系统设置** | `/settings` | 账号安全、同步调度、出站代理池、7 类告警通道、打码凭据与备份恢复 |

---

## NewAPI / Sub2API 搭配方案

OPS 支持单独搭配 NewAPI、单独搭配 Sub2API，或将两者组成 **「Sub2API 主站 + NewAPI 副站 / 多家 NewAPI 上游」** 混合架构：

| 搭配方式 | 接入入口 | 推荐凭据 | 解锁能力 |
| --- | --- | --- | --- |
| **NewAPI 作为上游渠道** | `/channels` → 新增渠道<br>或顶栏「一键接入」 | 账密（支持 v1.0 JWT 自动续期）、访问令牌或 `sk-` Key-Only | 余额/日结/充值账本、分组倍率与模型广场比价、密钥池 USD 额度统一管理与 `sk-` 跨站关联 |
| **NewAPI 作为独立主/副站** | 顶栏「添加站点」→ 类型选 `NewAPI` | **Admin API**（推荐，免数据库）<br>或单站独立 PG 只读 DSN | 无 Sub2API 时自动作为默认主站；解锁 `/runtime` 实时看板、`/runtime/alerts` 异常与停用告警、`/status` 24 时段状态与官方对照、`/analysis` + `/analysis/channels` + `/ledger` 经营与日结、渠道启停/测速/刷余额 |
| **NewAPI / One-API 号池** | `/pools` → 接入号池 | Admin API（User ID + Token 或管理员账密） | 渠道池可用率、余额、延迟与自动禁用状态采集，支持按 `billing_urls` 与主站扣费核账 |

> **典型推荐组合**：
> 1. **仅使用 NewAPI**：部署 OPS（SQLite 或 PostgreSQL）→ 顶栏添加自建 NewAPI 为「独立实例（Admin API 模式）」管渠道与监控 → 在 `/channels` 录入外部上游做比价、密钥池与余额告警。
> 2. **Sub2API 主站 + NewAPI 副站 / 上游**：OPS 连接主站 Sub2API 开启完整经营财务、倍率守护与智能调控，同时通过顶栏实例选择器独立查看与操作 NewAPI 副站，并在 `/channels` 统一纳管 NewAPI 上游的密钥、充值账本与模型广场比价。
>
> 完整配置步骤、NewAPI v0.x vs v1.0+ 鉴权差异与权限范围见 **[NewAPI 搭配指南](docs/newapi-integration.md)**。

---

## 界面预览（脱敏实机截图）

### 1. 上游倍率核验小卡片（`/channels/pricing`）
剔除改价前旧账单，按每个上游分组最新倍率抽取近 50 次请求精确配对核验，区分 Token 倍率与按次生图，兼顾 272K/Fast 阶梯计费容差：

![上游倍率核验小卡片](docs/images/upstream-pricing-cards.png)

### 2. 曜石黑金暗色主题 & 运行总览（`/runtime`）
顶栏支持 **液态玻璃（默认） / Base / Geist / Astryx / Industrial / Editorial** 与四套配色切换：

![曜石黑金 · 运行总览](docs/images/theme-black-gold.png)

### 3. 核心业务视图一览
| 安全防护中心 (`/security`) | 智能调度中心 (`/scheduler`) | 24 时段分组监控 (`/status`) |
| :---: | :---: | :---: |
| ![安全防护](docs/images/security-shield.png) | ![智能调度](docs/images/scheduler.png) | ![分组监控](docs/images/group-status.png) |

| 经营与双轨核账 (`/analysis`) | 系统设置 (`/settings`) | — |
| :---: | :---: | --- |
| ![经营分析](docs/images/analysis.png) | ![系统设置](docs/images/settings.png) | 浏览器跨平台访问，后台持续监测 |

---

## 快速开始

### Docker 服务端部署（默认端口 `8418`）

| 场景 | 命令 | 适用说明 |
| --- | --- | --- |
| **SQLite 极速试用** | `docker compose -f docker-compose.sqlite.yml up -d` | 纯上游监控，零外部数据库依赖 |
| **PostgreSQL 独立部署** | `docker compose up -d` | 自带 PostgreSQL 18，适合长期运行或跨机连 Sub2API |
| **Sub2API 同机共享** | `docker compose -f deploy/docker-compose.sub2api-shared.yml up -d` | 内网零公网暴露直连同机 Sub2API（推荐） |

> 首次部署先执行 `cp .env.example .env` 修改 `APP_SECRET`、`ADMIN_PASSWORD` 与 `OPS_DATABASE_PASSWORD`。
> 预构建多架构镜像 `docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.11.0`。如需 `/ops/` 子路径挂载，在 `.env` 添加 `OPS_BASE_PATH=/ops` 并参考 [反向代理模板](docs/reverse-proxy.md)。
> 从 v1.7.5 起停止维护和分发桌面客户端。关闭浏览器不影响服务端监测；生产推荐 PostgreSQL。

---

## 本地校验

```bash
# 全量门禁：隐私审计 + Go 静态检查/测试 + 前端 Vitest/Typecheck/Build
python scripts/release.py verify
```

---

## 文档与版本记录

- 详细文档：[快速开始](docs/quickstart.md) · [NewAPI 搭配指南](docs/newapi-integration.md) · [Sub2API 联动教程](docs/sub2api-integration.md) · [反向代理与子路径](docs/reverse-proxy.md) · [系统架构](docs/architecture.md) · [部署说明](deploy/README.md) · [模块约定](DESIGN.md) · [安全报告](SECURITY.md)

<details>
<summary>历史版本更新记录（v1.1.0 ~ v1.11.0）</summary>

- **v1.11.0** 单 NewAPI、单 Sub2API 及双主站按实例管理货源与上游号池。新增分站核账、存量货源发现、模型覆盖和保守毛利校验。NewAPI 支持复用或创建停用渠道、撤回备用和独立审批放量。详见[接入指南](docs/newapi-integration.md)。
- **v1.10.1** 安全防护中心降噪与精准归因升级：① **在线充值 `PAY-*` 兑换码误报消除**：排除 `redeem_codes` 中由 Sub2API 在线支付回调自动写入且可与 `payment_orders` 同用户 `COMPLETED/PAID/REFUNDED` 订单（含金额与赠金上限）交叉核验通过的 `PAY-*` 正常充值入账记录，避免大额在线充值被误报为「高额兑换码变动」；若存在无匹配已完成订单或金额不符的孤立 `PAY-*` 记录则升级为高危告警（`unmatched_payment_redeem`），并修正大额订单说明文案中的订单号格式。② **陌生 IP 关联 `audit_logs` 与已禁用账号状态**：关联 `audit_logs` 历史成功登录以区分活跃老客户与陌生 IP（活跃老客户 `<60/min` 失效 Key 重试归类为 `old_client_retry` 不拉响爆破告警，`≥60/min` 标记为 `old_client_burst` 慎封提示并展示绿色「关联活跃用户」徽标；已禁用/已删除账号绝不参与豁免）；登录爆破联动 `users.status` 与软删除状态，非管理员禁用/删除账号降级为 `info` 并弱化徽标；放宽 UA 采集长度（`64 → 160`）并收紧浏览器 UA 疑似撞破判定（`≥12 且 >2×成功`）以减少正常用户重复登录误报。

- **v1.10.0** NewAPI 全栈闭环与单 NewAPI 独立主站模式上线：① **NewAPI v1.0 协议与上游连接器闭环**：完整适配 NewAPI v1.0 JWT 登录与 `/api/user/auth/refresh` 无感续期、统一按 `quota_per_unit` 换算 USD 额度语义、归一化 `sk-` 裸/掩码密钥匹配、补齐充值账本（`/api/log/self?type=1`）与消费明细采集及日结防清零/防截断保护；修复 Key-Only 费率与用量采集、`/api/token/search` 按名检索、状态切换走 `?status_only=true` 及局部编辑防丢字段，并修复模型广场负数内置 `vendor_id`、`cache_ratio` 与 `auto` 分组说明解析。② **自建 NewAPI 多实例隔离与读写闭环**：单站独立加密凭据支持**免数据库 Admin API 模式**（访问令牌 / 管理员账密自动续期）与**单站独立 PG 只读 DSN**，彻底解决多实例串库；新增测试连接、渠道一键启停（兼容 v1.0 `POST /api/channel/{id}/status` 与 v0.x）、测速、刷新余额、`/runtime/alerts` 专属异常与停用渠道恢复视图、`/pools` NewAPI 渠道号池采集及 5 分钟后台定时站点巡检。③ **单 NewAPI 独立主站全功能工作台**：无 Sub2API 时自动识别并切入主 NewAPI 实例，解除 `/channels/keys`、`/channels/key-hub`、`/ledger/recharges*`、`/pools` 四个通用页硬拦截；新增 `/analysis` 经营总览、`/analysis/channels` 渠道毛利排行（自动剥离管理员自用并关联 OPS 上游折扣率）、`/ledger` 自然日日结与 CSV 导出，以及 `/status` 24 时段渠道健康柱 / 延迟 / 吐字 TPS 与 OpenAI / Anthropic / Google 官方状态双轨对照。④ **文档与仓库排版升级**：重构 `README.md` 导航路由速查为防折行 3 列布局，并新增 NewAPI / Sub2API 搭配方案与完整指南 [docs/newapi-integration.md](docs/newapi-integration.md)。

- **v1.9.3** 安全防护中心升级：抓出真实撞库目标账号与客户端证据、自动聚合并降噪不存在默认邮箱盲扫、支持 7 天 / 30 天长窗口：① **精准还原「撞什么、撞哪个账号」**：从 `audit_logs.request_body` 提取登录目标邮箱并联动 `users` 表判定真实站内账号（含 User ID / 角色 / 是否撞破成功）或不存在默认邮箱，同步采集命中路径与客户端 UA，并在告警卡与可疑 IP 榜直显目标账号、来源 IP、UA 及一键复制 `/24` 聚合 Nginx 封禁规则；② **消除盲扫默认邮箱刷屏**：将多代理 IP 盲扫 `admin@sub2api.local` 等不存在邮箱自动聚合成单条「提示」总览卡，仅在命中站内真实账号（尤其是管理员账号或出现失败后成功登录疑似撞破）时才按目标账号拉响高危/严重告警；③ **放长监控时间窗口至 `7d / 30d`**：新增「7 天 / 30 天」长周期视角，同步完成多表阈值长窗口校准（批量注册、人工调账、Key 多网段复用与支付取消刷单）及长周期查询超时/缓存优化，并修复 `occurrence_count` 在旧事件无新增命中时仍随巡检递增的问题。

- **v1.9.2** 安全防护雷达默认 24 小时与实盘流量降噪校准、`AI-Design-System v1.23.0` 升级：① **全链路默认 24 小时窗口**：后端解析、定时巡检与前端安全页/工作台默认切换为 `24h`（保留 `15m / 1h / 6h` 按需切换）；② **实盘样本降噪校准**：移除正常高频业务调用入榜/标高危逻辑并对老客户偶发低占比错误增加良性豁免，消除正常付费用户误报；按统计窗口弹性缩放阈值并引入峰值流速门控（区分真实 DDoS / 高频 Key 字典爆破与低速匀速脚本重试）；拆分 `auth.login` 登录密码爆破与 `auth.token.refresh` 过期标签页刷新并统一撞库归因与短时阈值文案；Key 多 IP 复用自动排除 Cloudflare 边缘 IP 并按 `/24`（IPv6 `/48`）归并；低速旧分组探测、日常人工调账与已平息超 2 小时的历史瞬时告警均做降噪分级；③ **外观组件升级**：升级 `@ai-design-system/*` 至 `v1.23.0`，适配外观选择器与主题预览。

- **v1.9.1** 开源品牌与脱敏收口、安全可疑 IP 精准归因、模型广场采集完整性保护：① **安全防护可疑 IP 证据化精准归因**：拆分 `invalid_api_key` / `api_key_disabled` / `api_key_required` 三类拒绝原因，叠加 `ops_ingress_reject_aggregates` 单分钟真实峰值/活跃分钟桶/路径族、近 30 天 `usage_logs` 历史正常调用及可选 `ops_error_logs` Key 前缀/已删 Key 归属，彻底替换模糊猜测文案，精准区分「老客户端失效 Key 重试」「已停用 Key 持续调用」「无鉴权裸请求」「失效 Key 匀速重试（陌生 IP）」与「高频 Key 爆破/字典扫描」，并按真实爆发速率分级；② **模型广场采集完整性保护（吸收 PR #12 核心改进）**：在 NewAPI / Sub2API / 微象连接器补齐分页截断、业务失败（NewAPI `success:false`、Sub2API 缺 `code`）与空条目信号检测，采集不完整时保留上次目录避免误报下架，同时兼容空分组与重复条目幂等去重；③ **开源命名统一为 `OPS` 与隐私审计加固**：默认应用标题、导出文件名、默认密钥前缀、操作审计与文档统一收口为 `OPS`（100% 兼容历史路由、表名与已暂停账号前缀），移除源码默认个人邮箱兜底与测试夹具真实站点名，并在 `scripts/release.py audit` 新增个人邮箱与本地路径防泄漏检查。

- **v1.9.0** 全栈压实收口大版本——模型广场峰谷官价精准化、侧边栏方案 B 整合、全站 KPI 联动、数据库索引/增量写/清理闭环与批量采集可靠性全面升级：① **上游模型广场精准度与闭环**：主站官价尺支持多档合法标准价（修复 DeepSeek 高低峰 2/8 vs 1/4 误标红，改标蓝绿「峰谷官价」并正常折算倍率）；拦截单边缺输出价（`stdOut=0`）虚低倍率篡夺最低价；修复命名空间厂商前缀剥离（`MiniMaxAI/MiniMax-M2.5`、`Qwen/Qwen3-14B` 统一聚合与对齐官价）；增加空返回不清空历史基线保护、`:free` 免费模型保护、按次/微象统一币种比价、NewAPI 补全倍率/缓存价变更检测、端点排序防抖与 72h 异动去闪断；支持 `EventModelCatalogDrift` 涨价/下架通知闭环。② **侧边栏压实与全站交互收口**：渠道管理子菜单由 7 项整合为 4 项（渠道列表 / 密钥管理 / 上游模型广场 / 倍率与调价），配对页面顶部增加统一 `RouteViewTabs` 双视图切换且 100% 兼容旧 URL 与 `Ctrl+K`；修复模型广场→密钥池深链多词 AND 搜索、安全页 `/settings?tab=upstream` 直达、倍率弹窗实时刷新、操作列宽度溢出、404 兜底路由、前端 10 处空值防白屏、键盘无障碍与长文本 Tooltip；为订阅账、状态监控、倍率核验、渠道毛利、充值账本、自动调价、号池、历史日结、经营分析等全站页面补齐 `KpiMetricCard` 点击联动。③ **后端稳定性、口径与解耦**：修复 3 处必现 JSON `null` 切片与 `ohlao_runtime.go` 克隆；修复每月 1 日历史日结混入 `monthly_adjustment`、折扣渠道误报倒挂、热态监控错误率分母可超 100%；统一兼容 `SUB2API_ADMIN_URL` / `SUB2API_ADMIN_BASE_URL` 并补齐生产编排模板；解耦 `autopilotMutationMu` 持锁外网 HTTP（消除 10 分钟巡检阻塞手工点待办/调价）。④ **报错降噪、并发采集与数据库层压实**：建立结构化 `ErrorKind`（`404 Model plaza is not enabled` / 无公告 / 微象等预期不支持优雅降级 + 24h 负缓存，不再刷 WARN 和假黄条；Cloudflare WAF 403 与只读 Key 403 不再误触发重登和付费打码）；新增 `EventLoginFailed` 冷却与瞬时故障连续 2 次升级缓冲；新增代理 LRU 池化 Transport、按 Host 并发限流、全连接器 429 `Retry-After` 与瞬时 GET 重试、45s `singleflight` 渠道密钥共享缓存与模型广场/历史成本并发采集；数据库补齐 15+ 高频复合索引、模型广场增量 Diff 写、KeyHub 单事务批量 Upsert、`Channels.Delete` 全表级联清理、6 张无上限运营表定时分批清理及 SQLite PRAGMA / `wal_checkpoint` / `incremental_vacuum` 维护。

- **v1.8.11** 修复「经营总览」零点空数组崩溃、上游模型广场按钮样式丢失与 KPI 指标卡全线可点击联动：① **修复 `/analysis` `Cannot read properties of null (reading 'length')` 崩溃**：`cloneOHLaoCashflowSnapshot` 与分组状态缓存克隆改用既有 `cloneSliceNonNil`，修复 Go `append([]T(nil), emptySlice...)` 在跨零点无充值时将空切片变为 `nil`（JSON `null`）的缺陷；同步在 `analysis-page.tsx`、`todayMargin`、模型广场与智能调控页面补齐前端空数组防御；② **修复 `Button asChild` 导航按钮样式丢失**：抽离共享 `RouterSafeLink`（`forwardRef` + 完整透传 `className` / `...props` + `withAppBase` 子路径前缀），替换上游模型广场与智能调控的局部封装，彻底修复「全网密钥池 / 倍率守护 / 倍率核验」按钮无边框、图标文字换行问题；③ **KPI 指标卡全线支持点击联动**：升级 `KpiMetricCard` 支持 `onClick` / `active` / 键盘与无障碍按钮语义，在上游模型广场（6 张）、全网密钥池（6 张，新增 `linked` 筛选）与智能调控（6 张）全部接入一键切换视图或精准筛选联动。

- **v1.8.10** 校正「上游模型广场」（`/channels/models`）核心计价展示与官价对照体系：① **主显上游标准价、未单标显「默认官价」**：不再把分组倍率与模型基准价混乘遮盖原价，明确展示每条报价的上游标准每百万价（未单独标价的上游显「默认官价」并按 `1.0×` 官价直接参与等效倍率排序）；② **对接主站基准官价尺 + 偏离官价自动标红**：自动拉取并缓存主站 Sub2API `/api/v1/model-plaza` 作为权威基准官价（未上架模型兜底多渠道共识与官方价），凡上游标准价与基准官价不一致的一律整格标红并标注偏差倍数（如 `高于官价 +33.3%`、`高于官价 4.00×`、`低于官价 0.50×`），同时自动换算「折合官价倍率 = 分组倍率 × 标准价系数」，并新增顶部「偏离官价」KPI 与一键筛选；③ **国产模型换算口径识别**：自动区分国产模型（DeepSeek / Kimi / GLM / MiniMax / Qwen / 豆包等）主流 **1:1 人民币直标** 与 **美元汇率折算（÷7）** 口径，避免将 1:1 国模按美元官价误标红，同时精准标红非 1:1 汇率折算与半价/翻倍标价。

- **v1.8.9** 重构升级「上游模型广场」（`/channels/models`）为跨渠道聚合比价、异动追踪与密钥池联动工作台：① **跨渠道聚合比价与折后实价**：默认按模型大小写不敏感聚合（线上 1,525 条报价收敛至 ~333 个模型），点击展开各渠道×分组比价子表并按折后单价自动排序标出「最低价」与跨渠道价差倍数；修正 Sub2API 分组倍率（`rate_multiplier` / 独立生图与视频倍率）与渠道折扣率折算，同时启动自动幂等推断与回填历史厂商（彻底修复厂商为 0）；② **颜色区分的异动追踪**：新增 72 小时高亮保留与 14 天变更流水表（`upstream_model_changes`），对每次抓取发现的涨价（红）、降价（绿）、新增（蓝）、配置变更（琥珀）与已下架（灰红删除线）以左色条与语义徽章清晰标注；③ **站内深度联动与全自有组件重构**：实时关联全网密钥池快照与 Sub2API 接入状态（已接入账号数 / 预备池 / 健康态 / 最优价未接入机会），支持一键深链跳转单渠道密钥（自动定位渠道并筛选分组）、全网密钥池与上游倍率核验；全面改用 `PageHeader`、`KpiMetricCard`、`Segmented`、`Select`、`SearchInput`、`Table`、`DataPagination`、`CopyButton`、`EmptyState` 与 `usePageCommands` 设计系统组件。

- **v1.8.8** 合入上游模型广场与微象（未象AI）连接器（PR #5）并全面降噪升级智能调控（`/autopilot`）：① **模型广场统一抓取与微象连接器**：新增 `/channels/models` 模型广场页与小时级自动抓取（支持 NewAPI `/api/pricing`、Sub2API `/api/v1/model-plaza` 及微象开放 API），补齐跨 PostgreSQL 大小写不敏感检索、调度器停机定时器清理、渠道重名 409 防护与暗色主题适配；② **智能调控 6 项降噪与分组编排锁**：优先级倒挂由逐账号裂变改为「1 组 1 条」按成本分梯队整组重排与整组回滚（修正反向标题、尊重同价并列轮询与相对顺序，支持分组级「锁定/解锁编排」）；双向排他隔离 `image`/`kiro`/`cursor`/`aws` 专有模态，杜绝生图 Key 错配对话组备胎或套利；过滤无活跃账号且近 7 天无流量的空壳/测试分组；常态无备胎单点上游回归「分组体检矩阵」不再在待办箱常驻刷屏，并修正无执行动作项按钮语义；豁免已排低优先级且不亏本的异构兜底号免受贵杂号误报；为客户样本亏损/低毛利增加最小金额门槛（亏损 `≥ ¥0.35` / 低毛利扣费 `≥ ¥1.00`）并在巡检时即时自愈消解过期旧待办。

- **v1.8.7** 增强历史日账防上游日志截断保护与对账基准逻辑：① 当上游（如滚动清理 3 天日志的 Sub2API）返回的历史日成本骤降超过 10% 且差额 ≥ $1 时自动拦截报错并保留本地既有冻结记录，防止被截断数据覆写；② 历史日账列表在首采 `partial`/`failed` 残缺且最新重采 `success` 完整（且成本未低于残缺首采）时，自动以完整重采为对账基准并显示「补采已一致」；同时将残缺首采覆盖按钮文案改为「用残缺首采覆盖」并加强风险提示，避免误操作。

- **v1.8.6** 修复现金流折后实付支出与 Sub2API 日结补采限流：① 现金流改用 `00:00` 边界累计充值差值（并防御跨源降级跳变），避免跨零点 `00:01` 采样把前一天充值错算进今天；刷新余额时直接复用 `/api/v1/auth/me` 的 `total_recharged` 零请求自动同步累计充值；增删手动外购支出与同步充值账即时清理现金流缓存；前端「折后实付支出」副文明确展示「上游充值 + 手动支出」与分渠道明细悬停提示。② Sub2API 日结与开日采集改为单次 `/api/v1/usage/stats` 权威统计优先（仅在不支持或非 429 失败时降级分页，并保留既有日成本防清零保护），避免高流量小分页站触发 HTTP 429 限流；放宽 `< $0.01` 探活尾数的零消费拦截误报。

- **v1.8.3** 修复容器部署下 OPS 登录限速和审计把反代源 IP 记为 Docker 网关的问题：留空 `server.trustedProxies` 时自动信任容器默认网关，仍默认信任回环；显式配置的行为不变。启动日志会打印实际生效的可信代理列表。

- **v1.8.2** 安全可疑 IP 增加细化状态（失效 Key 重试、旧分组/非法模型探测、混合探测、高频 API 调用、OPS 登录爆破等）和更准确的中文说明，并展示废弃分组/非法模型计数；余额不足提醒改为状态迁移通知；日结采集报错中文化，不完整重采支持人工最终确认，重算弹窗明确「最终确认」入口；智能调控顶部增加一键清理。

- **v1.8.1** 修复样本毛利建议迁移到稳定 `margin_family` 对象键后，旧格式 pending 与新待办并存造成重复的问题；巡检时自动清理同对象的旧格式条目。

- **v1.8.0** 安全防护改为状态机（open / acknowledged / resolved + 自动恢复），只在新建、升级或复发时通知，同一持续事件不再反复推送；无效/停用 Key 重试降级为 warning，Key 多 IP 阈值提高到 8 并叠加请求量；Telegram 通知改纯文本，修复 Markdown 解析导致的 400；智能调控待办箱新增「一键清理」并在 24 小时内静默，样本毛利建议按对象稳定去重；历史日账「差额」方向改为当前−原始，统一标注为「较原始」。

- **v1.7.9** 日结仅在北京时间次日 00:01 首采，停止余额巡检、历史补采队列和重启后的自动重采。列表、趋势和渠道详情统一对照冻结原始账，手动重采单独留存，采集不完整禁止采用。上游统计失败保留已有日成本，防止不完整余额快照制造差额。

- **v1.7.8** 智能调控把客户样本亏损、低毛利和上游涨价拆分为单独提示，样本提示不再触发账号或分组写入；使用实际客户样本扩大有效观察量，并降低微小差额导致的噪音。同步按真实近期用量核算 NewAPI 与 Sub2API 样本成本。
- **v1.7.7** 经营分析根据核算状态显示预估毛利，成本未核定时隐藏毛利率，已确认日结保留账本数据；优化窄屏收支金额排版，避免高精度数字重叠。外观设置将视觉语言与配色独立选择，明暗继续由顶栏按钮控制，整套预设仍会应用完整组合，恢复默认不再改变明暗；增强液态玻璃层次及外观选择、顶栏切换的轻量反馈，并尊重减少动态效果与透明度的系统偏好。
- **v1.7.6**：按渠道和上游分组 ID 同步改名，修复零倍率和局部列表触发移除告警的问题，自动结案已恢复的在用分组告警。管理员用量包含订阅消耗，客户营业收入单独核算。修正待办、简报、当日倍率变化和有效订阅总数。

- **v1.7.5**：集中修复智能调控和上游倍率核验：关闭或 Observe 模式继续生成建议，自动写入统一受执行闸门控制；修正充值折扣成本、账单配对和暗涨熔断证据；组内写入采用事务与 outbox，操作前记录意图，未知结果冻结同轮后续自动写入；加固 Key 清单完整性、手工暂停/换 Key/分组锁保护，并合入软删除分组查询修复。停止维护桌面客户端，移除启动器、窗口桥接、退出接口和桌面打包流水线，统一采用服务端常驻与浏览器访问。完整边界见 [Sub2API 接入说明](docs/sub2api-integration.md)。

- **v1.7.4**：Sub2API v2.4.x 在线兑换兼容性与自解释错误引导升级：① **Personal API Key 只读拒绝自解释**：识别 Sub2API 返回 `403 Personal API key does not permit write operations` 与仅普通 API Key 模式，转为清晰中文指引并在兑换弹窗告警框内直接提供「去编辑渠道凭据」直达按钮（同时把报错区与底部操作按钮视觉隔开）；② **Sub2API v2.4.x 协议兼容与 401 自动续期重试**：兑换请求补充标准网页端头（`X-User-UI-Request`、`Accept-Language`、`Origin`/`Referer`）、兼容 `bonus` / `subsite_bonus` 赠金券返回与 `detail`/`reason` 错误字段，仅在真 `401` 会话过期时自动刷新令牌重试一次（不对 `403` 权限拒绝触发无效重登）；③ **脱敏失败日志**：`POST /api/channels/:id/redeem` 失败时写入脱敏结构化日志（绝不记录兑换码明文），便于线上排障。

- **v1.7.0**：全站九大交互体验哲学全面升级（自解释、渐进式披露、空间连续性、键盘优先与指令化、乐观更新、撤销优于确认、边缘状态打磨、上下文感知、意图驱动）：① **键盘优先与指令化**：新增全站键盘导航层（`/` 一键聚焦当前页搜索框并显示自解释 `/` 徽章、`G`+`H/A/K/C/R/S/,` 弦键全站极速直达与底部浮动提示、`R` 刷新当前视图）；全局命令面板升级支持多词模糊分词搜索、最近使用记录、快捷键回显与 `page-context-actions` 上下文专属指令注册；② **上下文感知与意图驱动**：智能调控、全网密钥池与单渠道密钥按页面自动注入专属 `Ctrl/⌘+K` 操作，命令面板新增「处理 P0 紧急止损」「排查单点容灾」「寻找低价替补密钥」「清理失效密钥」「排查官方故障」「核对今日盈亏」等自然运维意图任务；工作台态势条 P0 / 失效 / 低价全面升级为可点击意图直达胶囊并透传 URL 预筛参数；③ **乐观更新与撤销优于确认**：全网密钥池预备池切换与智能调控采纳/回滚全部 0ms 乐观响应（失败精准还原）并在 Toast 内嵌即时「撤销 / 一键回滚」按钮；忽略待办升级为「5 秒撤销窗延迟提交」，取消破坏性二次确认弹窗打断；④ **自解释、渐进式披露、空间连续性与边缘状态打磨**：智能调控护栏条随开关/模式动态呈现白话行为边界与未保存提醒、待办项支持默认两行极简与按需展开目标详情、密钥池健康态胶囊补齐自解释语义提示；封装原生 `startViewTransition` 渐进增强工具（含减弱动效豁免与无障碍焦点路由）；新增全站断网/恢复感知条、错误态一键复制排查详情及多列表空结果态一键重置筛选。

- **v1.6.3**：全站数据列表字号提档与固定比例列宽重构（消除宽屏中间大片留空与右侧操作列裁切）：① **基础表格组件提档**：升级 [table.tsx](frontend/components/ui/table.tsx) 表头为 `h-10 / 0.8125rem`、单元格默认 `py-2.5 / text-sm`（14px 随全局字号滑块弹性缩放），全面清除各核心列表中的 `10px/11px` 细小字号，统一「主文 14px + 辅助信息/胶囊 12px」清晰层次；② **全站 15 处核心数据列表升级 `table-fixed` + 科学 `<colgroup>` 比例约束**：重点重构全网密钥池 (`/channels/key-hub`)、单渠道密钥 (`/channels/keys`)、智能调控待办与分组体检矩阵 (`/autopilot`)、渠道毛利排行 (`/analysis/channels`)、自动调价 (`/rates/auto-pricing`)、套餐账 (`/ledger/subscriptions`)、充值汇总与明细 (`/ledger/recharges`)、运行总览分组表 (`/runtime`)、历史日结对账表 (`/ledger`)、动态调度/AI 建议与倍率守护详情表，杜绝长描述撑爆列表把右侧操作列挤出屏幕，同时彻底消灭左对齐弹性列与右对齐数值列之间的宽屏大段空白。

- **v1.6.2**：长列表瘦身与一键明暗切换体验升级：① **智能调控 (`/autopilot`) 三页签聚焦 + 分页**：将「变动待办箱」「分组体检矩阵」「执行审计与回滚」收口为同一工作区卡片内的三态 Segmented 页签，告别生产多待办/多分组下的数屏超长纵向堆叠；待办箱新增按类型筛选（暗涨止损 / 单点风险 / 优先级倒挂 / 贵杂号拖累）、关键词搜索与默认 8 条/页标准分页，矩阵与审计均配标准分页及通知深链自动跳页定位；② **全网密钥池 (`/channels/key-hub`) 标准分页**：接入 `DataPagination`（默认 15 把/页，支持 15/30/50 切换），全网数十上百把密钥同样一屏稳健浏览；③ **顶栏一键深浅色切换小图标**：在顶栏右上角新增太阳/月亮快捷图标，一键零闪屏切换明暗模式，无需每次展开完整外观设置面板。

- **v1.6.1**：系统设置与主导航入口去重收口：① 侧边栏回归简洁 4 大核心分组（`核心`、`监控与调度`、`渠道与倍率`、`经营与财务`），消除与顶栏齿轮「系统设置」及代理池的重复入口，恢复首屏一屏完整展示；② 将「代理池管理」正式内嵌纳入系统设置左侧 Rail「网络与数据」分组（`/proxy-pools` 透明重定向至 `/settings?tab=proxy-pools`），并移除多余外链框；③ 系统设置收口为全页唯一一套 `sticky` 吸底保存/应用操作条（预留右下角防遮挡净空），消除页头与底部双套按钮重复及顶栏 Tooltip 遮挡。

- **v1.6.0**：无人值守止损「智能调控」× 全网密钥资产池 × 官方状态双轨对照与分组心电图 × 全站 UI 架构与体验细节重塑：① **独立「智能调控 (`/autopilot`)」与全网密钥资产池 (`/channels/key-hub`)**：新增跨渠道上游 Key 统一盘点、Fail-Safe 删/增/改价 Diff、折后净毛利止损与 Sub2API `accounts.rate_multiplier` 回写、实测暗涨熔断器、分组利润与多上游厂商容灾体检矩阵、预备池审批与 T1 自动补位、10 分钟爆炸半径熔断护栏、全站 `/v1/models` 同步、一键采纳与一键回滚审计，并对历史 `?view=inbox`/`?view=hub` 链接保持透明兼容重定向；② **智能分级决策推送**：新增 P0/P1/P2 三级告警路由、夜间免打扰窗口（Quiet Hours）、相关度降噪、可点击深链直达卡片及晨/晚定时值班简报；③ **官方状态双轨对照与分组实时心电图**：新增 OpenAI / Anthropic / Google 官方状态页安全外联同步与「官方状态异常防误杀保护」，`/status` 分组卡片支持「健康柱 / 吐字心电 / 首字心电」三态切换及分组级轻量协议指纹摘要；④ **全站 UI 主次重心与极致微细节升级**：首页接入「官方状态 × 智能调控 × 密钥池」决策条；系统设置升级为桌面端左侧三组导航 Rail + 页头/底部防遮挡操作栏 + `Ctrl/⌘+S` 快捷保存与「保存 → 应用生效」主色接力；`/rates/auto-pricing` 翻转主表置顶、`/ledger/subscriptions` 三表收拢为 Segmented 聚焦切换、`/proxy-pools` 补齐 3 格态势汇总；落地全站数字框防滚轮误改、OS 自适应快捷键提示、面包屑回跳、侧栏待办角标与折叠记忆、通知深链自动滚动定位高亮、密钥池多维排序与切页平滑过渡。

- **v1.5.4**：全站 9 项全局统一化收口（刷新穿透、路由同源、交互原语与主题令牌闭环）：① **全局刷新穿透与真实反馈**：[refresh-context.tsx](frontend/lib/refresh-context.tsx) 新增 `ManualRefreshTickContext` 区分后台轮询与主动刷新，[queries.ts](frontend/lib/queries.ts) 令顶栏点击全局刷新穿透 `staleTimeMs` 冷却，[monitor-header.tsx](frontend/components/monitor/monitor-header.tsx) 顶栏刷新接入 `useManualRefresh` 消除假 800ms 动画；② **`?force=1` 缓存穿透全对齐与刷新反馈拉齐**：后端 [ohlao_runtime.go](backend/api/ohlao_runtime.go) `serveOHLaoGroupStatuses` 补齐 `isRuntimeForceRefresh(c)` 穿透，前端为 `useOHLaoSecurityOverview`、`useOHLaoGroupStatuses`、`useOHLaoBillingSummary` 接入 `useForceRefetch`，全站局部手动刷新补齐 `successMessage` 与真实 `fetching` 状态并淘汰 `usePanelAutoRefresh` 假 1200ms 动画；③ **路由单一事实源与共享原语**：[ops-navigation.ts](frontend/lib/ops-navigation.ts) 导出 `workspaceRouteCommands` 驱动 `Ctrl+K` 命令面板并修复顶栏 `document.title` 子页标题；全站复制按钮统一收口至 `<CopyButton />`，新增 [use-auto-refresh-interval.ts](frontend/lib/use-auto-refresh-interval.ts) 与 [state-feedback.tsx](frontend/components/ui/state-feedback.tsx)（`PageLoading` / `EmptyState` / `ErrorAlert`），收口全站存储至 `safeStorage*`；④ **主题圆角与图表语义色彻底闭环**：在 [globals.css](frontend/app/globals.css) 映射 `--radius-2xl/3xl` 并清零全站 20 处硬编码大圆角及 `runtime-charts.tsx` 9 处硬编码色盘。

- **v1.5.3**：修复全站手动刷新反馈与全局 Toast 定位：① **真实异步刷新与 `/runtime` 缓存穿透**：升级 [queries.ts](frontend/lib/queries.ts) `useApi` 的 `refetch()` 返回真正等待请求完成的 `Promise<void>`，并为 `useOHLaoRuntimeSnapshot` 与 `useOHLaoRuntimeHotState` 接入 `?force=1` 强制刷新穿透后端 `ohlaoRuntimeCache` 缓存；同步补齐 [runtime-page.tsx](frontend/app/runtime-page.tsx)、[scheduler-page.tsx](frontend/app/scheduler-page.tsx) 与 [settings-page.tsx](frontend/app/settings-page.tsx) 的异步 `await` 等待、按钮「刷新中」防连点与成功/失败反馈；② **顶部居中自动消失 Toast**：将 [sonner.tsx](frontend/components/ui/sonner.tsx) 统一定位到顶部正中（`position="top-center"`、`offset.top=68`、`duration=2500`、`visibleToasts=3`），彻底避免覆盖右上角操作按钮导致鼠标悬停卡住不消失。

- **v1.5.2**：全站 UI 质感、物理微交互与桌面/移动端体验升级：① **轻量双弹簧物理滑块**：抽取 `@ai-design-system` 双弹簧物理跟踪引擎（[ui-motion.ts](frontend/lib/ui-motion.ts)），全面赋能 `Segmented` 与 `TabsList`（含键盘 `ArrowLeft/ArrowRight/Home/End` 同步跟随及窄屏折行自适应）；② **共享原语与交互细节**：新增 `<CopyButton />`（点击切换绿色勾选反馈并接入密钥行内复制）、升级 `SearchInput`（聚焦高亮 + 一键清空 `×` + `Esc` 清空）、补齐按钮 `cursor-pointer` / `touch-action: manipulation` / `text-wrap: balance`、支持键盘滚动表格与吸顶表头、新增 KPI 状态顶部微光；③ **壳层、命令面板与业务精修**：滚动下滑自动增强顶栏景深并浮现「回到顶部」胶囊、新增 `?` 快捷键速查弹窗、`Ctrl+K` 命令面板补齐 `/channels/keys` 与渠道直达及 `<mark>` 高亮、密钥管理批量操作栏吸顶并支持 `Esc` 取消勾选、登录页渐变光晕与错误告警强化；④ **两轮内部浏览器实机排查收口**：修复顶栏实例选择器重叠裁切、外观面板透明穿底、安全中心渲染期报错及双 `×` 重复、代理池空态文字裁切、硬朗主题开关/徽章锐角化、快捷切换主题 `AbortError` 及移动端卡片头对齐。

- **v1.5.1**：消除侧边栏与顶栏版本号胶囊重复展示：将版本号展示与「点击检测更新」操作收敛至侧边栏品牌区单点（顶栏仅在检测到新版本更新时渲染「新版本 vX.Y.Z」提示胶囊）。

- **v1.5.0**：全站 UI 一致性、公共原语、实例隔离与前后端模块化全面重构：① **全站一致性与视觉收敛**：调整 `Sonner` Toast 顶栏安全避让（`offset.top=72`），将经营分析（`/analysis`）与倍率守护（`/rates`）散落底部的状态重试条统一收口至 `<PageHeader />` 右侧 `status` 与 `onRefresh`；将 `Dialog`/`AlertDialog`/`Popover`/`Select`/图表 Tooltip 圆角统一至主题令牌（`--ui-panel-radius` / `--ui-radius`），消除全站数十处硬编码浅色底块并补齐暗黑语义色，修复 `KpiMetricCard` 与统计卡片 `py-0` 留白叠加问题；② **前端公共原语与纯工具沉淀**：抽离 `PageHeader`、`Segmented`、`SearchInput`、`DataPagination`、`RefreshActionButton`、`KpiMetricCard` 6 大无状态原语，沉淀 `clipboard`、`form-parsers`、`date`、`useManualRefresh`、`useQuery`/`useManualQuery` 公共底座，局部刷新与局部自动刷新彻底解除对全局 `refresh()` 的冗余联动；③ **主副站与 Sub2API 双重实例隔离**：在 `OpsWorkspaceProvider` 单点校验非法实例 ID 回退，为所有主站专属域（`/rates`、`/rates/auto-pricing`、`/channels/keys`、`/channels/pricing`、`/status`、`/pools`、`/scheduler`、`/security`）补齐 `<InstanceDataNotice />` 与 `<Sub2APIRequiredNotice />` 双闸门及全套 `enabled` 查询门控，副站模式零误请求；④ **前后端契约加固与模块化拆解**：后端统一 `auto-pricing/run`、`group-status` 与 `refresh-balance/refresh-rates/test` 的错误与解包契约，补全 `SUB2API_SCHEDULER_WRITE_DISABLED` 全写接口 `403` 只读锁并拆分 `ohlao_routes.go` / `ohlao_sub2_runtime.go` / `ohlao_shared_types.go` / `ohlao_cache_invalidation.go`；前端按 `features/*` 域内模块拆分大页面，消除跨域耦合。

- **v1.4.2**：新增「密钥管理」批量勾选与全站背景统一：① 移除 `.ops-shell` 上的 5 组径向渐变，将其与 `.ops-workspace-scroll` 统一收敛为实心 `var(--background)`，保留独立合成滚动层与零 `Paint` 爆炸性能的同时彻底消除顶栏下方双色接缝与页面底色不一致；② `/channels/keys` 列表新增左侧全选/多选 Checkbox 列及条件浮现「批量操作条」，支持批量追加/移出/替换我方 Sub2API 分组（含跨平台隔离与 409 冲突重试）、批量发送到 Sub2API、批量启用/停用上游密钥及批量 3 选 1 安全联动删除。

- **v1.4.1**：优化「渠道管理 → 密钥管理」（`/channels/keys`）界面与 Sub2API 已绑分组加载：① 修复 `loadChannelKeyAccountRows` SQL 4 列拼串与 `splitGroupRates` `SplitN(..., 3)` 冲突导致我方 Sub2API 已绑分组丢失的问题；② 重塑工作台为极简清爽的 7 列标准列表（脱离挤压页头、去嵌套卡片与冗余胶囊、合并状态圆点、独立右对齐上游倍率列、修正「无限额度」显示）。

- **v1.4.0**：新增「渠道管理 → 密钥管理」独立宽屏工作台（`/channels/keys`）：① 支持单渠道全部上游密钥一览与实时上游分组倍率/描述展示，点击「同步上游倍率」即时刷新；② 基于明文/掩码精确匹配引擎自动关联我方 Sub2API 账号及已绑分组，提供 Popover 多选快速勾选/取消我方分组（经 Admin API 即时生效并支持混合渠道 409 二次确认）；③ 支持「新建上游密钥并一键发送到 Sub2API」（兼容 NewAPI 建 Key 后自动补查 ID + Reveal + `sk-` 归一化、按渠道历史同平台自动继承 `base_url`/并发/优先级，同步失败时保留上游密钥支持行内补录重试）；④ 支持删除已绑定密钥时 3 选 1 安全联动（默认「停用我方账号并移出分组 + 删除上游密钥」，可选联动删除我方账号或仅删上游密钥）。

- **v1.3.10**：上游掩码 Key 明文解析缓存与掩码指纹匹配：① 针对上游 `/api/v1/keys` 列表返回的掩码/空白密钥，新增按需调 `/api/v1/keys/{id}` 自动解析并结合双态 TTL 缓存（6h 正缓存 / 30m 负缓存）与 Probe-First 短路防风暴机制；② 为只提供单向哈希 `key_masked` + `key_prefix` 的新版 Sub2API 站点补齐前缀+后缀唯一指纹（及同名消歧）匹配，彻底消除倍率守护 `unmapped_key` 与缺失 `base_url` 下的 `no_channel_match` 盲区。

- **v1.3.9**：浏览器资源占用与滚动帧率专项优化：① 修复 `.ops-workspace-scroll` 透明背景导致退化为整屏非合成重绘滚动层的根因（改用不透明底色 `--background` 并显式开启 `will-change: scroll-position`，消除滚动时每帧全屏 `Paint` 与数十倍 `RasterTask` 爆炸）；② 收敛 `liquid-glass` / `black-gold` 大半径盒阴影并将告警/预警顶部微光条与状态圆点微光收敛为静态高亮（清零后台无限空转动画）；③ 为首页与只读聚合接口（`balance-trend`、`cost-trend`、`rate-changes`、`announcements`、`notifications/logs`、`security/overview` 等）补齐按变更频率分级的 `staleTimeMs` 短缓存，并移除 `/runtime` 定时器对全局 `refresh()` 的冗余调用。

- **v1.3.8**：前端全链路流畅度重构与 GPU 合成管线减负：① 节流 `ThemeTokens` 滚动监听写入避免滚动帧每帧触发 DOM attribute 突变与重计算；② 优化 `liquid-glass` 壳层与滚动区合成性能（移除常驻侧栏/顶栏与图表 Tooltip/粘性表头的 `backdrop-filter`，恢复卡片不透明表面启用浏览器遮挡剔除，移除全局 `optimizeLegibility` 慢路径，添加 `.ops-workspace-scroll` `contain: layout paint` 与 `.ops-cv-card` `content-visibility: auto`，收束正常态呼吸动画为静态顶光棱线）；③ 拆分 `RefreshTickContext` 与 `RefreshTriggerContext` 消除 30 秒定时刷新对纯触发组件的重渲染，取消侧栏间隔 200ms 连续 reflow 并提升 `TooltipProvider` 至应用根部；④ 优化 `/status` 分组状态监控页（消除冗余 `/api/ohlao/runtime?window=1h` 全量请求、以带缓存纯数字格式化替代 1,248 次/帧 `toLocaleTimeString`、拆出独立 `GroupTimelineBars` 隔离 24 根健康柱 Hover 状态、`memo` 化卡片并缓存全站 `Intl` 格式化器与 `useOHLaoSchedulerAccounts` 10s 短缓存）。

- **v1.3.7**：修复折叠侧边栏（`collapsible="icon"`）导航按钮图标未居中及文字占位偏左问题（隐藏折叠态文本标签、零 padding/gap 并与顶部 `OPS` 标志 34px 居中对齐），同时移除主内容区 `1600px` 最大宽度限制使宽屏布局与顶栏全宽对齐。

- **v1.3.6**：移除 iOS / iPadOS 手机端 PWA 适配（清理 `site.webmanifest`、`apple-icon.png`、`icon-192.png`、`icon-512.png` 及对应 HTML meta/link）与 Windows `.cmd` 便携启动脚本打包，简化桌面端发行产物与文档结构。

- **v1.3.5**：全仓库深度安全/性能/稳定性复查加固与安全中心可信 IP 白名单：① **安全防护中心可信 IP / CIDR 白名单**：`SecurityPolicy` 新增 `trusted_ips` 配置（同步支持 `OPS_SECURITY_TRUSTED_IPS` 环境变量与本机环回地址默认放行），安全扫描自动豁免白名单单 IP 与网段；「可疑来源 IP 榜」支持一键「加入白名单 / 移出白名单」，策略弹窗支持批量维护；② **全仓前端崩溃清零、草稿保护与底座加固**：修复 NewAPI 空值时间戳 `RangeError`、保护调度与自动调价 4 个配置面板编辑态草稿不被后台刷新覆盖、修复 `localStorage` 非数组与导出按钮判空，补齐 `AbortController` 取消与折叠号池总账按需挂载；修复并发 `401` token 快照防误杀新登录、跨标签登出缓存同步、`useOHLaoRateMonitor` 轮询停摆、`UiAppearancePicker` 按需懒加载剔除首屏预加载，以及 `globals.css` `@layer` 级联保护折叠侧栏与黑金阴影；③ **后端核心引擎、查询批处理与桌面端锁**：修复 `fail(nil)` panic 风险、全量清零调度/日结/倍率监控/渠道别名/AI 顾问剩余 `null` 切片、为订阅账本与异步倍率任务加装 TTL 与容量淘汰、使用批量窗口查询消除充值台账与验证码列表 N+1；修复热重载停机未停新 `Scheduler`、调度跨库半成功丢失基线、`notify` 连接池复用与 URL 校验、`storage` 原子 Upsert 与 `cmd/desktop` OS 级单实例文件锁。

- **v1.3.4**：全局字体清晰度重构、异常页空值修复、倍率卡片重设计与全链路 5 项复查加固：① **异常与热态页零崩溃加固**：修复 `cloneOHLaoRuntimeSnapshot` 与 `cloneHotStateSnapshot` 对长度 0 非 nil 切片复制退化为 `nil`（JSON `null`）导致的 `Cannot read properties of null (reading 'length')` 崩溃，并在前端数组消费点补齐空值防御；② **导航排版与 Windows 中文字体优化**：移除破坏 Windows 微软雅黑中等字重的 `font-synthesis-weight: none`，仅对暗色模式应用细化抗锯齿，提升左侧一/二级导航字号、对比度与间距，并统一侧栏折叠态图标激活高亮边框与正方居中对齐；③ **倍率监控等高重设计与克制状态灯**：采用 4 列等高三段式卡片布局，去除正常卡满屏荧光绿顶光，仅保留启用倒挂与未匹配卡的克制语义高亮；④ **字体包体瘦身与弹性缩放**：通过 `fonts.css` 仅打包核心拉丁可变字体（11 份 `.woff2` 精简为 2 份）并将全仓 495 处硬编码 `px` 字号转为随 `13px~19px` 滑块缩放的 `rem`；⑤ **5 项深层隐患收敛**：精确收口 `loadOHLaoTraffic` 双区间时间索引、`singleflight` 取消隔离与状态缓存清理逻辑。

- **v1.3.3**：全栈深度性能优化与工程可靠性加固：① **Sub2API 只读查询与运行时并发加速**：将 `loadOHLaoTraffic` 19 个标量子查询重构为 2 条条件聚合查询、`loadOHLaoAccountPool` 合并为单次扫描、`ohlaoRuntime` 子加载器改为上限 4 有界并发并引入 3 秒短 TTL 缓存与按参数隔离的 `singleflight`（支持 `force=1`/`refresh=1` 绕过），同步为集团运行态、经营流水、资金概览与真实倍率预加载补齐并发查询与防击穿保护，连接池升级为 `MaxOpenConns=10 / MaxIdleConns=4`；② **HTTP 传输压缩、协商缓存与生命周期加固**：新增智能 Gzip 中间件（`sync.Pool` + `BestSpeed`、`>=1KB` 阈值、SSE/流式/`HEAD`/`204`/`304`/已编码响应严格豁免），为 SPA `index.html` 增加按子路径前缀缓存与弱 `ETag`/`304` 协商缓存，统一池化外呼 HTTP 客户端（`MaxIdleConns=64`、`MaxIdleConnsPerHost=12`）与响应读取上限，优化渠道列表批量 Session 查询消除 N+1，并收紧异步任务边界（`launchAsync`）与外部通知超时控制；③ **前端运行时与包体瘦身**：接入 Auth Token 内存镜像与跨标签同步、修复 `useApi` 陈旧闭包冗余渲染、`RefreshProvider` 后台标签页休眠与切回补偿、独立拆分 `vendor-design-system` chunk、将渠道/调度等重型二级弹窗及非默认策略面板改造为 `React.lazy` 按需加载并扩展 `React.memo` 与无障碍细节校验。

- **v1.3.2**：将顶栏外观设置全面重构为可视化小卡片 + 左右滑动字号选择器，并同步沉淀为设计库 `@ai-design-system/* v1.6.1`（`AI-Design-System` Vue + React 双端标准组件 `UiAppearancePicker`）：点击即现明暗迷你窗口卡、精选主题玻璃/黑金/深海特色微缩卡、双色色票卡、6 套差异化视觉语言材质微缩卡、舒适/紧凑密度图卡、字体风格排版标本卡，以及支持 `13px~19px` 连续步进拖动 / `A-`/`A+` / 快捷刻度与实时预览的左右字号滑动条（向下兼容历史 `sm/md/lg/xl` 与紧凑模式偏好）。

- **v1.3.1**：新增 4 档全站字体大小预设（较小 `14px` / 标准 `16px` / 偏大 `17px` / 大号 `18px`）并将外观设置重构为 7 项悬停展开二级子菜单；彻底解除紧凑模式（`compact`）对 `16px` 标准字号的 CSS 优先级强制压制（保留老紧凑用户初次温和兼容），为二级子菜单补齐 Radix `Portal` 脱离裁剪与碰撞边界保护、消除双 `ml-auto` 挤偏排版，在 `index.html` 首屏防闪烁脚本同步恢复字体与字号避免刷新跳字，并将左侧导航菜单字号与高度转为 `rem` 随全局字号同步缩放。

- **v1.3.0**：全站宽屏留白治理与高密度布局重构：为工作区容器设置 `1600px` 合理宽屏内容上限避免超宽屏摊大饼；重构实时监控页（`/runtime`），将顶部 4 卡与 `平均 QPS`/`平均 TPS`/`窗口 Token`/`账号切换` 合并为一体化 8 格紧凑 KPI 栏，在调用构成与请求/缓存分布图例内嵌彩色占比微进度条，将延迟分位对比改造成高密度横向 P50/P90 分位条（附尾差与 P90/P50 抖动比），将运行资源收紧为单行 4 格紧凑排布，并将「分组运行态」默认升级为 4 列高密度卡片矩阵（附「卡片/表格」切换与表格流量热度条、右对齐定宽数值列）；同步收紧全站其余业务页（模型真实倍率、自动调价、账号池、渠道收益、充值台账、订阅台账、安全中心、调度与代理池）的 KPI 卡片空白与表格列间空白走廊。

- **v1.2.9**：全栈前端性能专项优化：将三色呼吸灯改造为纯 GPU 合成层动画（移除卡片本体 60fps `box-shadow` 重绘并加 `contain: layout paint`）；移除内容卡片大半径 `backdrop-filter` 仅保留浮层轻量模糊；抽出独立倒计时组件彻底终结 5 个核心页面每秒全量重渲与手动模式空转；关闭全站 Recharts 默认重播动画并缓存图表与高频业务卡片；剥离 `clsx` 依赖使 443KB `vendor-charts` 彻底退出首屏预加载及非图表页；升级 `useApi` 会话级 SWR 快照缓存（支持无变更跳过渲染与切页秒开）并精简渠道分组预览区百余个隐藏 Tooltip 节点。

- **v1.2.8**：采用独立明快高光语义色重调「红 / 黄 / 绿」三色顶部呼吸灯为柔和向下漫射光带，修复浅色黑金主题下呼吸灯发棕发暗及硬边横线观感；为全站 `DialogContent` / `AlertDialogContent` 增加单列防横向溢出守卫并优化「充值」弹窗排版，彻底消除右侧裁切；修复渠道卡片底部按钮与分割线紧贴问题；运行总览支持 NewAPI 动态标题及 `NewAPI 运维监控数据` / `NewAPI 渠道运行状态` 实时看板。

- **v1.2.7**：移除渠道卡片「分组倍率列表」下拉浮层内多余搜索框，打开即干净展示全部分组倍率；补齐「红 / 黄 / 绿」三色顶部渐变呼吸灯与状态圆点微光，覆盖渠道监控卡、上游倍率核验小卡、倍率守护分组卡及安全防线卡（暂停监控与无样本保持素净无灯）。

- **v1.2.6**：将「安全防护 → 新手体检与 Sub2API 白话百科」扩充至 5 大分类 33 条常见排障词典（全面覆盖 `403` / `405` / `400` / `429` / `499` / `502` / `503` / `504` / Cloudflare `520-524` / `529` / 阶梯计费等）并支持分类胶囊与多词搜索；渠道卡片「分组展开」改为下拉搜索浮层并底边对齐；上游倍率核验页新增完整底部分页栏（默认每页 6 张）；倍率守护小卡片重构为 5 列超紧凑双行卡片消除冗余留白；全站异常/预警卡片新增顶部渐变呼吸灯提示。
- **v1.2.5**：重构运行总览右栏守护任务心跳为 2×3 紧凑对称矩阵并对齐左右双栏底边，消除折叠留白；柔和化 Recharts 柱状图与趋势图悬停游标，统一首页公告卡 `ops-surface` 表面质感；清理废弃路由文件、重复旧版打码状态组件及 500+ 行前后端零引用死代码，收敛号池页面克制文案。
- **v1.2.4**：上游倍率核验精确按时间戳一对一配对，自动分离按次生图/视频计费、过滤微额进位并放宽 272K 长上下文与 Fast 极速容差；去掉弹窗「改价后」徽章并修复弹窗右侧裁切与按钮重叠；补齐 macOS 原生 `OHLao Ops.app` + `.command` 便携脚本及 iOS 主屏幕 PWA 适配，精炼仓库文档。
- **v1.2.3**：上游倍率核验改为「按各分组最新倍率抽样近 50 次请求」与 6 列精简明细表；删除正文顶部重复分段栏，仅保留左侧「渠道管理」二级菜单。
- **v1.2.2**：渠道相关页统一收口至「渠道管理」；移除倍率卡片公告；隔离 `force=1` 同步预算并禁止缓存降级超时快照。
- **v1.2.1**：`/channels/pricing` 重构为小卡片核验视图；全站文案与仓库文档收敛；Windows 桌面端发布独立 `.exe` 与 `.cmd`。
- **v1.2.0**：新增 `/rates/auto-pricing` 自动调价保供引擎，缺号时跟随上游加价并支持主力恢复回落。
- **v1.1.8 ~ v1.1.9**：Win32 无边框原生桌面壳、单实例置顶与 Per-Monitor DPI V2、安全告警精简、`1 刀 = ¥1` 核账与开箱一键登录。

</details>

- 交流 QQ 群：**260789529** · [GitHub Issues](https://github.com/margetrp-hub/ohlao-ops/issues) · 作者：**ohlao** · 协议：[MIT](LICENSE)
