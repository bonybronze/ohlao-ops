# OHLao Ops

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Author: ohlao](https://img.shields.io/badge/Author-ohlao-111827.svg)
[![Release: v0.3.0](https://img.shields.io/badge/Release-v0.3.0-059669.svg)](https://github.com/margetrp-hub/ohlao-ops/releases/tag/v0.3.0)
![QQ交流群: 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

面向 **API 中转站长群体** 打造的开源运维、倍率守护、动态调度与经营核账工作台（MIT License）。

无论你是刚搭建完第一个中转站、需要盯住十几个上游面板的余额和倍率变化，还是已经接入 Sub2API 运行上百个号池与渠道账户，**OHLao Ops** 都能让你在 3 分钟内拉起一套开箱即用的可视化控制台——覆盖 **Recharts 多维监控、对齐 Sub2API 的可选错误忽略、24 时段分组健康状态、保留人工开档位控制权的温和智能调度、倍率防倒挂保护与全链路现金流核账**。

> 支持通过环境变量 `APP_TITLE` 自定义站台品牌名（默认 `OHLao Ops`），支持与任意版本 **Sub2API / NewAPI** 及纯上游多站组合运行。

![OHLao Ops 运行总览 — 请求/错误/首字延迟趋势与多维监控图表](docs/images/runtime-overview.png)

---

## 核心能力与解决的站长痛点

| 站长日常痛点 | OHLao Ops 解决方案 |
| --- | --- |
| **监控告警被客户端 4xx、模型 404 刷屏，看不清真实上游健康度** | **对齐 Sub2API 的可选错误忽略过滤 + Recharts 图表**：默认忽略 `client_4xx`、`model_404`，按需开关 `recovered_200` 与 `rate_limit_429`（跨页持久化同步）；以请求/错误/P90 TTFT 组合趋势图、调用构成环形图、P50/P90 延迟分组柱图、请求/缓存分布双环图与 Top 8 错误指纹聚类直观呈现真实健康率。 |
| **多分组跑满后偶发抖动，不确定是单个节点慢还是整组不可用** | **24 时段分组健康状态监控 (`/status`)**：按 `1h / 6h / 24h` 窗口渲染 24 根绿/橙/红时段健康柱条，支持错误过滤重算与下钻分组账号明细；管理端接口严格执行 JWT 鉴权。 |
| **全自动强控调度容易误杀主力保供账号、触发雪崩熔断** | **保留站长手动开档位的温和智能调度 (`/scheduler`)**：由站长自主把控档位开关（`observe` 演练 / `priority` 调权 / `full` 调权+临停）；持续 `429` 仅平滑降级至退让优先级而严禁直接熔断，无上游码 `499`/EOF/超时归类软错误容错，支持 `balanced`（25–80）与 `performance`（20–50）连续梯度评分与一键回滚人工基线。 |
| **上游突然改分组倍率，来不及调价直接倒挂亏本** | **倍率守护引擎 (`/rates`)**：实时扫描对比上游渠道与本站倍率，倒挂立即自动保护（暂停/豁免可调），并展示 5 类未知归因明细（`unmapped_key` / `missing_upstream_ratio` 等）。 |
| **账面消耗毛利与实际资金回笼对不上，CDK/人工/赠金混在一起** | **经营分析与现金流三口径闭环 (`/analysis` & `/ledger`)**：集成多周期毛利与渠道累计排行，现金收支口径支持 `CDK 兑换` / `管理员手动` / `赠金` 三枚持久化开关实时重算净现金流，配套历史日结、外购成本抽屉、套餐账与充值汇总/明细。 |
| **刚起步只想监控几个上游站，不想配重型数据库与 Sub2API** | **零门槛双轨部署**：不接 Sub2API 也能直接跑纯上游余额与倍率监控，提供 **PostgreSQL 18**（生产首选）与 **SQLite**（单文件 10 秒拉起）双数据库支持。 |
| **界面标签层层套娃、打码平台余额欠费了才发现** | **统一单栏工作台与多主题系统**：收拢全局与设置内部横向冗余 Tab 至左侧统一单栏导航；验证码服务页置顶高亮「可用总余额」；顶栏支持 **Base / Geist / Astryx / Industrial** 四套设计语言及四套配色深浅色无缝切换。 |

---

## 界面预览

> 以下截图均基于真实构建界面与 100% 脱敏演示数据渲染。

### 1. 运行总览：Recharts 多维趋势、调用健康构成与错误忽略开关
支持自由勾选 `client_4xx` / `model_404` / `recovered_200` / `rate_limit_429` 实时重算窗口健康度，同屏联动请求与 P90 TTFT 柱线趋势、调用构成环图、P50/P90 延迟柱状图、请求类型/缓存命中双环图及分位运行态明细：

![OHLao Ops 运行总览](docs/images/runtime-overview.png)

### 2. 分组状态监控：24 时段绿/橙/红健康趋势条
按平台与关注度排序展示全部业务分组的在线可用率、近时段请求/错与 P90 TTFT，点击任意卡片即可下钻组内账号列表：

![OHLao Ops 24 时段分组状态监控](docs/images/group-status.png)

### 3. 智能调度工作台：保留手动开档位 + 5 维状态微条概览
保留站长对每组档位与调权基线的完全掌控，温和执行 429 平滑降权与软错误容错，支持一键恢复人工基线与按需 AI 顾问评估：

![OHLao Ops 动态智能调度](docs/images/scheduler.png)

### 4. 经营分析与现金收支闭环：三口径实时开关 + 渠道收支对比
打通消耗利润核算与现金流实收（在线支付 / CDK 兑换 / 管理员手动 / 赠金开关），同步追踪自建号池扣费与 Top 渠道收支毛利：

![OHLao Ops 经营分析与现金收支](docs/images/analysis.png)

### 5. 统一单栏系统设置与验证码余额高亮
左侧单栏收拢基础配置、调度、策略、上游、代理、备份、通知渠道与打码服务，置顶展示各打码平台可用总余额与消耗明细：

![OHLao Ops 统一单栏系统设置与验证码余额](docs/images/settings.png)

---

## 工作区结构一览

1. **总览 / 首页 (`/`)**：全站余额汇总、余额与成本曲线、近期倍率变更提醒、上游公告与新手 3 步引导。
2. **实时监控（二级导航）**
   - **运行总览 (`/runtime`)**：Recharts 组合趋势图、运维健康双图、资源与缓存双环图、分组运行态及服务端负载。
   - **异常与热态 (`/runtime/alerts`)**：Top 8 错误指纹聚类卡（区分真实上游与已忽略噪声）、热态号池与最新错误日志明细。
   - **状态监控 (`/status`)**：各分组 24 时段健康柱条与可用账号率实时巡检。
   - **号池管理 (`/pools`)** & **代理池 (`/proxy-pools`)**：自建号池与出口代理健康度管理。
3. **动态调度 (`/scheduler`)**：人工档位开关、策略参数与连续评分梯度、分段告警、基线回滚与 AI 顾问。
4. **渠道与倍率**
   - **倍率守护 (`/rates`)**：全局守护状态、上下游倍率倒挂检测表与 5 类未知归因排障。
   - **渠道管理 (`/channels`)**：NewAPI / Sub2API 多上游接入、Turnstile 验证码绑定与代理配置。
5. **经营与财务（二级导航）**
   - **经营分析 (`/analysis`)** & **渠道毛利排行 (`/analysis/channels`)**：多周期收支利润结构、现金流三口径开关与渠道排行导出。
   - **财务核账 (`/ledger`)**：历史日结 (`/ledger`)、套餐账 (`/ledger/subscriptions`)、充值汇总 (`/ledger/recharges`) 与充值变动明细 (`/ledger/recharges/events`)。
6. **全局设置 (`/settings`)**：统一单栏承载系统配置（7 项分类）、通知路由（Telegram / 飞书 / 钉钉 / 企业微信 / Webhook / Email）与验证码服务余额监控。

---

## 3 分钟快速开始

### 模式 A：轻量单文件试跑（SQLite，无需额外数据库）

适合个人测试、刚起步的小中转站或纯上游余额/倍率监控：

```bash
cp .env.example .env
# 在 .env 中至少设置强随机 APP_SECRET 与 ADMIN_PASSWORD
docker compose -f docker-compose.sqlite.yml up -d
```

启动后访问 `http://localhost:8080` 即可登录使用；数据保存在本地 Docker 卷中。

### 模式 B：标准生产部署（PostgreSQL 18，推荐）

适合高频采集、全量历史流水核账与长期生产运行：

```bash
cp .env.example .env
# 修改 .env 中的 POSTGRES_PASSWORD、APP_SECRET、ADMIN_PASSWORD
# 如需启用 Sub2API 联动，取消注释并填入 SUB2API_DATABASE_DSN / SUB2API_ADMIN_URL / SUB2API_ADMIN_API_KEY
docker compose up -d
```

或直接拉取 GitHub Container Registry 官方多架构镜像（`linux/amd64` / `linux/arm64`）：

```bash
docker pull ghcr.io/margetrp-hub/ohlao-ops:latest
```

- 完整环境变量与目录说明请见 [`.env.example`](.env.example) 与 [`config.example.yaml`](config.example.yaml)。
- 详细部署教程、子路径挂载及 HTTPS 反代示例请参考：
  - [快速上手指南](docs/quickstart.md)
  - [Sub2API 深度集成说明](docs/sub2api-integration.md)
  - [Nginx / Caddy 反向代理模板](docs/reverse-proxy.md)
  - [系统架构说明](docs/architecture.md)

---

## 默认安全与加固机制

- **登录防爆破限流**：`backend/auth/ratelimit.go` 针对客户端 IP 启用滑动窗口保护（10 分钟内连续失败 10 次触发 HTTP `429 Too Many Requests` 与 `Retry-After`）。
- **管理端点强制鉴权与公网边界隔离**：`/api/ohlao/admin/*` 与写入操作强制要求有效管理员 JWT，严禁纳入免鉴权白名单；子路径反代可按需直接阻断未受控探测路由。
- **HTTP 安全基线**：全局注入 `X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy` 及 `10MB` 请求体保护上限。
- **能力降级感知**：通过 `GET /api/system/capabilities` 动态识别数据库模式、Sub2API 连接状态与写权限开关，绝不在公开页面暴露服务端机密凭据或环境覆盖密钥。
- 安全漏洞上报流程详见 [SECURITY.md](SECURITY.md)。

---

## 本地开发与验证

### 环境要求

- Go `1.24+`（或兼容 Go toolchain）
- Node.js `22+` & `pnpm 9+`
- Python `3.10+`（运行本地一站式校验、隐私审计与发布规划脚本）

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

# 3. 本地一键完整验证（隐私扫描 + Go + 前端测试与构建）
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
