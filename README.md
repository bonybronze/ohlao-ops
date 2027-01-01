# OHLao OPS · API 中转站运维与财务核账工作台

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release: v27.101.2](https://img.shields.io/badge/Release-v27.101.2-059669.svg)](https://github.com/ohlao/ohlao-ops/releases/tag/v27.101.2)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-GitHub%20Pages-0066D6.svg)](https://ohlao.github.io/ohlao-ops/)
[![Verify OPS](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/ohlao/ohlao-ops/actions/workflows/ci.yml)
[![GHCR](https://img.shields.io/badge/GHCR-amd64%20%7C%20arm64-20856E)](https://github.com/ohlao/ohlao-ops/pkgs/container/ohlao-ops)
![QQ 交流群 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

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

## 快速部署

OPS 将 React 前端嵌入 Go 服务。Docker 镜像支持 `linux/amd64` 和 `linux/arm64`，运行时无需 Node.js。浏览器关闭后服务端继续采集。

```sh
git clone https://github.com/ohlao/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
```

编辑 `.env`，将 `APP_SECRET`、`ADMIN_PASSWORD` 和 `OPS_DATABASE_PASSWORD` 换成各自独立的随机值。取消 `OPS_IMAGE` 的注释并指定 `ghcr.io/ohlao/ohlao-ops:v27.101.2`。本机试用或通过反向代理访问时，建议设置 `OPS_PORT=127.0.0.1:8418`。

```sh
docker compose pull
docker compose up -d --no-build
docker compose ps
curl -fsS http://127.0.0.1:8418/healthz
```

默认模板启动 OPS 和独立 PostgreSQL。打开 `http://127.0.0.1:8418` 登录。其他部署方式见 [SQLite 试用、同机共享与首次配置](docs/quickstart.md) 及 [反向代理与子路径](docs/reverse-proxy.md)。

**升级前**请备份 OPS 数据库、配置与 `APP_SECRET`，保留旧版镜像。首次接入主站可先开启 `SUB2API_SCHEDULER_WRITE_DISABLED=true`，该保护也覆盖 NewAPI 主站渠道写入。上游账户另行按最小权限授权。详见[发布与回滚](deploy/README.md)。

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

### 近期重要更新（v1.12.0 ~ v27.101.2）

- **v27.101.2**　**升级 Craft UI `v27.101.1` 上游底座**：同步 `@ai-design-system/*` 5 包至 `v27.101.1`，纳入 Toast 浮层层级防遮挡（`--ui-z-toast`）、`ios`/`glass` 抽屉贴边圆角保护、混排指标 `UiStepper(dots)` 单轴对齐与 `.ui-stagger-in` 动效原语，并通过全部 4 条下游静态守卫回归（`0` 违规）。
- **v27.101.1**　**全站交互与视觉体系大精修（Craft UI `v26.1231.2` + 顶栏极简方案 A + 瓷白弹窗与右侧抽屉体系统一）**：① 升级 `@ai-design-system/*` 至 `v26.1231.2`，接入工作台模块化自定义、可展开综合总览与按键翻页详情抽屉；② 落地顶栏方案 A，将 `+ 添加实例` 收进左侧「实例切换下拉菜单」，页面自带刷新时自动去重顶栏刷新按钮，首页「自定义工作台」上提顶栏消除孤立空行，并将全站各视图实心主按钮严格收口至 `<= 1` 个；③ 修复 `app-surfaces.css` `:is()` 权重泄漏彻底还原浅色高可读瓷白弹窗，补齐主/危险按钮禁用态降透明、区分 `secondary` 与 `outline` 层级，并修复经营总览占比条明暗 WCAG AA 对比度；④ `CommandPalette` 与动态长表单弹窗统一采用偏顶锚定 `placement="top"` 与三段粘性布局（搜索 `0px` 零跳动），告警/公告/分组/充值/API 密钥/分组账号等详情视图全面迁入单层右侧 `UiDrawer` 消除「弹窗套弹窗」，并将可逆移除与延迟删除统一为 `0ms` 乐观隐藏 + 悬停暂停 6s 撤销（`⌘Z`）；⑤ 修复运行态 KPI 滚轮半截错位、`390px` 模型广场横向溢出与演示模式 `ChannelGroupsDialog` 报错，通过 `design_audit` / `design_optimize` 双 `clean` 与全站 22 路由无头 Chromium 复验。
- **v26.1229.2**　**精修渠道列表双栏布局、统一顶部命令面板与全站实心主按钮高光**：① 移除 `app-surfaces.css` 中遗留的 Tailwind v3 `.space-y-3` `margin-top: 1rem` 覆盖，消除全站 Flex 列双重外边距空白，并将渠道页 `PageHeader` 与状态筛选/搜索/排序收口至同一张 `.ops-surface` 玻璃命令面板，顶边与右侧「上游动态」卡片严格齐平；② 渠道页双栏由 `items-stretch` 切换为 `items-start`，右侧「上游动态」改为 `xl:sticky` 并限定视口内滚动，移除分页条 `mt-auto` 并将卡片网格由 `auto-fit` 改为 `auto-fill`，彻底消除卡片与分页条之间的底部大块留白及单卡筛选拉伸变形；③ 修复 `app-themes.css` 瓷面 `--ui-btn-shadow` 权重误覆盖实心蓝/红按钮导致顶缘刺眼纯白弧线的问题，并统一顶栏 `+` 按钮在窄屏（`32×32`）与触控端（`36×36`）的等比方正比例。
- **v26.1229.1**　**切换日期版本号（`vYY.MDD.N`，严格 SemVer 2.0.0，1–9 月不补前导零如 `v27.101.1`）+ 默认更新源全面迁至 `ohlao/ohlao-ops` 与自动 Release 发行闭环**：① 正式启用日期版本规范（`v26.1229.1`，三段式兼容旧版 `v2.7.x` 宿主机一键更新）；② 后端默认更新仓库、GHCR 镜像与宿主机一键更新脚本全部迁至 `ohlao/ohlao-ops`，并自动兼容纠正已存 `margetrp-hub/ohlao-ops` 旧配置与旧 systemd 环境变量；③ `publish-image.yml` 新增自动创建 GitHub Release 步骤，每次打标推镜像后自动同步官方最新版本，彻底解决控制台检测不到新版问题；④ 拆分 `pages-demo.yml` 为 `build` / `deploy` 两阶段消除 Live Demo 部署偶发失败。
- **v2.7.11**　**全站手写骨架、下拉硬编码底色与冷灰阴影彻底收口（`ui audit --downstream` 零违规）**：① 将 5 个页面模块共 17 处手写 `animate-pulse` 灰砖骨架全部迁至 `@ai-design-system/react/primitives` `<UiSkeleton />`；② 清除全站 19 处 `<SelectTrigger>` 遗留 `bg-background` 覆写与分页栏 `bg-muted/20` 灰带，让全部下拉控件透传方案 A 轻瓷质感；③ `app-surfaces.css` / `app-themes.css` 全部冷灰 `rgba(15,23,42,...)` 阴影与明暗表头底色全面令牌化（新增 `--ops-shadow-ink` 与透明表头，彻底消除暖色主题冷灰串色）。
- **v2.7.10**　**同步 Craft UI `v1.45.4` 方案 A 轻瓷键帽按钮、无底槽悬浮分段与全站去灰块精修**：① 次按钮与下拉选择框统一切换为极细清透边线 + 底缘微唇影的轻瓷键帽质感（克制 `500` 字重）；② `Segmented` / `Tabs` / `RouteViewTabs` 移除厚灰胶囊底槽，选中项以轻瓷白片双弹簧悬浮滑动且彻底修复计数裁切；③ 表格表头、`SearchInput` / `CommandPalette` 快捷键 `<kbd>` 及筛选下拉框同步去除不透明水泥灰底块。
- **v2.7.9**　**同步 Craft UI `v1.45.3` 主题自适应次按钮与返回顶部圆钮动效升级**：① 同步上游主题自适应 `--ui-btn-*` / `--ui-badge-quiet-*` 令牌，彻底消除温润纸墨等暖色主题下的冷蓝白按钮与冷灰影硬编码；② 升级全局 `.ops-back-to-top` 为严格圆形同心滚动进度环按钮（免受 `.ops-surface` 卡片圆角覆写），新增弹簧模糊浮现、悬停双箭接力 + 镜面扫光与点击发射完成光环。
- **v2.7.8**　**彻底解决分组运营页与液态玻璃长卡片列表上下滚动卡顿**：① 在 `tokens.css` 注册 `@property --ui-spot-x / --ui-spot-y`（`inherits: false`），阻断指针聚光坐标沿容器卡片向 1500+ 后代节点级联引发的全量 `RecalcStyle`（实测样式重算耗时下降 96.7%，6,407ms → 209ms）；② 移除滚动区内内容卡片的嵌套实时 `backdrop-filter`（40 层 → 5 层，仅保留顶栏、侧栏、底部悬浮岛与弹窗浮层毛玻璃，保留 0%–100% 液态玻璃雾度响应与同等观感）；③ 移除分组运营「分组调度与毛利总览」`max-h-[720px] overflow-y-auto` 双层滚动陷阱，关闭外层总容器卡片聚光并缓存倒挂统计，同时升级 `AppShell` 捕获阶段滚动监听以在任意子区滚动时暂停背景极光与聚光计算，并补齐防回流自动化单测。
- **v2.7.7**　**同步 `@ai-design-system/*` `v1.45.1` + 工作台/安全页液态玻璃骨架屏统一**：① 升级全部 5 个 `@ai-design-system/*@1.45.1` 设计系统依赖包；② 将 `components/ui/skeleton.tsx`、`PageLoading`、工作台与安全防护页加载态全量收敛至官方 `<UiSkeleton variant="page|card" />` 与 `.ui-skel-card` 液态玻璃壳，彻底消除首屏加载时平铺不透明灰砖与顶栏材质割裂；③ 同步收口 CraftUI `v1.45.0` React 19 对齐增强与 `--downstream` 骨架防回流审计（0 违规）。

- **v2.7.6**　**彻底修通液态玻璃雾度实时调节 + 收口遗留旧框徽章与渠道分组截断（同步 `@ai-design-system/*` `v1.44.2`）**：① 移除了 `app-surfaces.css` 对 `.ui-ap-panel` 与外观浮层外框的实色 `#fcfcfd` 覆盖，在 `ThemeTokens` 首屏挂载透传 `data-ui-force-glass` 并在 `@layer app` 恢复液态玻璃极光天幕，使外观浮层与卡片随 `0%–100%` 雾度滑块实时通透变化；② 将分组运营折叠卡「可用总额 / 配额余量」、倍率守卫异常标签、智能调控优先级/单点风险及全网密钥池健康态全量迁至 C2 琉璃薄釉 `UiBadge` 并校准平台徽章与状态统计色阶，彻底清除脏黄旧方框；③ 移除渠道列表分组芯片底部实色白遮罩，锁定 2 行精确无裁切高度并修复长分组名右侧倍率截断；④ 同步上游 `v1.44.2` 纯棱边冷蓝 `UiGlowBorder`。
- **v2.7.4**　**修复液态玻璃「清透 / 柔霜 / 冰川」与 `0%–100%` 雾度调节失效（同步 `@ai-design-system/*` `v1.44.1`）**：① 修复 `@layer app` 卡片/侧栏实色背景覆盖 `--ops-ios-card-fill` / `--ops-ios-chrome-fill` 以及外观弹窗 `.ui-ap-panel` 硬编码 95% 不透明导致拖动滑块无效的问题；② 同步上游 `v1.44.1`（`data-ui-force-glass` 显式穿透 Windows `prefers-reduced-transparency` 降级保护），并柔和校准浅色液态玻璃饱和度。
- **v2.7.3**　**同步 `@ai-design-system/*` `v1.44.0`（含 `v1.43.1` / `v1.43.2`）与单源令牌、C2 琉璃薄釉及同心圆角升级**：① 升级 5 个 `@ai-design-system/*@1.44.0` 依赖包并接入 `tailwind-bridge.css`，清零下游对 `--ui-*` 的设计语言覆写，统一委托上游 `.ui-optical-surface` 双层光学聚光与 `designsDark` 深色发丝边；② 落地 **C2 琉璃薄釉**状态色阶与 **B2 玉瓷双边扫光**次级按钮阴影，收口液态主题 **20 / 14 / 10 / 7px** 全同心圆角阶梯；③ 修复 21 路由实机视觉巡检细节问题并保持 `ui audit --downstream` 0 问题通过。
- **v2.7.2**　**同步 `@ai-design-system/*` `v1.42.2` 与上游光学指针微光引擎收口**：① 全量同步 5 个 `@ai-design-system/*@1.42.2` 依赖包（合入暗色模式分段高光/发丝边治理、`UiGlowBorder` 透明玻璃零渗入外溢光晕遮罩及统一控件圆角词元）；② `frontend/lib/pointer-glow.ts` 去除重复阻尼追踪实现（净删 113 行），统一委托上游 `mountOpticalPointerGlow` 引擎。
- **v2.7.1**　**移动端悬浮底栏深色精修 + 全站 `PageHeader` 容器自适应 + 光学指针微光动效升级 + NewAPI 分站经营分析演示补齐**：① 升级 `@ai-design-system/*` 至 `v1.42.1`，将深色 `frosted-lens` 底部导航外框发白描边与悬浮镜片高光收敛至暗色发丝质感并修正反色投影，同时引入 `.ui-bottom-nav-scrim` 底部渐隐高斯模糊托底；② 全站 `PageHeader` 切换为 `@container/page-header` 容器查询自适应（宽屏单行、中等分屏筛选与操作同排锚定、窄屏/移动端轨道与按钮铺满均分对齐、极窄竖屏 4 按钮 `2×2` 网格防孤儿按钮），并收口经营分析页口径与状态行混排；③ 指针微光升级为阻尼物理跟随（`lib/pointer-glow.ts`，首次划入瞬时对齐入点、移动指数阻尼亚像素滑行、收敛零空闲开销）叠加双层光学渲染（圆形多阶柔光 + `1px` 玻璃棱边反光 + 快显缓退），彻底告别暗色灰雾椭圆；④ 补齐 `NewAPI 分站` 经营分析演示 mock（`/owned-sites/:id/newapi-analysis`）并为 NewAPI 经营分析/首页/运行态工作区补齐缺失 `summary` 时的空态安全兜底。
- **v2.7.0**　**全栈 5 阶段分层解耦重构 + 自动化架构边界护栏**：① 前端建立严格单向 DAG（`lib → components/ui → entities → features/<domain> → components/shell → app/src`），通过 `scripts/check-frontend-arch.mjs`（`pnpm check:arch`）在 CI 中强制 0 环依赖、0 反向导入、0 跨 feature 横向导入、0 处 `app/`/`components/` 直调 `apiFetch` 与 0 处死指令 `"use client"`；清空遗留 `components/{monitor,model-plaza}/` 与 `hooks/`，抽取 8 个类型化领域 `api.ts` + `<InstanceGate>` 统一实例分流，并将 `queries.ts`、`demo-mock.ts`、`channel-cards.tsx`、`notification-form-dialog.tsx` 等大文件拆解为高内聚模块；② 后端通过 `backend/arch_guard_test.go` 守卫分层边界与数据库依赖单向棘轮（`sql=34, gorm=23, pq=14, mysql=0`）：环境变量收口至 `backend/config/env.go`，Sub2API outbox/schema/Redis/错误过滤/探库统一归 `backend/sub2api`，NewAPI 双驱动池隔离至 `backend/newapiadmin`，新建 `backend/controlplane`（统一互斥与写库护栏）与纯领域包 `backend/modelcatalog`（零 DB 依赖），拆解 `security/engine.go`（8 文件）、`dispatch/service.go`、`channel/service.go` 与 4 个核心 API 大文件，并以 `BackgroundRunner` + `BindRuntime` 消除 `appserver ↔ api` 17 个晚绑定回调；③ 同步补齐 NewAPI 分站状态监控演示 mock、空态兜底与 Google AI 降级态枚举对齐。
- **v2.6.6**　**全站 `UiBadge` 去框清零收口 + 上游渠道余额耗尽退出安全中心**：① 将全站剩余 44 个页面/组件（共 159 处旧 `<Badge>` 与 10 余处手写 `ops-badge-radius` 彩色边框胶囊，含运行态「官方状态」双轨对照的 `双轨正常 / 本站上游异常`、渠道卡片状态与类型、模型基准价同步、实扣核验、倍率守卫、账务日结与系统设置等）彻底迁入 `@ai-design-system/react/core` `UiBadge`（`dot / compound / quiet`），删除 `components/ui/badge.tsx` 与废弃 `[data-slot="badge"]` CSS 规则，并新增全仓 Vitest 防回流守护测试，同时修复悬浮返回顶部按钮圆形圆角；② 后端安全引擎 `Collect` / `EvaluateAndNotify` 彻底移除上游渠道余额耗尽告警（`balance_exhausted` / `ops_channels_exhausted`），仅由渠道监控与余额阈值通知负责，历史残留告警静默消解不误推恢复通知。
- **v2.6.5**　**OHLao Craft UI `v1.41.0` + 首批 A+B 语义徽章与移动端底部导航**：升级 `@ai-design-system/*` 至 `v1.41.0`，引入无框点式 / 复合 / 静默 `UiBadge` 与移动端底部导航栏 `UiBottomNav`，同步清理历史无用组件与样式。

- **v2.6.4**　**全仓漂移审计收口（P0/P1 修复 + CSS 循环引用消除 + 开源卫生加固）**：① 修复 `globals.css` 同元素 3 节点边框变量循环引用（`--ops-style-border ↔ --ops-base-border ↔ --ops-surface-border`）与 `ops-back-to-top` 圆形按钮圆角被覆盖问题，修复 2 处损坏 Tailwind 类、修正 `sidebar.tsx` 无效 `hsl()` 阴影，补齐命令面板对 `third_party_relay` 密钥管理的识别，并统一全站默认参考汇率 `7.25`；② 清理后端硬编码私网容器名（改为通用单段 Docker 内部服务名识别 + 可选 `OPS_CPA_EXTRA_BASE_URLS`），清理测试与前端占位符中的私网 IP，扩展 `release.py audit` 对测试文件 CGNAT IP 的扫描并将 `check-css-layers.mjs` 正式接入 CI 与 `release.py verify`；③ 修复 `SERVER_BASE_URL` Viper 绑定缺失，对齐 `runTimeoutSeconds` / Redis 热态默认值与 Compose/示例配置，补齐 `.env.example` 关键变量并清理冗余内部草稿与死分支。
- **v2.6.3**　**侧栏逐项聚光动效与全站卡片悬停统一**：移除铺满整片侧栏的 `20rem × 11rem` 泛白光斑，改为逐项收紧的 `6rem × 2.5rem` 指针跟随聚光并新增左侧弹性强调指示条、图标底座轻弹与二级菜单展开缓入；全局统一卡片柔和悬停微光，为所有可点击 KPI 卡片增加右下角 `↗` 微标与悬停斜向轻移引导。
- **v2.6.0**　**上游单模型基准价安全同步到 Sub2API 分组 (`group.model_pricing`) + OHLao Craft UI `v1.38.0`**：① 上游模型广场新增「同步基准价」弹窗与单行「同步价」入口，支持选择目标 Sub2API 分组、来源渠道与上游分组，实时切换「上游标准价（推荐）/ 上游折后实价」（选折后实价且目标组倍率 ≠ 1× 时自动预警），并可一键勾选「仅同步偏离官价或缺失的模型」；② Dry-Run 差异预览逐项展示 `新增 / 更新 / 一致 / 跳过`，写回时增量合并保留分组内其他模型的既有自定义价与分段/分时定价，并自动拆分多模型组合条目防止冲突；③ 同步升级 `@ai-design-system/*` 至 `v1.38.0`（冷曜石深色阶梯、抗塑料发丝描边、极光呼吸令牌与滚动暂停原语）。
- **v2.5.14**　**彻底解决页面滚动卡顿 + 分组运营「倍率守卫豁免」开关正名**：移除滚动区内 `.ops-surface`/`.ops-kinetic-card` 的实时毛玻璃重绘，优化极光背景为纯 `opacity` 并在滚动期间自动暂停；将 `AppShell` 滚动记忆写入防抖 180ms（告别每帧同步 `sessionStorage` 阻塞），滚动时跳过指针微光测量并为分组运营长账号卡列表加上 `content-visibility: auto`；同时将账号卡片的开关标签明确统一为「倍率守卫豁免」（开=豁免、关=受倍率守卫保护），消除“关着像守卫已关”的歧义。
- **v2.5.13**　**深色冷曜石同色统一 + 谷歌极光呼吸背景 + 指针微光真正跟随 + 全站令牌去硬编码**：将深色画布/侧栏/卡片/浮起层全部统一到左侧栏同源冷曜石蓝灰阶梯，并清掉 `globals.css` 内 3 处遗留硬编码十六进制旧块；新增全令牌驱动的 16s 纯 GPU 谷歌多色极光呼吸背景；修复顶栏/侧栏/卡片微光因 CSS 变量在 `:root` 提前求值导致卡死在 `50% 50%` 的根因（现按像素坐标实时跟随鼠标并穿透嵌套按钮）；移除全局残余 `-1.5px` 悬停位移防字糊；重做全令牌驱动的 `36×20px` 整数像素哑光精密开关，并沉淀 `.ops-inset-tile` 统一内嵌数据格。
- **v2.5.12**　**状态监控渠道卡标签纯文字+状态点去胶囊（PR #63）+ OHLao Craft UI v1.37.1**：合并 PR #63，`PlatformBadge` / `FingerprintBadge` 新增无边框无底衬 `plain` 形态，状态监控卡片元信息行改为「平台 · ×倍率 · 账号数 · 余额 · 余量」纯文本分隔与状态点；同步纳入 OHLao Craft UI `v1.37.1` 语义动效/模糊令牌收口。
- **v2.5.10**　**全站 8px 精密同心圆角收口 + 字号可读性抬升 + 硬编码胶囊清零（设计系统 v1.35.0）**：将 `ios`/`glass` 全站控件圆角从 `999px` 统一收敛为精密 `8px`（外卡/顶栏/侧栏 `16px` → 内嵌盒/表格 `10px` → 按钮/下拉/分段器/导航 `8px` → 分段轨道 `11px` → 状态/倍率标签 `6px`），清零全站 `globals.css` 及 14 个组件中的硬编码 `999px`/`rounded-full` 胶囊与方角混搭；抬升全站 `text-xs`（`12→13px`）、`text-sm`（`14→15px`）及 10–11px 中文小字下限至 `12.5px`，渠道卡标题 `16px`、金额 `15px`；修复 CPU/内存微环悬停淡灰不可读、趋势图 30 天末两日期碰撞、工作台最近倍率变动第 4 行裁切与实扣核验 2 列宽幅排版。
- **v2.5.8**　**全站 18 页视觉深度巡检收口（顶栏孤儿收口 + 分段器/标签/按钮去塑料化 + 安全页深色锚点卡修复 + 设计系统 v1.34.0）**：为仅含右侧状态/操作/刷新按钮的页面（状态监控、智能调控、系统设置、自有号池、出站代理池等）新增桌面端顶栏 Portal 槽位并去重全局刷新/连接态；修复 `variant="ghost"` 与 `Segmented`/`RouteViewTabs` 误吃立体胶囊阴影导致的塑料药丸与选中双圈，升级为苹果/Linear 式扁平凹槽 + 单滑块；移除主按钮 `translateY(-.5px)` 与 `filter:brightness` 悬停文字发糊；全站状态徽章改哑光薄透，渠道平台改中性色点芯片，分组倍率芯片升级为单层精密键值条；修复安全防护深色锚点卡暗底暗字不可读问题，并顺手收口趋势图 X 轴日期防重叠、分组运营顶栏单行不折行与实扣核验 3 列卡片排版。
- **v2.5.6**　**浅色去水泥灰 + 7 处精密视觉细节收口**：重调浅色 `--muted`（去除 18% 掺黑水泥感）与左侧栏霜白轻磨砂底色；收紧 `ios`/`glass` 顶栏圆角至 `16px` 避免深色 KPI 卡片滚动露角；内缩「告警与急需处理」左侧提示条；对齐「资金与成本趋势」左右双 Y 轴刻度的垂直对齐线并消除裁切；清理「30秒」与「每行」双层嵌套胶囊；合并无筛选页 `PageHeader` 说明文与按钮为单行，消除空白行；精修「渠道管理」指标格与「分组运行态」4 格数据条圆角与发丝边。
- **v2.5.5**　**深色模式去塑料白框精修（阳极氧化暗度阶梯 + 顶部单边微光）**：修复 `ios` / `glass` / `liquid-glass` 设计在深色模式下沿用浅色 60% 纯白描边导致的塑料线框感；落地 7.5% 发丝边 + 顶部 8.5% 单边微光 + 外圈 1px 深黑贴边折射（Apple/Linear 双边质感），拉开深色画布→侧栏→卡片→控件四级暗度阶梯，并消除次按钮与侧栏选中态的亮白轮廓。
- **v2.5.4**　**视觉重量体系 + 丝绸钛灰与纯净顶部天光材质精修（合入并升级 #62）**：① 引入 `oklch` 视觉重量表面阶梯（4.5% 微主题调性丝绸灰画布 → 8.5% 阳极氧化定向光侧栏 → 纯瓷高光棱线内容卡 → 深色锚点主 KPI 英雄卡），彻底取代 sRGB 掺黑水泥死灰；② 移除发脏粗噪点与异色光斑，改用单源纯净顶部天光（Top Skylight）与高透清亮顶栏胶囊；③ 统一数字权重阶梯（750/680/560）与高对比四档语义状态色。
- **v2.5.3**　**UI 质感统一 + 图表密度 + 导航去重 + 五条 Issue 修复（合入 #50–#61）**：侧栏品牌区放大并将「快速跳转 Ctrl+K」下移至侧栏底部功能坞，消除顶栏与侧栏重复折叠按钮；趋势图换柱线组合并按容器实测宽重排防等比放大（#51），待核定渠道不判成本倒挂（#46）；时间窗常用档外露其余收更多下拉；全站说明文精简；后端修 Ollama 重复请求（#49）、NewAPI 北京时间账期（#48）、Sub2API 跨零点成本归属（#47），补齐全部单测与版本同步。
- **v2.5.2**　**精密仪器风侧边栏 + 全站统一画风 + 分组运营空分组/未分组治理与平台品牌图标（合入 #45）**：① 左侧导航栏升级为精密仪器风（浮起高光选卡 + 2.5px 品牌指示条 + 二级树线联动高亮 + 默认按当前模块展开 + 隐形无箭头微细滚动条 + 底座功能坞）；② 清理全站硬编码材质与圆角差异（移除 KPI 卡 `bg-muted/10` 灰框覆盖、消除 `Badge` 与 `ErrorIgnoreChips` 的 `rounded-full` 混穿、统一官方状态三列卡片与分组健康卡片层次）；③ 合入并增强 PR #45：分组运营展示空本地分组与未分组统计/处理/测活，统一激活分组口径，并引入 OpenAI / Anthropic / Gemini / Antigravity / DeepSeek / xAI 平台品牌图标徽章与同平台防误操作移入校验。
- **v2.5.1**　**全站页头与窄屏响应式收口**：① `PageHeader` 改为清晰的双层结构（主行固定标题与右侧状态/操作/刷新，筛选条独立成紧贴下方的紧凑行），彻底消除窄屏/分屏下标题右侧大片留白与控制栏孤立换行；② `Segmented` 与 `RouteViewTabs` 禁用折行并支持单行隐形横向滚动，消除 9 项监控时间窗口将「自定义」折成两行的问题；③ 修复 720px 窄屏顶栏右侧「退出登录」溢出裁切与 1280px 下 NewAPI 渠道卡片操作栏/延迟模型数折字。
- **v2.5.0**　**Sub2API 账号健康自愈 + NewAPI MySQL 只读与智能调控闭环 + 双主站联合视图**：① Sub2API 对接单账号测活、清错、解限流、一键恢复状态、账号健康分与防封体检面板，并在「编辑主实例 → 测试连接」支持受限 Scope Key（`adm_sc_`）权限分级探测与降级说明；② NewAPI 只读直连新增 **MySQL** 支持（`mysql://` 与 `user:pass@tcp(host:3306)/db`），统一 5 处只读查询为 PostgreSQL / MySQL 双 SQL 方言兼容并支持双库最小只读授权 SQL 一键复制；③ NewAPI 独立实例新增渠道局部编辑（分组/优先级/权重/模型白名单与映射，保护原 Key 不覆盖 + 一键拉取上游模型增量补齐）、启用渠道批量测速/刷余额及销售组倍率（`GroupRatio`）在线校准；④ 新增独立隔离的 NewAPI 智能调控巡检待办箱（成本倒挂移出/停用、24h 高报错降权/停用、停用渠道测速恢复）及执行审计与一键回滚；⑤ 双主站单渠道密钥页同屏展示对端主站绑定与并发叠加警告，综合总览新增「跨主站上游影响面」联合视图。
- **v2.4.0**　**全站配置与日常运营流程全面简化**：① Docker 默认持久化 `-config /app/data/config.yaml` 并补齐 Compose 环境变量透传，主实例弹窗支持直接填写/热切换 Sub2API 只读 PostgreSQL DSN 与 Admin API Key 及保存前「测试连接」；② 系统设置合并为「保存并生效」一步热重载，移除无效多实例开关、按需折叠 R2 远端配置；③ 通知渠道支持默认启用、弹窗内「测试发送」草稿验通与空态一键新建；④ 渠道表单默认免登录 Token 模式、低频项折叠、`api_compat` 编辑不再强制重贴 Key，上手向导准确识别 NewAPI 主站；⑤ 单渠道密钥支持「补齐缺 Key 并一步推送 Sub2API」、弹窗内就地「+ 新建本地分组」、自动预选单匹配目标组与对齐 OpenAI 根地址；⑥ 上游分组自动接入改为可点击上游分组标签（正则收入高级区），本地分组管理修复只读模式刷新并新增搜索/平台筛选，分组账号支持多选批量加入，货源弹窗自动扫描、可点选必需模型并修复上限四舍五入；⑦ 智能调控面板统一开关即点即保存语义，并在卡片 ① 外露应急保供放行开关。
- **v2.3.0**　**本地分组管理 + 上游分组自动复用与严格归属失效账号清理**：① 分组运营页新增「本地分组管理」弹窗（支持查询、新建、编辑名称/倍率/平台/状态及删除 Sub2API 销售分组，删除前校验组内无挂靠账号并受实例写隔离与 `SUB2API_SCHEDULER_WRITE_DISABLED` 保护）；② 上游分组自动接入支持可选巡检间隔、指定上游分组名过滤、自动复用已有未接入 Key（不重复建 Key）、草稿无副作用预览、可选同步上游 Key 名与本地账号显示名；③ 统一 OpenAI 上游 `base_url` 不再强制追加 `/v1`（由 Sub2API 自动补齐）；④ 孤儿密钥改仅报警提示，新增「清理失效账号」严格限定仅删除带本渠道 `ops_channel_id` 归属标记且确认上游非空失配的 OPS 账号（带 `AlertDialog` 预览确认，不纳入 `action=all`）。
- **v2.2.0**　**单密钥模型白名单/映射编辑 + 上游分组自动接入与密钥运维闭环**：① 全网密钥池支持点击单条密钥直接编辑模型白名单与别名映射（支持 `SUB2API_SCHEDULER_WRITE_SCOPES=model_mapping_edit` 细粒度写权限、按需拉取上游模型不回滚本地手动删除、防同名/白名单冲突）；② 单渠道密钥页新增「上游分组自动接入」策略（观察/执行模式、正则过滤、孤儿密钥清理、10 分钟周期巡检）与「Key 维护」（缺 Key 补齐、同组重复去重、失效/孤儿 Key 清理），并在空分组响应与 Sub2API 断库时强制 fail-closed 防误删；③ 分组运营页新增上游分组健康快照、改名/删除识别与分组账号管理弹窗（支持按平台过滤加组、移组与删除账号，全站统一 `AlertDialog` 确认）；④ Sub2API 模型广场支持缓存复用与有界并发按 Key 补全缺失模型列表。
- **v2.1.0**　全网密钥池支持手动同步上游模型。逐账号预览差异，按模型跨账号勾选，确认后仅追加所选模型，保留已有别名和通配规则。空映射账号需单独选择。
- **v2.0.3**　清理全站 20 处页面顶部 `PageHeader` 冗长静态副标题说明文（保留实时状态数字摘要），收紧首屏垂直空间，让所有工作台页面保持一致的清爽单行标题栏。

- **v2.0.2**　修复 NewAPI v1.0 真实生产联调中发现的 3 处边界：① 站点探活遇到 `HEAD /api/status` 返回 `404`/`501` 自动回退 `GET`，兼容 NewAPI v1.0 仅注册 `GET /api/status`；② 修正管理端地址解析优先级（表单临时测试地址 > `collector_url` > 凭据内嵌旧 `base_url` > `url`），避免旧密文残留地址覆盖新配置；③ NewAPI 货源扫描与连接测试上游不可达时改为返回 `503` 并携带完整排障原因，避免被 Cloudflare 改写为无上下文的 `error code: 502`。

- **v2.0.1**　**NewAPI 双通道混合接入与全站开源配置体验升级**：① NewAPI 实例取消 Admin API 与 PostgreSQL 只读互斥三选一，改为双通道并存与增量合并（互不覆盖、支持独立清除与现状回显），新增新建前连接测试、5 张核心表只读权限自检与一键复制最小授权 SQL；② 修复 NewAPI 准入与货源未读 `options.GroupRatio` 组默认倍率、PG 模式无 24h 遥测及本地「保存规则」被远端只读连坐禁用的 3 个缺陷；③ 全站不支持功能按架构分级收口（单 NewAPI 模式自动收起 Sub2API 专属设置与订阅阈值、纯上游模式精简侧栏、非密钥管理协议优雅拦截、只读写操作统一提供「补充 Admin API」直达入口），并打通上手向导与系统设置的直达主站弹窗。

- **v2.0.0**　**2.0 里程碑大版本**：全栈收口 **Liquid Glass 液态玻璃** 材质体系与五类专属语义动效图表（0px 悬停零跳动、零回弹平滑折叠、柔光玻璃徽章与空白区压实）；上线 **NewAPI 主站三层渠道自动匹配**（PostgreSQL 只读多 Key/多销售组精确匹配 + 老版 Admin API 探测 + v1.0 熔断与行内一键认领/推送新建渠道）；合入原生微信推送通道 **PushPlus** 与 **Server酱 Turbo**（PR #41）；全仓文档、页面与后端连接器彻底去厂商名收口为通用「第三方开放协议」；上线从演示账号登录页起跑的 **GitHub Pages 免费全站交互演示**（16/16 路由零报错）。

- **v1.19.4**　NewAPI 密钥工作台与全网密钥池支持三层渠道自动识别（PostgreSQL 只读直连多 Key/多销售组精确匹配、老版本 Admin API 安全探测与 v1.0 `403` 熔断、同域名一键 `认领 #ID` 建议），并新增行内「关联已有渠道 / 推送新建渠道」弹窗；简化顶栏单级页面标题、升级 OHLao Craft UI `1.28.2`、修复运行监控环图数字截断，并上线 GitHub Pages 免费在线交互演示站与新版文档截图。

- **v1.19.0 ~ v1.19.3**　全新 **Liquid Glass 液态玻璃** 材质校准与五类专属语义交互图表（游标差值带、弹性哑铃、发光弧环、10×10 磁力点阵、现金流瀑布桥）；全站实现 0px 悬停零跳动、零回弹平滑折叠、柔光液态玻璃状态胶囊与三处卡片空白区压实；同步接入 GitHub Pages 免费在线交互演示。
- **v1.17.0 ~ v1.18.x**　全面扩展多协议上游连接器：新增通用 **OpenAI / Anthropic / Gemini 兼容协议**、**第三方开放协议**、**Ollama Cloud** 协议与通用爬虫自动登录保活能力，补齐前端登录页与各页面九大交互标准细调。
- **v1.14.0 ~ v1.16.x**　全量审查与社区 Issue / PR 收口，上线控制台**一键检测并升级版本**闭环，加固多主站模型覆盖与备用货源同步。
- **v1.12.0 ~ v1.13.x**　新增上游分组变动提示、增强打码与新上游鉴权兼容、优化高并发采集退避与缓存一致性。


<details>
<summary>历史版本更新记录（v1.1.0 ~ v1.11.6）</summary>

- **v1.11.6** 经营分析的 Sub2API 在线支付按订单实付金额汇总，赠金单独列示。部分退款按订单到账额的退款比例折算实收。
- **v1.11.5** NewAPI 复用备用渠道和审批放量时支持按渠道二次验证。动态码只用于本次核验，校验失败保留停用状态。
- **v1.11.4** 同一上游账号可分配不同 Key 给各主站。NewAPI 合并并发登录与续期，按上游限流提示退避。修正余额刷新、渠道日志识别和小额扣费汇总。
- **v1.11.3** 顶栏直接切换主站，双站可在系统设置中开启只读综合总览。按主站隔离上游渠道、密钥、报价、同步、备用货源与浏览器缓存。双站调用渠道 API 时通过 `X-OPS-Instance` 指定 `main` 或 `site:<id>`。
- **v1.11.2** 仅源码标签，未发布镜像，升级请使用 v1.11.3。
- **v1.11.1** 修复主站配置测试遗留的数据库地址覆盖，确保九种组合只连接隔离测试库。v1.11.0 未发布镜像。
- **v1.11.0** 单 NewAPI、单 Sub2API 及双主站按实例管理货源与上游号池。新增分站核账、存量货源发现、模型覆盖和保守毛利校验。NewAPI 支持复用或创建停用渠道、撤回备用和独立审批放量。详见[接入指南](docs/newapi-integration.md)。
- **v1.10.1** 安全防护中心降噪与精准归因升级：① **在线充值 `PAY-*` 兑换码误报消除**：排除 `redeem_codes` 中由 Sub2API 在线支付回调自动写入且可与 `payment_orders` 同用户 `COMPLETED/PAID/REFUNDED` 订单（含金额与赠金上限）交叉核验通过的 `PAY-*` 正常充值入账记录，避免大额在线充值被误报为「高额兑换码变动」；若存在无匹配已完成订单或金额不符的孤立 `PAY-*` 记录则升级为高危告警（`unmatched_payment_redeem`），并修正大额订单说明文案中的订单号格式。② **陌生 IP 关联 `audit_logs` 与已禁用账号状态**：关联 `audit_logs` 历史成功登录以区分活跃老客户与陌生 IP（活跃老客户 `<60/min` 失效 Key 重试归类为 `old_client_retry` 不拉响爆破告警，`≥60/min` 标记为 `old_client_burst` 慎封提示并展示绿色「关联活跃用户」徽标；已禁用/已删除账号绝不参与豁免）；登录爆破联动 `users.status` 与软删除状态，非管理员禁用/删除账号降级为 `info` 并弱化徽标；放宽 UA 采集长度（`64 → 160`）并收紧浏览器 UA 疑似撞破判定（`≥12 且 >2×成功`）以减少正常用户重复登录误报。

- **v1.10.0** NewAPI 全栈闭环与单 NewAPI 独立主站模式上线：① **NewAPI v1.0 协议与上游连接器闭环**：完整适配 NewAPI v1.0 JWT 登录与 `/api/user/auth/refresh` 无感续期、统一按 `quota_per_unit` 换算 USD 额度语义、归一化 `sk-` 裸/掩码密钥匹配、补齐充值账本（`/api/log/self?type=1`）与消费明细采集及日结防清零/防截断保护；修复 Key-Only 费率与用量采集、`/api/token/search` 按名检索、状态切换走 `?status_only=true` 及局部编辑防丢字段，并修复模型广场负数内置 `vendor_id`、`cache_ratio` 与 `auto` 分组说明解析。② **自建 NewAPI 多实例隔离与读写闭环**：单站独立加密凭据支持**免数据库 Admin API 模式**（访问令牌 / 管理员账密自动续期）与**单站独立 PG 只读 DSN**，彻底解决多实例串库；新增测试连接、渠道一键启停（兼容 v1.0 `POST /api/channel/{id}/status` 与 v0.x）、测速、刷新余额、`/runtime/alerts` 专属异常与停用渠道恢复视图、`/pools` NewAPI 渠道号池采集及 5 分钟后台定时站点巡检。③ **单 NewAPI 独立主站全功能工作台**：无 Sub2API 时自动识别并切入主 NewAPI 实例，解除 `/channels/keys`、`/channels/key-hub`、`/ledger/recharges*`、`/pools` 四个通用页硬拦截；新增 `/analysis` 经营总览、`/analysis/channels` 渠道毛利排行（自动剥离管理员自用并关联 OPS 上游折扣率）、`/ledger` 自然日日结与 CSV 导出，以及 `/status` 24 时段渠道健康柱 / 延迟 / 吐字 TPS 与 OpenAI / Anthropic / Google 官方状态双轨对照。④ **文档与仓库排版升级**：重构 `README.md` 导航路由速查为防折行 3 列布局，并新增 NewAPI / Sub2API 搭配方案与完整指南 [docs/newapi-integration.md](docs/newapi-integration.md)。

- **v1.9.3** 安全防护中心升级：抓出真实撞库目标账号与客户端证据、自动聚合并降噪不存在默认邮箱盲扫、支持 7 天 / 30 天长窗口：① **精准还原「撞什么、撞哪个账号」**：从 `audit_logs.request_body` 提取登录目标邮箱并联动 `users` 表判定真实站内账号（含 User ID / 角色 / 是否撞破成功）或不存在默认邮箱，同步采集命中路径与客户端 UA，并在告警卡与可疑 IP 榜直显目标账号、来源 IP、UA 及一键复制 `/24` 聚合 Nginx 封禁规则；② **消除盲扫默认邮箱刷屏**：将多代理 IP 盲扫 `admin@sub2api.local` 等不存在邮箱自动聚合成单条「提示」总览卡，仅在命中站内真实账号（尤其是管理员账号或出现失败后成功登录疑似撞破）时才按目标账号拉响高危/严重告警；③ **放长监控时间窗口至 `7d / 30d`**：新增「7 天 / 30 天」长周期视角，同步完成多表阈值长窗口校准（批量注册、人工调账、Key 多网段复用与支付取消刷单）及长周期查询超时/缓存优化，并修复 `occurrence_count` 在旧事件无新增命中时仍随巡检递增的问题。

- **v1.9.2** 安全防护雷达默认 24 小时与实盘流量降噪校准、`AI-Design-System v1.23.0` 升级：① **全链路默认 24 小时窗口**：后端解析、定时巡检与前端安全页/工作台默认切换为 `24h`（保留 `15m / 1h / 6h` 按需切换）；② **实盘样本降噪校准**：移除正常高频业务调用入榜/标高危逻辑并对老客户偶发低占比错误增加良性豁免，消除正常付费用户误报；按统计窗口弹性缩放阈值并引入峰值流速门控（区分真实 DDoS / 高频 Key 字典爆破与低速匀速脚本重试）；拆分 `auth.login` 登录密码爆破与 `auth.token.refresh` 过期标签页刷新并统一撞库归因与短时阈值文案；Key 多 IP 复用自动排除 Cloudflare 边缘 IP 并按 `/24`（IPv6 `/48`）归并；低速旧分组探测、日常人工调账与已平息超 2 小时的历史瞬时告警均做降噪分级；③ **外观组件升级**：升级 `@ai-design-system/*` 至 `v1.23.0`，适配外观选择器与主题预览。

- **v1.9.1** 开源品牌与脱敏收口、安全可疑 IP 精准归因、模型广场采集完整性保护：① **安全防护可疑 IP 证据化精准归因**：拆分 `invalid_api_key` / `api_key_disabled` / `api_key_required` 三类拒绝原因，叠加 `ops_ingress_reject_aggregates` 单分钟真实峰值/活跃分钟桶/路径族、近 30 天 `usage_logs` 历史正常调用及可选 `ops_error_logs` Key 前缀/已删 Key 归属，彻底替换模糊猜测文案，精准区分「老客户端失效 Key 重试」「已停用 Key 持续调用」「无鉴权裸请求」「失效 Key 匀速重试（陌生 IP）」与「高频 Key 爆破/字典扫描」，并按真实爆发速率分级；② **模型广场采集完整性保护（吸收 PR #12 核心改进）**：在 NewAPI / Sub2API / 第三方连接器补齐分页截断、业务失败（NewAPI `success:false`、Sub2API 缺 `code`）与空条目信号检测，采集不完整时保留上次目录避免误报下架，同时兼容空分组与重复条目幂等去重；③ **开源命名统一为 `OPS` 与隐私审计加固**：默认应用标题、导出文件名、默认密钥前缀、操作审计与文档统一收口为 `OPS`（100% 兼容历史路由、表名与已暂停账号前缀），移除源码默认个人邮箱兜底与测试夹具真实站点名，并在 `scripts/release.py audit` 新增个人邮箱与本地路径防泄漏检查。

- **v1.9.0** 全栈压实收口大版本——模型广场峰谷官价精准化、侧边栏方案 B 整合、全站 KPI 联动、数据库索引/增量写/清理闭环与批量采集可靠性全面升级：① **上游模型广场精准度与闭环**：主站官价尺支持多档合法标准价（修复 DeepSeek 高低峰 2/8 vs 1/4 误标红，改标蓝绿「峰谷官价」并正常折算倍率）；拦截单边缺输出价（`stdOut=0`）虚低倍率篡夺最低价；修复命名空间厂商前缀剥离（`MiniMaxAI/MiniMax-M2.5`、`Qwen/Qwen3-14B` 统一聚合与对齐官价）；增加空返回不清空历史基线保护、`:free` 免费模型保护、按次/第三方统一币种比价、NewAPI 补全倍率/缓存价变更检测、端点排序防抖与 72h 异动去闪断；支持 `EventModelCatalogDrift` 涨价/下架通知闭环。② **侧边栏压实与全站交互收口**：渠道管理子菜单由 7 项整合为 4 项（渠道列表 / 密钥管理 / 上游模型广场 / 倍率与调价），配对页面顶部增加统一 `RouteViewTabs` 双视图切换且 100% 兼容旧 URL 与 `Ctrl+K`；修复模型广场→密钥池深链多词 AND 搜索、安全页 `/settings?tab=upstream` 直达、倍率弹窗实时刷新、操作列宽度溢出、404 兜底路由、前端 10 处空值防白屏、键盘无障碍与长文本 Tooltip；为订阅账、状态监控、倍率核验、渠道毛利、充值账本、自动调价、号池、历史日结、经营分析等全站页面补齐 `KpiMetricCard` 点击联动。③ **后端稳定性、口径与解耦**：修复 3 处必现 JSON `null` 切片与 `ohlao_runtime.go` 克隆；修复每月 1 日历史日结混入 `monthly_adjustment`、折扣渠道误报倒挂、热态监控错误率分母可超 100%；统一兼容 `SUB2API_ADMIN_URL` / `SUB2API_ADMIN_BASE_URL` 并补齐生产编排模板；解耦 `autopilotMutationMu` 持锁外网 HTTP（消除 10 分钟巡检阻塞手工点待办/调价）。④ **报错降噪、并发采集与数据库层压实**：建立结构化 `ErrorKind`（`404 Model plaza is not enabled` / 无公告 / 第三方协议等预期不支持优雅降级 + 24h 负缓存，不再刷 WARN 和假黄条；Cloudflare WAF 403 与只读 Key 403 不再误触发重登和付费打码）；新增 `EventLoginFailed` 冷却与瞬时故障连续 2 次升级缓冲；新增代理 LRU 池化 Transport、按 Host 并发限流、全连接器 429 `Retry-After` 与瞬时 GET 重试、45s `singleflight` 渠道密钥共享缓存与模型广场/历史成本并发采集；数据库补齐 15+ 高频复合索引、模型广场增量 Diff 写、KeyHub 单事务批量 Upsert、`Channels.Delete` 全表级联清理、6 张无上限运营表定时分批清理及 SQLite PRAGMA / `wal_checkpoint` / `incremental_vacuum` 维护。

- **v1.8.11** 修复「经营总览」零点空数组崩溃、上游模型广场按钮样式丢失与 KPI 指标卡全线可点击联动：① **修复 `/analysis` `Cannot read properties of null (reading 'length')` 崩溃**：`cloneOHLaoCashflowSnapshot` 与分组状态缓存克隆改用既有 `cloneSliceNonNil`，修复 Go `append([]T(nil), emptySlice...)` 在跨零点无充值时将空切片变为 `nil`（JSON `null`）的缺陷；同步在 `analysis-page.tsx`、`todayMargin`、模型广场与智能调控页面补齐前端空数组防御；② **修复 `Button asChild` 导航按钮样式丢失**：抽离共享 `RouterSafeLink`（`forwardRef` + 完整透传 `className` / `...props` + `withAppBase` 子路径前缀），替换上游模型广场与智能调控的局部封装，彻底修复「全网密钥池 / 倍率守护 / 倍率核验」按钮无边框、图标文字换行问题；③ **KPI 指标卡全线支持点击联动**：升级 `KpiMetricCard` 支持 `onClick` / `active` / 键盘与无障碍按钮语义，在上游模型广场（6 张）、全网密钥池（6 张，新增 `linked` 筛选）与智能调控（6 张）全部接入一键切换视图或精准筛选联动。

- **v1.8.10** 校正「上游模型广场」（`/channels/models`）核心计价展示与官价对照体系：① **主显上游标准价、未单标显「默认官价」**：不再把分组倍率与模型基准价混乘遮盖原价，明确展示每条报价的上游标准每百万价（未单独标价的上游显「默认官价」并按 `1.0×` 官价直接参与等效倍率排序）；② **对接主站基准官价尺 + 偏离官价自动标红**：自动拉取并缓存主站 Sub2API `/api/v1/model-plaza` 作为权威基准官价（未上架模型兜底多渠道共识与官方价），凡上游标准价与基准官价不一致的一律整格标红并标注偏差倍数（如 `高于官价 +33.3%`、`高于官价 4.00×`、`低于官价 0.50×`），同时自动换算「折合官价倍率 = 分组倍率 × 标准价系数」，并新增顶部「偏离官价」KPI 与一键筛选；③ **国产模型换算口径识别**：自动区分国产模型（DeepSeek / Kimi / GLM / MiniMax / Qwen / 豆包等）主流 **1:1 人民币直标** 与 **美元汇率折算（÷7）** 口径，避免将 1:1 国模按美元官价误标红，同时精准标红非 1:1 汇率折算与半价/翻倍标价。

- **v1.8.9** 重构升级「上游模型广场」（`/channels/models`）为跨渠道聚合比价、异动追踪与密钥池联动工作台：① **跨渠道聚合比价与折后实价**：默认按模型大小写不敏感聚合（线上 1,525 条报价收敛至 ~333 个模型），点击展开各渠道×分组比价子表并按折后单价自动排序标出「最低价」与跨渠道价差倍数；修正 Sub2API 分组倍率（`rate_multiplier` / 独立生图与视频倍率）与渠道折扣率折算，同时启动自动幂等推断与回填历史厂商（彻底修复厂商为 0）；② **颜色区分的异动追踪**：新增 72 小时高亮保留与 14 天变更流水表（`upstream_model_changes`），对每次抓取发现的涨价（红）、降价（绿）、新增（蓝）、配置变更（琥珀）与已下架（灰红删除线）以左色条与语义徽章清晰标注；③ **站内深度联动与全自有组件重构**：实时关联全网密钥池快照与 Sub2API 接入状态（已接入账号数 / 预备池 / 健康态 / 最优价未接入机会），支持一键深链跳转单渠道密钥（自动定位渠道并筛选分组）、全网密钥池与上游倍率核验；全面改用 `PageHeader`、`KpiMetricCard`、`Segmented`、`Select`、`SearchInput`、`Table`、`DataPagination`、`CopyButton`、`EmptyState` 与 `usePageCommands` 设计系统组件。

- **v1.8.8** 合入上游模型广场与第三方媒体开放 API 连接器（PR #5）并全面降噪升级智能调控（`/autopilot`）：① **模型广场统一抓取与第三方连接器**：新增 `/channels/models` 模型广场页与小时级自动抓取（支持 NewAPI `/api/pricing`、Sub2API `/api/v1/model-plaza` 及第三方开放 API），补齐跨 PostgreSQL 大小写不敏感检索、调度器停机定时器清理、渠道重名 409 防护与暗色主题适配；② **智能调控 6 项降噪与分组编排锁**：优先级倒挂由逐账号裂变改为「1 组 1 条」按成本分梯队整组重排与整组回滚（修正反向标题、尊重同价并列轮询与相对顺序，支持分组级「锁定/解锁编排」）；双向排他隔离 `image`/`kiro`/`cursor`/`aws` 专有模态，杜绝生图 Key 错配对话组备胎或套利；过滤无活跃账号且近 7 天无流量的空壳/测试分组；常态无备胎单点上游回归「分组体检矩阵」不再在待办箱常驻刷屏，并修正无执行动作项按钮语义；豁免已排低优先级且不亏本的异构兜底号免受贵杂号误报；为客户样本亏损/低毛利增加最小金额门槛（亏损 `≥ ¥0.35` / 低毛利扣费 `≥ ¥1.00`）并在巡检时即时自愈消解过期旧待办。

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

- 交流 QQ 群：**260789529** · [GitHub Issues](https://github.com/ohlao/ohlao-ops/issues) · 作者：**ohlao** · 协议：[MIT](LICENSE)
