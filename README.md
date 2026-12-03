# OHLao Ops

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Author: ohlao](https://img.shields.io/badge/Author-ohlao-111827.svg)
[![Release: v1.2.0](https://img.shields.io/badge/Release-v1.2.0-059669.svg)](https://github.com/margetrp-hub/ohlao-ops/releases/tag/v1.2.0)
![QQ交流群: 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

面向 **API 中转站长群体** 打造的开源运维、安全防护、动态调度与经营核账工作台（MIT License），现已发布 **`v1.2.0` 稳定版**。

无论你是刚搭建第一个站的新手站长、需要用大白话看懂各类报错与安全风险，还是同时运维 **Sub2API / NewAPI / One-API / Codex2API / CPA / LiteLLM** 多套号池，**OHLao Ops** 都能让你在 3 分钟内拉起一套开箱即用的现代化控制台——覆盖 **实时安全防护中心（DDoS/爆破/批量注册/资金支付异动/多渠道秒级报警与新手白话百科）、GitHub 全开源生态号池整体总览、工作台告警中心、默认「液态玻璃」与「曜石黑金」材质主题、温柔智能调度、API Key 免登录直连与全链路现金流核账**。

> 支持通过环境变量 `APP_TITLE` 自定义站台品牌名（默认 `OHLao Ops`），支持与 **Sub2API / NewAPI** 深度联动，亦支持无主站纯上游独立运行。

![OHLao Ops 默认液态玻璃 · 冰川工作台与告警处理中心](docs/images/theme-liquid-glass.png)

---

## v1.2.0 自动调价保供：分组可用不足时跟随上游加价持续可用（2026-12-03）

- **自动调价保供引擎 (`/rates/auto-pricing`)**：新增与「倍率守护」深度联动的水位保供调价引擎。当某个 Sub2API 分组的健康可用账号数量跌破设定阈值（默认 `2` 个）时，自动筛选被倍率守护暂停或即将倒挂的后备上游账号，按缺口数量选取最低成本候选锚点，同时结合 **跟随上游加价比例（如 `+10%`）、最低保底毛利差（如 `+0.05`）、倍率守护恢复安全线与最高封顶倍率上限** 计算最小保供新倍率，同轮立即调高分组倍率并触发倍率守护自动恢复可用，确保分组一直有号可用、不断流。
- **自动回落基准原价与防抖冷却**：记录抬价前基准原价（支持按分组覆盖阈值、加价幅度、封顶与固定基准价），低价主力号恢复且过冷却期后可自动降回原价，同时支持多渠道调价审计通知（`rate_auto_adjusted`）与默认安全只读试算（`observe`）/一键应用/自动生效（`apply`）切换。

## v1.1.9 安全告警视图精简、并发与桌面高分屏单实例细节加固（2026-12-03）

- **安全防护告警展示精简**：移除安全告警详情卡片与资金/支付异动条目中冗余的前置说教小标题与前缀，界面更紧凑直观。
- **桌面端单实例聚焦与 Per-Monitor DPI V2**：Windows 原生无边框桌面版二次启动时直接唤醒置顶已有应用窗口，并按窗口所在显示器实时 DPI 计算最大化边距与最小窗口尺寸；`?frameless=1` 预览支持跨路由会话记忆。
- **并发防取消连坐、全链路汇率联动与内网号池过滤**：修复经营分析与真实模型价格接口的请求合并（singleflight）取消传播与 panic 清理风险；打通自定义「1 刀换算人民币汇率」至倍率守护并全量同步失效关联缓存；开箱一键同步拦截 CGNAT / Tailscale / 容器服务名；Webhook 对确定性 `4xx` 前置错误停止盲目退避重试。

## v1.1.8 真实模型价格换算、开箱一键同步、无边框原生桌面端与全站滑条重构（2026-12-03）

- **Windows 原生无边框桌面壳与专属品牌 `.ico` 图标**：桌面端移除系统标题栏与四周原生框线（`WM_NCCALCSIZE` + Win11 原生圆角与投影），顶栏融合拖拽、双击最大化/还原、八方向边缘缩放与最小化/最大化/关闭三键控制，统一精简左侧品牌名为 `OHLao Ops`，并为 Windows 可执行文件与 Web 站点嵌入多尺寸专属品牌图标。
- **全项目滑条样式深度重构**：解除标准属性对 WebKit 圆角滑条的覆盖冲突，主视图、侧边栏悬停隐形细滑条（4px）、弹窗下拉及 `ScrollArea` 组件统一升级为随「液态玻璃 / 黑金流光」配色自适应的微细胶囊滑条。
- **顶栏右上角动作收敛与侧栏空间释放**：将连接状态指示胶囊（`Sub2API 已连接` / `桌面版 · 本地 SQLite`）、`系统设置`、`GitHub` 与桌面版 `安全退出桌面端` 统一收敛至顶栏右上角工具条，释放左侧边栏纵向导航空间。

- **真实消费抓取驱动的真实模型价格自动换算 (`/rates/pricing`)**：默认按中转行业惯例 **`1 刀 = ¥1.00 RMB`**（支持在「系统设置 → 上游」与比价页热修改，亦支持按每个上游渠道单独覆盖单刀人民币汇率），结合上游真实消费抓取（`usage_logs`/扣费流水）与主站模型调用明细，自动算出各渠道各模型的 **Input / Output 实付人民币单价、综合实付均价、折合真美金、相当于官价几折、实测倍率 vs 标称偏差（超 +15% 掺水自动标红预警）与真实 RMB 毛利（精准百分比口径）**；无流量或纯上游模式自动降级提供标称折扣预估。
- **开箱上手一键登录并自动同步**：在工作台向导或「渠道管理 → 一键导入」直接输入站点 URL、管理员/渠道账号与密码，即可自动探测 **Sub2API / NewAPI** 平台：管理员账号自动扫描导入所有外部中转上游（智能跳过官方直连/内网域名与已存在渠道）并自动登记主站实例，普通客户账号平滑降级为单渠道导入，随即并发同步最新余额与倍率。
- **零 CGO 跨平台桌面版（Windows / macOS / Linux）**：新增 `cmd/desktop` 原生桌面启动器与 `scripts/build-desktop.py` 打包脚本（Release 自动附带三大平台压缩包），无需 Docker 或手动配置环境变量，双击即启本地 SQLite 免登录控制台并弹出 Edge/Chrome 独立应用窗口（支持 `-portable` 便携模式、单实例复用与侧栏「退出桌面端」优雅关闭）。

---

## v1.1.4 安全加固、性能缓存与文档模板对齐（2026-12-03）

- **登录防爆破与子路径健康探针加固**：未显式配置 `server.trustedProxies` 时默认仅信任回环与 RFC1918/ULA 内网反代段，阻断公网直连伪造 `X-Forwarded-For` 绕过单 IP 登录限流，同时为限流器增加 `4096` 桶容量淘汰防内存膨胀；原生兼容 `/ops/healthz` 与 `/monitor/healthz` 探活入口，并统一启动阶段与热重载阶段的通知冷却策略绑定（补齐 `RateMarginInversionCooldown`）。
- **安全防护中心性能优化 & 作者署名展示**：`backend/security` 通过单次批量 `information_schema.tables` 查询 + 5 分钟 DB 级表探测缓存替代 8 路串行元查询，`/api/ohlao/security/overview` 增加 10 秒本地短缓存与并发请求合并（事件确认/手动扫描/策略保存立即失效）；侧栏顶部胶囊与「系统设置 → 应用信息」直接展示 `author`（`ohlao`），设置页非激活页签按需延迟拉取与懒加载弹窗代码包。
- **全仓部署文档、反代示例与 CI 标签校准**：修正同机共享网络 Compose 命令、`/ops/` Nginx/Caddy 探测拦截示例、GHCR 多架构镜像 `v{{version}}` / `authors` 标签与版本基线，并在 `scripts/release.py` 增加文档版本与废弃构建参数门禁检查。

---

## v1.1.3 内部屏蔽账号配置与多站识别收敛（2026-12-01）

- **内部屏蔽账号（排除内部号）可视化管理**：在「系统设置 → 上游」新增「内部屏蔽账号」面板，支持直观展示当前屏蔽邮箱胶囊、回车/批量添加与一键移除，持久化写入 `config.yaml`（`accounting.internalUserEmails`），保存或应用后实时热生效并自动清空经营与监控统计缓存，同时平滑兼容 `OHLAO_INTERNAL_USER_EMAILS` 环境变量。
- **收敛顶栏多实例主站重复项**：收紧 `isPlatformSite()` 识别规则，不再将 `site_kind="custom"` 探活站点仅因名称包含「主站」就作为独立实例重复展示在顶栏实例选择菜单中。

---

## v1.1.2 视觉与交互精细打磨（2026-12-01）

- **全局无缝极光背景 & 紧凑主题菜单**：收敛 `.ops-shell` 与滚动层重复渐变，消除悬浮顶栏下边缘的双色接缝；顶栏「外观与主题」菜单重构为 3 列精选组合 + 双列明暗/密度分段开关 + 多列小胶囊，体积缩减超 50%。
- **实时监控长窗口与自定义日期**：`/runtime` 时间范围扩展至 `24小时`、`7天` 与 `自定义`（接入 `DateRangePickerPopover`，后端按 `Asia/Shanghai` 精确区间与智能时间分桶查询）。
- **独立副站与接入号池严格隔离**：新增 `site_role`（`独立副站 / 实例` vs `接入号池`）区分标识与表单分段选择，修复 `NewAPI 副站` 等通用副站误归入号池管理的问题。
- **高频界面细节优化**：安全中心顶部控件同行右对齐不折行；渠道管理每页显示数下沉至底部分页栏；充值明细/汇总合并冗余标题行。

---

## v1.1.1 体验打磨与关键修复（2026-12-01）

- **稳定防崩溃**：修复 `/security` 等页面后端空切片返回 `null` 触发前端 `Cannot read properties of null (reading 'length')` 异常，前后端双保险覆盖。
- **悬浮圆角液态玻璃全局外壳 + 单导航设置页**：参考 Sub2API 设计语言统一升级侧栏（悬浮大圆角毛玻璃 + 浮起高亮药丸）、顶栏（悬浮玻璃 + 层级面包屑）；取消 `/settings` 内部双层左侧栏，合并为顶部横向一体化胶囊导航，并在「基础」页补充 6 项可点击直达的系统运行概览卡。
- **经营账本时间栏与自研弹出日历**：历史账本 / 套餐账取消下拉折叠，直接平铺展示 `昨日 / 近7天 / 单月 / 上月 / 近30天 / 全部 / 自定义`；全新 `MonthPickerPopover` 与 `DateRangePickerPopover`（内置快捷区间与中文化周一至周日网格）替换原生 `<input type="date/month">`。
- **Webhook 通用运维 Bot 格式**：新增 `ops_bot` 与防注入转义 `custom_json` 推送模式，原生适配 `/api/v1/ops/notify` 等自研机器人/群通知网关。

---

## v1.1.0 核心特性与痛点解决

| 站长日常痛点 | OHLao Ops v1.1.0 解决方案 |
| --- | --- |
| **遇到 CC/DDoS、爆破、批量小号薅羊毛、后台偷改余额或支付掉单却浑然不知** | **全新安全防护中心 (`/security`)**：每 2 分钟只读巡检 8 大防护维度（服务器异常、DDoS 洪水、401/Key 字典爆破、批量注册、人工调账/渠道耗尽、支付掉单与刷单取消、Key 多 IP 盗刷、后台审计），命中高危自动冷却推送 TG/飞书/钉钉/企业微信/Webhook/邮件，一键复制 `deny <ip>;` 规则。 |
| **Sub2API 很多英文报错（如 `api_key_disabled`、`ORDER_RECOVERED`、`admin_balance`）新手站长看不懂** | **新手站长保姆级白话百科 & 安全体检**：每条告警自带「发生了什么（白话解释）」+「一步步怎么处理（止血建议）」，内置 5 项站点安全配置体检清单与 Sub2API / Nginx 高频术语百科检索。 |
| **除了 Codex2API / CPA，还跑着 Sub2API / NewAPI / One-API / Veloera / CRS / LiteLLM / GPT-Load 号池** | **全开源生态号池整体总览 (`/pools`)**：支持全部主流 GitHub 开源网关与 OAuth 号池项目，自动联动探活与 Sub2API 网关账单核对，顶部一屏查看主站账号池 + 全部外部号池整体健康率与项目分布。 |
| **每天登录要切好几个页面找异常、余额低或被暂停的账号** | **工作台告警与急需处理中心 (`/`)**：将原首页升级为全局**工作台**，在核心 KPI 下方自动聚合渠道异常、余额耗尽/低阈值、调度异常冷却、分组高错误与倍率倒挂告警；**平时仅展示紧凑数字摘要，点击即可按需展开查看全部明细并直达处理页**。 |
| **上游只发了 API Key (`sk-...`) 没有管理后台账密，或者 NewAPI 会话暴涨卡死** | **双平台 API Key 免登录接入 + NewAPI 会话防卡死**：Sub2API 与 NewAPI 均支持 **API Key (`sk-...`) 免登录查询与采集**，也可按需使用 Access Token 或账密+打码；通过 `SessionCheckTTL` 会话复用、瞬态错误禁止重登与单渠道 90s 超时边界，治本消除 NewAPI 多登录会话暴涨与并发卡死。 |
| **渠道没钱了要翻收藏夹找上游发卡网买卡密** | **渠道「外部充值 / 买卡密」快捷外链**：渠道表单支持选填「外部充值地址」（严格校验 `http/https`），保存后在渠道卡片一键直达外部发卡站购买卡密，再回站内一键兑换。 |
| **多个账号属于同一个上游渠道，分组里却看不出真实可用总额度** | **分组可用总额度严格去重汇总 + 温和智能调度 (`/scheduler`)**：按组内绑定的上游渠道严格去重累加余额并提示低余额渠道与 OAuth 配额余量；调度引擎保留站长手动开档位控制权，持续 `429` 仅平滑退让优先级而严禁直接熔断，支持连续梯度评分与一键回滚基线。 |
| **监控告警被客户端 4xx、模型 404 刷屏，看不清真实上游健康度** | **对齐 Sub2API 的可选错误忽略过滤 + Recharts 多维图表 (`/runtime` & `/status`)**：默认忽略 `client_4xx` / `model_404`，按需持久化开关 `recovered_200` / `rate_limit_429`；配套 24 时段分组健康趋势柱条，管理端点严格 JWT 鉴权隔离。 |
| **渠道配置表单弹窗太窄折行、默认皮肤缺乏质感与层级** | **液态玻璃默认 + 曜石黑金融合 + 全站宽弹窗重构**：默认启用 **液态玻璃 · 冰川（Liquid Glass · Glacier）**，完整融合 **曜石黑金（Black-Gold）** 等 6 套设计语言质感增强，顶栏支持一键切换主题组合；渠道表单重构为双栏宽弹窗并加宽全站编辑弹窗。 |
| **账面消耗毛利与实际资金回笼对不上，或只做纯上游不想接重型组件** | **经营分析闭环 + 同/跨机自由部署**：支持 `CDK 兑换` / `管理员手动` / `赠金` 三口径开关实时重算净现金流；提供 **SQLite 轻量单文件**、**同 Sub2API 服务器共享 Docker 网络** 与 **跨服务器安全隧道** 三种零门槛落地方案。 |

---

## 界面预览（100% 脱敏实机渲染）

### 1. 工作台：默认「液态玻璃 · 冰川」主题 + 告警与急需处理中心 (`/`)
通透磨砂与柔和折射描边默认开箱即用，整合全局资产 KPI、告警与急需处理跳转卡、7 天资金/消费双轴趋势、倍率变更追踪与上游公告：

![OHLao Ops 工作台（液态玻璃 · 冰川）](docs/images/theme-liquid-glass.png)

### 2. 曜石黑金 · 液态玻璃融合暗色主题：Recharts 多维运行总览 (`/runtime`)
支持在顶栏一键切换 **曜石黑金（Black-Gold · 暗色）**，深沉曜石底色叠加琥珀金光晕与半透明磨砂图表，清晰呈现请求/错误/P90 TTFT 趋势、调用健康构成、延迟分布与 Top 8 错误指纹聚类：

![OHLao Ops 运行总览（曜石黑金 · 液态玻璃融合）](docs/images/theme-black-gold.png)

### 3. 全新安全防护中心：实时威胁雷达 + 新手白话处置 + 多渠道报警 (`/security`)
每 2 分钟全维扫描 DDoS / 字典爆破 / 批量注册 / 资金调账 / 支付掉单 / Key 盗刷，配齐白话解释、止血指南与一键复制 Nginx 封禁指令：

![OHLao Ops 安全防护中心](docs/images/security-shield.png)

### 4. 智能调度中心：分组可用总额度去重汇总 + 温和调度 (`/scheduler`)
同屏展示每个分组的 **去重可用总额度与渠道数**（或 OAuth 配额余量百分比）、优先级跨度及 5 维状态概览，由站长自主掌控档位并一键恢复基线：

![OHLao Ops 动态智能调度](docs/images/scheduler.png)

### 5. 更多业务核心视图
| 24 时段分组健康监控 (`/status`) | 经营分析与三口径净现金流 (`/analysis`) | 统一单栏系统设置与打码余额 (`/settings`) |
| :---: | :---: | :---: |
| ![分组状态监控](docs/images/group-status.png) | ![经营分析](docs/images/analysis.png) | ![系统设置](docs/images/settings.png) |

> 设计系统说明：内置 **Liquid Glass（默认） / Base / Geist / Astryx / Industrial / Editorial** 六套设计语言与 **Glacier / Classic / Obsidian / Black-Gold** 四套配色，支持深浅色模式及舒适/紧凑密度切换。

---

## 工作区结构一览

1. **工作台 (`/`)**：全局余额与今日收支差 KPI、**告警与急需处理中心**（一键点击跳转排查）、7 天余额/消费趋势曲线、倍率变更提醒、上游公告与快速上手向导。
2. **实时监控（二级导航）**
   - **运行总览 (`/runtime`)**：Recharts 组合趋势图、运维健康双图、资源与缓存双环图、分组运行态及服务端负载。
   - **异常与热态 (`/runtime/alerts`)**：Top 8 错误指纹聚类卡（区分真实上游与已忽略噪声）、热态号池与最新错误日志明细。
   - **状态监控 (`/status`)**：各分组 24 时段健康柱条与可用账号率实时巡检。
   - **号池管理 (`/pools`)** & **代理池 (`/proxy-pools`)**：统一纳管 **Sub2API / NewAPI / One-API / Veloera / Codex2API / CPA / CRS / LiteLLM / GPT-Load / OpenAI 兼容号池** 的整体健康、分布及出口代理状态。
3. **安全与调度**
   - **安全防护 (`/security`)**：8 维安全威胁雷达、可疑 IP 封禁建议、资金与支付异动监控、多渠道自动报警与新手安全自检/白话百科。
   - **动态调度 (`/scheduler`)**：保留手动开档位、分组去重可用额度、连续梯度评分（`balanced` 25–80 / `performance` 20–50）、原生冷却协同避让、基线回滚与 AI 顾问。
4. **渠道与倍率**
   - **倍率守护 (`/rates`)**：全局守护状态、上下游倍率倒挂检测表与 5 类未知归因排障。
   - **渠道管理 (`/channels`)**：NewAPI / Sub2API 双平台接入（**API Key `sk-...` / Token / 账密+打码**）、选填 **外部买卡密入口**、余额阈值、代理与关联域名合并核算。
5. **经营与财务（二级导航）**
   - **经营分析 (`/analysis`)** & **渠道毛利排行 (`/analysis/channels`)**：多周期收支利润结构、现金流三口径开关与渠道排行导出。
   - **财务核账 (`/ledger`)**：历史日结 (`/ledger`)、套餐账 (`/ledger/subscriptions`)、充值汇总 (`/ledger/recharges`) 与充值变动明细 (`/ledger/recharges/events`)。
6. **全局设置 (`/settings`)**：统一单栏承载系统配置（基础/调度/策略/上游/代理/备份/数据清理）、通知路由（Telegram / 飞书 / 钉钉 / 企业微信 / Webhook / Email）与验证码服务余额置顶监控。

---

## 3 分钟快速开始（三种部署场景全覆盖）

> 默认服务监听端口为 **`8418`**（可通过 `.env` 中 `OPS_PORT` 调整）。完整变量说明见 [`.env.example`](.env.example)。

### 场景 A：纯上游监控 / SQLite 轻量试跑（无需 Sub2API 与外部库）

适合刚起步的中转站长，仅用于多上游余额监测、倍率变动告警、买卡密快捷入口与账密/API Key 采集：

```bash
cp .env.example .env
# 在 .env 中至少设置强随机 APP_SECRET 与 ADMIN_PASSWORD
docker compose -f docker-compose.sqlite.yml up -d
```

启动后访问 `http://localhost:8418` 登录即可使用（后续随时可在「系统设置」中按需配置主站 DSN 解锁调度与经营核账）。

### 场景 B：与 Sub2API 同服务器部署（生产推荐 · 内网零公网暴露）

Sub2API 与 OHLao Ops 运行在同一台宿主机上，直接共享 Docker 网络与本地库，避免数据库暴露公网：

```bash
cp .env.example .env
# 1. 设置 OPS_DATABASE_PASSWORD、APP_SECRET、ADMIN_PASSWORD
# 2. 加入 Sub2API 同机网络并复用同机 PG 独立库（详情见 docs/sub2api-integration.md）
#    SUB2API_DOCKER_NETWORK=sub2api_sub2api-network
#    OPS_DATABASE_HOST=postgres
#    OPS_DATABASE_USER=sub2api
#    SUB2API_DATABASE_DSN=postgres://sub2api_ro:PASSWORD@postgres:5432/sub2api?sslmode=disable
#    SUB2API_ADMIN_URL=http://sub2api:8080
#    SUB2API_ADMIN_API_KEY=your-sub2api-admin-key
#    OPS_BASE_PATH=/ops   # 若挂载至主站 /ops/ 子路径，设置后通用镜像免重编即可生效
docker compose -f deploy/docker-compose.sub2api-shared.yml up -d
```

> 同机挂载与 Nginx/Caddy 子路径反代细则（含 `/ops/api/ohlao/admin/*` 与安全隔断示例）请见 [Nginx / Caddy 反向代理模板](docs/reverse-proxy.md) 与 [Sub2API 同机/跨机部署集成指南](docs/sub2api-integration.md)。

### 场景 C：与 Sub2API 不同服务器（跨机独立部署）

当 OHLao Ops 部署在独立运维节点、需要远程连接另一台机器上的 Sub2API 时：

```bash
cp .env.example .env
# 修改 .env 中的 OPS_DATABASE_PASSWORD、APP_SECRET、ADMIN_PASSWORD
# 填入通过安全内网可达的 SUB2API_DATABASE_DSN 与 SUB2API_ADMIN_URL / SUB2API_ADMIN_API_KEY
docker compose up -d
```

- **安全红线**：**严禁将 Sub2API PostgreSQL `5432` 或 Redis `6379` 端口直接开放到公网**。跨机互联请务必通过 **Tailscale / WireGuard 内网隧道** 或 **SSH 本地端口转发 + `sslmode=verify-full` 与只读账号** 打通。
- 也可直接拉取 GitHub Container Registry 官方多架构镜像（`linux/amd64` / `linux/arm64`）：

```bash
docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.2.0
```

- 详细文档导航：
  - [快速上手与同/跨机选型指南](docs/quickstart.md)
  - [Sub2API 深度集成说明（同服务器 & 跨服务器教程）](docs/sub2api-integration.md)
  - [Nginx / Caddy 反向代理与子路径安全模板](docs/reverse-proxy.md)
  - [系统架构说明](docs/architecture.md)

---

## 默认安全与加固机制

- **登录防爆破限流**：`backend/auth/ratelimit.go` 针对客户端 IP 启用滑动窗口保护（10 分钟内连续失败 10 次触发 HTTP `429 Too Many Requests` 与 `Retry-After`）。
- **管理端点强制鉴权与子路径隔离**：`/api/ohlao/admin/*` 与所有写入操作强制校验管理员 JWT；参考 [反向代理模板](docs/reverse-proxy.md) 可在 Nginx 层默认阻断未公开状态探针路由。
- **外部充值链接协议白名单**：渠道「外部充值 / 买卡密」URL 严格限制 `http://` / `https://` 协议，阻断 `javascript:` 等 XSS 注入风险。
- **HTTP 安全基线**：全局注入 `X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy` 与 `10MB` 请求体保护上限，绝不在公开响应中暴露服务端机密凭据。
- 安全漏洞上报流程详见 [SECURITY.md](SECURITY.md)。

---

## 本地开发与验证

### 环境要求

- Go `1.24+`（或兼容 Go toolchain）
- Node.js `22+` & `pnpm 10.4+`
- Python `3.10+`（运行本地一站式校验、隐私审计与发布脚本）

### 常用开发命令

```bash
# 1. 运行前端单测、TypeScript 类型检查与 Vite 生产构建
cd frontend
pnpm install
pnpm test
pnpm typecheck
pnpm build

# 2. 运行后端静态检查与全量单元测试
cd ..
go vet ./...
go test ./backend/... ./cmd/...

# 3. 本地一键完整验证（脱敏静态扫描 + Go + 前端测试与构建）
python scripts/release.py verify

# 4. 仅运行脱敏与密钥泄露静态扫描
python scripts/release.py audit
```

---

## 文档与贡献

- 交流与问题反馈 QQ 群：**260789529**（使用交流、部署答疑、Bug 反馈与功能建议，欢迎进群或提交 [GitHub Issues](https://github.com/margetrp-hub/ohlao-ops/issues)）
- 作者：**ohlao**
- 架构与模块唯一 owner 约定：[`DESIGN.md`](DESIGN.md)
- 贡献指南与 PR 规范：[`CONTRIBUTING.md`](CONTRIBUTING.md)
- 开源协议：[`LICENSE`](LICENSE) (MIT)
