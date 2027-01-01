# OHLao OPS · API 中转站运维与财务核账工作台

[简体中文](README.md) | [English](README.en.md)

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release: v27.101.3](https://img.shields.io/badge/Release-v27.101.3-059669.svg)](https://github.com/ohlao/ohlao-ops/releases/tag/v27.101.3)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-GitHub%20Pages-0066D6.svg)](https://ohlao.github.io/ohlao-ops/)
[![Verify OPS](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml)
[![GHCR](https://img.shields.io/badge/GHCR-amd64%20%7C%20arm64-20856E)](https://github.com/ohlao/ohlao-ops/pkgs/container/ohlao-ops)
![QQ 交流群 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

> **使用与合规声明**：OHLao OPS 是面向个人与团队自建网关的开源运维监控与财务核账工具，**仅用于管理您本人拥有或已获明确授权的网关实例、上游账号与账务数据**。使用本软件时请严格遵守各上游服务商条款及所在地法律法规，禁止用于未授权访问或违规用途。

> **上游来源与致谢**：本项目衍生自开源演进链 **[worryzyy/upstream-hub](https://github.com/worryzyy/upstream-hub)**（MIT）→ **[bejix/upstream-ops](https://github.com/bejix/upstream-ops)**（MIT）→ **ohlao/ohlao-ops**（MIT），衷心感谢 [@worryzyy](https://github.com/worryzyy) 与 [@bejix](https://github.com/bejix) 的前期开源贡献。完整来源与许可声明见 [NOTICE](NOTICE) 与 [LICENSE](LICENSE)。

**一个工作台，管好单 NewAPI、单 Sub2API 或双主站并行业务。** 站长可以在这里统一监测多协议上游余额与倍率、按日结与现金流双轨核对利润、通过智能调控守住毛利底线并自动发现更优备用货源。

> **🚀 免费在线交互演示（演示账号 `demo` / `demo123456` · 纯静态脱敏数据）**：[**打开 Live Demo →**](https://ohlao.github.io/ohlao-ops/)  
> 直接体验工作台趋势游标追焦、经营分析瀑布桥、磁力点阵、历史日结、运行监控与多套外观主题（Liquid Glass 液态玻璃 / 黑金奢曜 / 深浅模式即时切换）。

[核心亮点](#核心亮点) · [选择主站与号池](#选择主站与号池) · [接入备用货源](#接入备用货源) · [分站核账](#分站核账) · [快速部署](#快速部署) · [界面预览](#界面预览) · [文档与版本记录](#文档与版本记录)

![OPS 液态玻璃工作台](docs/images/theme-liquid-glass.png)

## 核心亮点

- **多主站架构与多协议上游接入**：原生支持单 NewAPI、单 Sub2API 或双主站隔离并行；采购侧覆盖 **NewAPI v1.0 / Sub2API / 通用标准协议（`/v1/models`）/ 第三方开放协议 / Ollama Cloud**，并支持自定义爬虫免密保活与折扣率折算。
- **权责消耗 × 现金收支双轨财务核账**：在同一张发丝账本中对照「按量消耗毛利」与「折后实付现金流」，支持 CDK 兑换 / 管理员手动 / 赠金口径实时联动瀑布桥、00:01 自然日冻结日结与两账差异复核。
- **智能调控与上游模型广场**：跨渠道聚合模型报价并对照主站官价尺自动标红偏离与 72h 异动；智能调控自动识别成本倒挂、暗涨风险与单点容灾缺口，支持观察模式、安全闸门、爆炸半径熔断与一键回滚。
- **精密动效与 16 套主题材质体系**：内置 **Liquid Glass 液态玻璃**、**黑金奢曜**、**瑞士精密** 等多套设计语言与自由字号缩放，五类专属语义交互图表（游标差值带、弹性哑铃、发光弧环、磁力点阵、现金流瀑布桥）全程零跳动、零空转。
- **单容器轻量部署**：Go 单二进制内嵌 React 前端，支持 `linux/amd64` 与 `linux/arm64`，运行期无需 Node.js，内置 SQLite 零依赖试用与独立 PostgreSQL 生产方案，并支持控制台一键升级。

## 选择主站与号池

**主站**面向客户销售，决定从哪里读取客户扣费、对哪个对象执行操作。**上游号池**提供模型服务，可以供一站使用，也可以由两站共享。**OPS 渠道**保存采购侧的上游账户、Key、余额、倍率和折扣信息。三者分别配置。

| 销售主站 | NewAPI 号池 | Sub2API 号池 | 其他号池 | 主站核账对象 |
| --- | :---: | :---: | :---: | --- |
| 单 NewAPI | ✓ | ✓ | ✓ | NewAPI 渠道 ID |
| 单 Sub2API | ✓ | ✓ | ✓ | Sub2API 账号 ID |
| NewAPI + Sub2API | ✓ | ✓ | ✓ | 每站独立关联，可共用一个池 |

表中的 ✓ 表示可以建立关联并按主站核对客户扣费。号池内部能读到哪些账号、余额和健康指标，取决于采集接口与授权。CPA、Codex2API 等可按对应类型接入。自定义池可以先配置核账关联。

- **单 NewAPI**　在顶栏添加 NewAPI 实例，支持 **Admin API（读写控制）+ PostgreSQL 只读 DSN（v1.0 存量 Key 全自动匹配、组默认倍率与无采样日结）双通道并存**，内置 5 表最小只读权限自检与授权 SQL，无需部署 Sub2API；单站模式下系统设置自动收起 Sub2API 专属项。详见 [NewAPI 接入指南](docs/newapi-integration.md)。
- **单 Sub2API**　连接主站 PostgreSQL 读取业务数据，按需配置 Admin API 以执行账号和分组变更。详见 [Sub2API 接入指南](docs/sub2api-integration.md)。
- **双主站**　在顶栏切换当前主站。临时断线会保留选择。切站时保留两站都支持的功能页，并清除上一站的筛选条件。需要跨站核账时，在「系统设置 → 基础 → 应用信息」启用「显示综合总览」。默认关闭，单站不显示总览页。主站和号池即使同域，也应分别登记用途和凭据。
- **只监测上游**　暂时没有销售主站时，可以先在「渠道管理」添加上游，查看余额、密钥、模型价格、充值与告警。

### 渠道归属与升级

在目标主站下添加上游渠道。两站可登记同名渠道，也可以共用上游账号、分开使用不同的 Key。用管理凭据接入时，在每个渠道填写「本站管理的 Key ID」，例如 Sub2API 填 `12`、NewAPI 填 `35`。每站只列出、同步和管理分给自己的 Key。直连时各填一把不同的 API Key。上游钱包、账号级限额与封禁状态仍共享。切换、停用或重启不会把渠道转给另一站。号池可通过显式绑定分站核账，绑定不会授予另一站管理该渠道的权限。

首次升级前备份 OPS 数据库。旧渠道优先按已有明确的号池关联或在用、备用货源归属。缺少唯一归属时，单站归当前站，双站沿用 Sub2API。升级后请在各站复核渠道清单。单站调用渠道接口可省略实例头，双站缺失或指定未启用的站点会返回 409。

## 接入备用货源

在「智能调控」选中销售组，打开 **准入与货源**。两种主站共用扫描和成本校验流程，实际接入对象随主站切换。

1. **核对模型覆盖。** 按模型统计独立来源，同一上游地址的多把 Key 只计作一个来源。可指定必需模型。留空时，NewAPI 取在用渠道的模型，Sub2API 参考近 7 日请求。
2. **确定最低售价。** NewAPI 按组填写包含客户折扣的最低净售价倍率。Sub2API 可核对当前有效专属价、组默认价和历史成交分布。准入同时检查保守毛利。
3. **预览差异。** 同步上游目录和密钥后做全量扫描，后续可增量更新。列表区分已绑定、可复用、需要建 Key 和待核实的货源，显示计费方式、折后成本、模型缺口及可用样本。扫描不发起付费模型探测。
4. **授权入池。** 确认供应商、销售组和成本上限。新建 NewAPI 上游 Key 时另填美元额度。NewAPI 主站复用或创建停用的 OpenAI 兼容渠道，Sub2API 主站复用可用账号或导入未分组账号。创建超时先查回，结果不明时保留操作记录。
5. **单独审批放量。** NewAPI 启用前复核渠道、Key、模型和实时成本。Sub2API 按备用提拔策略复核。撤回备用标记会保留原渠道、账号和共享 Key。

![NewAPI 销售组的模型来源数、折后成本和备用准入操作，使用演示数据](docs/images/newapi-supply.png)

## 编辑 Sub2API 密钥模型

在「渠道管理 → 全网密钥池」点击已接入的密钥名或掩码，直接编辑模型白名单和映射。点「同步上游支持的模型」只补入这条密钥缺少的模型；清除白名单不会删除别名。点「保存」才会写入。

需要同时更新多个账号时，用列表上方的「同步上游模型」。[查看操作范围和写权限](docs/sub2api-integration.md#手动同步上游模型)。

## 分站核账

在「号池管理 → 主站核账关联」为每个销售对象添加一行。假设两个主站共用一个上游，NewAPI 的渠道 `#23` 与 Sub2API 的账号 `#23` 要分成两行。若还要区分采购成本，可填 OPS 渠道 ID 和上游 Key ID。未配置关联时，仅在入口地址能唯一匹配时归属。

| 想了解的问题 | 去哪里看 | 如何读数 |
| --- | --- | --- |
| 某个渠道是否亏损？ | 经营总览 `/analysis`、渠道毛利排行 `/analysis/channels` | 分开查看客户扣费、内部自用与折后成本，检查缺失或估算的成本 |
| 充值现金流与实际消耗为什么不同？ | 历史日结 `/ledger`、充值汇总 `/ledger/recharges` | 分开核对用量、充值和外购。Sub2API 另有套餐账、日结快照与重采差额 |
| 上游计费是否符合约定？ | 上游倍率核验 `/channels/pricing` | 优先匹配请求编号，结合模型与双向唯一匹配核对交易，避免将相似请求重复归因 |

## 日常运维

| 工作 | 入口及能力 |
| --- | --- |
| 上游管理 | `/channels` 维护 NewAPI、Sub2API、通用标准协议、第三方开放协议与 Ollama Cloud 等上游的凭据、余额、折扣率与公告；`/channels/models` 跨渠道比价、官价偏离标红与 72h 异动追踪 |
| 密钥管理 | `/channels/key-hub` 跨渠道盘点额度、倒挂与套利机会；`/channels/keys` 按渠道管理密钥与分组绑定，支持批量操作 |
| 实时监控 | `/runtime` 与 `/runtime/alerts` 监控请求成功率、P50/P90 延迟跨度、资源与守护任务心跳；`/status` 对照 24 时段健康柱与 OpenAI / Anthropic / Google 官方状态 |
| 经营与财务 | `/analysis` 双轨经营对照、现金流瀑布桥与渠道毛利哑铃；`/ledger` 自然日冻结日结、两账校验与 Excel 导出；`/ledger/recharges` 与 `/ledger/subscriptions` 核对充值与套餐账 |
| 号池与调度 | `/pools` 管理 CPA / Codex2API / 自建号池与主站核账关联；`/autopilot` 与 `/scheduler` 统一管理智能调控、倍率守护、自动调价与动态调度策略 |
| 安全与通知 | `/security` 汇总防爆破、异常 Key 探测、资金异动与可信 IP 白名单；`/settings` 配置 Telegram、飞书、钉钉、企微、Server酱、PushPlus、邮件或 Webhook，并支持一键版本更新 |

## 5 分钟看到第一笔账（快速部署）

OPS 将 React 前端嵌入 Go 服务。Docker 镜像支持 `linux/amd64` 和 `linux/arm64`，运行时无需 Node.js。浏览器关闭后服务端继续采集。

1. **拉起容器**（默认独立 PostgreSQL；单容器轻量体验追加 `-f docker-compose.sqlite.yml`）：

```sh
git clone https://github.com/ohlao/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env`，将 `APP_SECRET`、`ADMIN_PASSWORD` 和 `OPS_DATABASE_PASSWORD` 换成各自独立的随机值。取消 `OPS_IMAGE` 注释并指定稳定通道 `ghcr.io/ohlao/ohlao-ops:stable`（或固定版本 `ghcr.io/ohlao/ohlao-ops:v27.101.3`），首次接入建议开启 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 只读观察。本机或反代访问建议 `OPS_PORT=127.0.0.1:8418`。

```sh
docker compose pull
docker compose up -d --no-build
docker compose ps
curl -fsS http://127.0.0.1:8418/healthz
```

2. **登录与安全加固**：打开 `http://127.0.0.1:8418` 登录管理员账号；可在「系统设置 → 安全」开启 **TOTP 双因素认证（2FA）**，按需通过 `.env` 配置 `VIEWER_USERNAME` / `VIEWER_PASSWORD` 开启只读观察员账号；所有敏感写操作可在「安全防护 → 操作审计」追溯。
3. **接入主站或上游**：在顶栏「实例下拉 → 添加实例 / 编辑主实例」填入 NewAPI（Admin API / 只读 PG 或 MySQL）或 Sub2API（只读 PG + 可选 Admin API）；或在「渠道管理」直接用 API Key 免登录新增第一个上游渠道。
4. **查看第一份对账**：打开「经营分析 (`/analysis`)」与「财务核账 (`/ledger`)」即可实时核对客户扣费、上游成本与毛利。

其他部署方式见 [SQLite 试用、同机共享与首次配置](docs/quickstart.md) 及 [反向代理与子路径](docs/reverse-proxy.md)。

### 发布通道与升级节奏（Stable vs Edge）

| 通道 | 镜像标签 | 发布节奏 | 适用场景 |
| --- | --- | --- | --- |
| **Stable 稳定版** | `ghcr.io/ohlao/ohlao-ops:stable` · `vYY.MDD.N` · `latest` | 按周或双周（及紧急资金/安全热修） | **生产核账环境推荐** |
| **Edge / 预发布** | `ghcr.io/ohlao/ohlao-ops:edge` · `vYY.MDD.N-rc.<k>` | 随 `main` 分支持续构建 | 尝鲜验证与演示（不覆盖 `stable`/`latest`） |

**升级前**请备份 OPS 数据库、配置与 `APP_SECRET`，保留旧版镜像；如需轮换 `APP_SECRET`，请停服后运行 `ohlao-ops rotate-secret --old-secret ... --new-secret ...` 事务重加密库内凭据。详见[发布与回滚](deploy/README.md)。

## 界面预览

> 所有界面截图均采自脱敏在线演示环境，点击顶部 [**Live Demo**](https://ohlao.github.io/ohlao-ops/) 即可亲自交互体验。

| 双轨经营分析（瀑布桥 × 哑铃 × 磁力点阵） | 历史日结与两账校验（趋势差值带 × 发光弧环） |
| :---: | :---: |
| ![双轨经营分析](docs/images/analysis.png) | ![历史日结与两账校验](docs/images/ledger.png) |
| **实时监控与守护任务心跳** | **黑金奢曜深色主题工作台** |
| ![实时监控与守护任务心跳](docs/images/runtime.png) | ![黑金奢曜深色主题工作台](docs/images/theme-black-gold.png) |
| **多协议上游渠道管理** | **上游模型广场与官价对照** |
| ![多协议上游渠道管理](docs/images/channels.png) | ![上游模型广场与官价对照](docs/images/model-plaza.png) |

<details>
<summary>展开更多页面截图（安全防护、备用货源准入、倍率核验与调度）</summary>

| 安全防护雷达 | 备用货源准入 |
| :---: | :---: |
| ![安全防护](docs/images/security-shield.png) | ![备用货源准入](docs/images/newapi-supply.png) |
| **上游倍率实扣核验** | **分时健康与动态调度** |
| ![上游倍率实扣核验](docs/images/upstream-pricing-cards.png) | ![动态调度](docs/images/scheduler.png) |

</details>

## 文档与版本记录

- **在线体验与交流**　[免费在线演示](https://ohlao.github.io/ohlao-ops/) · [版本发布](https://github.com/ohlao/ohlao-ops/releases) · [提交问题](https://github.com/ohlao/ohlao-ops/issues) · QQ 群 **260789529**
- **配置与使用**　[快速开始](docs/quickstart.md) · [NewAPI 接入](docs/newapi-integration.md) · [Sub2API 接入](docs/sub2api-integration.md) · [反向代理](docs/reverse-proxy.md)
- **开发与运维**　[系统架构](docs/architecture.md) · [模块约定](DESIGN.md) · [部署与回滚](deploy/README.md) · [贡献指南](CONTRIBUTING.md) · [安全报告](SECURITY.md)

在已配置 Go、Node.js、pnpm 和 Python 的干净工作区运行 `python scripts/release.py verify`，可执行隐私审计、后端静态检查与测试、前端测试、类型检查和构建。

### 近期重要更新（最近 3 个版本 · 完整历史见 [CHANGELOG.md](CHANGELOG.md)）

- **v27.101.3**　**上游 MIT 署名合规、管理员 TOTP 2FA / 只读观察员 / 操作审计 / 密钥轮换、双轨发布与 Go 大文件解耦**：① 新增 `NOTICE` 并在 `LICENSE`、`README.md` / `README.en.md` 完整声明 `worryzyy/upstream-hub → bejix/upstream-ops → ohlao/ohlao-ops` MIT 来源链与合规授权边界，将 `go.mod` 与全仓 229 个 Go 文件迁回 `github.com/ohlao/ohlao-ops`；② 补齐纯 Go RFC 6238 **TOTP 双因素认证**（扫码绑定 + 8 组一次性恢复码）、可选**只读观察员角色**（`VIEWER_USERNAME` / `VIEWER_PASSWORD`，拦截全部写操作与明文 Key/备份导出）、**脱敏操作审计日志**（安全防护 → OPS 操作审计）及 **`ohlao-ops rotate-secret`** 离线事务重加密命令；③ 拆分 `CHANGELOG.md`、补齐英文文档 `README.en.md` 与 5 分钟首账路径，升级 CI 为 `stable` / `prerelease` / `edge` 双轨发布；④ 按职责将 `connector/sub2api`、`connector/newapi` 与 `api/ohlao_autopilot` 三个 2k+ 行大文件拆解为 15 个高内聚模块（196–758 行，架构棘轮零增长）。
- **v27.101.2**　**升级 Craft UI `v27.101.1` 上游底座**：同步 `@ai-design-system/*` 5 包至 `v27.101.1`，纳入 Toast 浮层层级防遮挡（`--ui-z-toast`）、`ios`/`glass` 抽屉贴边圆角保护、混排指标 `UiStepper(dots)` 单轴对齐与 `.ui-stagger-in` 动效原语，并通过全部 4 条下游静态守卫回归（`0` 违规）。
- **v27.101.1**　**全站交互与视觉体系大精修（Craft UI `v26.1231.2` + 顶栏极简方案 A + 瓷白弹窗与右侧抽屉体系统一）**：① 升级 `@ai-design-system/*` 至 `v26.1231.2`，接入工作台模块化自定义、可展开综合总览与按键翻页详情抽屉；② 落地顶栏方案 A，将 `+ 添加实例` 收进左侧「实例切换下拉菜单」，页面自带刷新时自动去重顶栏刷新按钮，首页「自定义工作台」上提顶栏消除孤立空行，并将全站各视图实心主按钮严格收口至 `<= 1` 个；③ 修复 `app-surfaces.css` `:is()` 权重泄漏彻底还原浅色高可读瓷白弹窗，补齐主/危险按钮禁用态降透明、区分 `secondary` 与 `outline` 层级，并修复经营总览占比条明暗 WCAG AA 对比度；④ `CommandPalette` 与动态长表单弹窗统一采用偏顶锚定 `placement="top"` 与三段粘性布局（搜索 `0px` 零跳动），告警/公告/分组/充值/API 密钥/分组账号等详情视图全面迁入单层右侧 `UiDrawer` 消除「弹窗套弹窗」，并将可逆移除与延迟删除统一为 `0ms` 乐观隐藏 + 悬停暂停 6s 撤销（`⌘Z`）；⑤ 修复运行态 KPI 滚轮半截错位、`390px` 模型广场横向溢出与演示模式 `ChannelGroupsDialog` 报错，通过 `design_audit` / `design_optimize` 双 `clean` 与全站 22 路由无头 Chromium 复验。

> 查看全部历史版本记录：[CHANGELOG.md](CHANGELOG.md) · 上游来源与许可声明：[NOTICE](NOTICE)

- 交流 QQ 群：**260789529** · [GitHub Issues](https://github.com/ohlao/ohlao-ops/issues) · 作者：**ohlao** · 协议：[MIT](LICENSE)
