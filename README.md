# OHLao Ops

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

面向 **API 中转站长群体** 打造的开源运维、倍率守护、动态调度与经营核账工作台（MIT License）。

无论你是刚搭建完第一个中转站、需要盯住十几个上游面板的余额和倍率变化，还是已经接入 Sub2API 运行上百个池子与渠道账户，**OHLao Ops** 都能让你在 3 分钟内拉起一套开箱即用的可视化控制台，告别“上游悄悄改倍率导致倒挂亏本”“多渠道对账全靠 Excel 手工核”“节点挂了半天不知道”的日常焦虑。

> 支持通过环境变量 `APP_TITLE` 自定义站台品牌名（默认 `OHLao Ops`），并支持与任意版本及未接入 Sub2API 的纯上游站点组合运行。

---

## 核心能力与解决的站长痛点

| 站长日常痛点 | OHLao Ops 解决方案 |
| --- | --- |
| **上游突然改分组倍率，来不及调价直接倒挂** | **倍率守护引擎**：实时扫描对比上游渠道与本站倍率，倒挂立即自动保护（暂停/豁免可调），展示 5 类未知归因明细（`unmapped_key` / `missing_upstream_ratio` 等）。 |
| **分析盈利与核对日常流水搅在一块，越看越乱** | **7 入口清晰信息架构**：将「经营分析」与「财务核账」独立，「实时监控」与「动态调度」独立，「倍率守护」与「渠道管理」独立。 |
| **刚起步只想监控几个上游站，不想配重型数据库与 Sub2API** | **零门槛双模式**：不接 Sub2API 也能直接跑纯上游监控，首页提供「3 步上手引导」；支持 **PostgreSQL 18**（生产首选）与 **SQLite**（单文件 10 秒拉起）双轨数据库。 |
| **页面这里圆角那里直角，长期盯着面板很疲劳** | **统一设计语言**：原生消费 MIT 开源设计系统 `@ai-design-system/*@0.7.0`，顶栏支持 **Base（默认圆润）/ Geist（墨界）/ Astryx / Industrial** 四套设计语言 + 四套配色深浅色无缝切换。 |

---

## 七大独立工作区一览

1. **总览 / 首页 (`/`)**：全站余额总览、成本与利润曲线、倍率变更告警、上游公告速览与新手 3 步引导。
2. **监控与调度**
   - **实时监控 (`/runtime`)**：上游号池 / 账号在线状态、采集心跳与实时错误日志。
   - **动态调度 (`/scheduler`)**：支持演练观测 (`observe`) / 自动调权 (`priority`) / 调权+临停 (`full`) 三档健康策略、保守/平衡/激进预设、分组灰度开关、`half_open` 主动探活、低余额前瞻降权、一键回滚人工基线与按需 AI 顾问建议一键采纳。
3. **渠道与倍率**
   - **倍率守护 (`/rates`)**：全局守护状态概览、上下游分组倍率对比表、一键定位异常渠道与 Key 映射缺口。
   - **渠道管理 (`/channels`)**：NewAPI / Sub2API 等多类型上游渠道接入、会话/Turnstile 验证码支持、Proxy 代理与日志排查。
4. **经营与财务**
   - **经营分析 (`/analysis`)**：多周期经营利润闭环（今日实时 / 近7天 / 本月 / 上月 / 自定义）、收支利润趋势图、渠道累计毛利排行与 Excel 导出。
   - **财务核账 (`/ledger`)**：历史日结自动/人工确认与原始快照对比、外购成本抽屉管理、套餐订阅账（含订单与 Sub2API 活跃订阅）、活跃渠道充值与资金流核对。
5. **全局设置 (`/settings`)**：后台频率与并发、数据库/对象备份、通知订阅路由（Telegram / 飞书 / 钉钉 / 企业微信 / Webhook / Email）与登录安全配置。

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
- **HTTP 安全基线**：全局注入 `X-Content-Type-Options: nosniff`、`X-Frame-Options: SAMEORIGIN`、`Referrer-Policy` 及 `10MB` 请求体保护上限。
- **能力降级感知**：通过 `GET /api/system/capabilities` 动态识别数据库模式、Sub2API 连接状态与写权限开关，绝不在公开页面暴露服务端机密凭据或环境覆盖密钥。
- 安全漏洞上报流程详见 [SECURITY.md](SECURITY.md)。

---

## 本地开发与验证

### 环境要求

- Go `1.24+`（或兼容 Go toolchain）
- Node.js `22+` & `pnpm 9+`
- Python `3.10+`（运行本地一站式校验与开源发行导出脚本）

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

# 4. 仅运行开源脱敏与密钥泄露静态扫描
python scripts/release.py audit
```

### 导出干净开源发布包（Maintainer 工具）

如果你在私人仓库开发迭代，希望向 GitHub 公开仓库同步一个不带私人提交历史的纯净 MIT 代码快照：

```bash
python scripts/release.py export-oss --out ../ohlao-ops-oss
```

---

## 文档与贡献

- 架构与模块唯一 owner 约定：[`DESIGN.md`](DESIGN.md)
- 贡献指南与 PR 规范：[`CONTRIBUTING.md`](CONTRIBUTING.md)
- 开源协议：[`LICENSE`](LICENSE) (MIT)
