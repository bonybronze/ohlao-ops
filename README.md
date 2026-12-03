# OHLao Ops

[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
![Author: ohlao](https://img.shields.io/badge/Author-ohlao-111827.svg)
[![Release: v1.2.3](https://img.shields.io/badge/Release-v1.2.3-059669.svg)](https://github.com/margetrp-hub/ohlao-ops/releases/tag/v1.2.3)
![QQ交流群: 260789529](https://img.shields.io/badge/QQ%E4%BA%A4%E6%B5%81%E7%BE%A4-260789529-12B7F5.svg)

面向 API 中转站长打造的开源运维、安全防护、智能调度与双轨核账工作台（MIT License）。支持 **无主站纯上游独立运行** 与 **Sub2API / NewAPI 深度联动**，并同步提供 Docker 镜像与 **零 CGO 跨平台桌面端**（支持 Windows 独立 `.exe` 与便携 `.cmd`）。

![OHLao Ops 液态玻璃 · 冰川工作台](docs/images/theme-liquid-glass.png)

---

## 核心能力

| 模块 | 路径 | 核心能力 |
| --- | --- | --- |
| **工作台** | `/` | 全局余额与今日盈亏 KPI、可折叠告警中心、7 天趋势、倍率变更与上游公告 |
| **实时监控 & 号池** | `/runtime`、`/status`、`/pools` | 流量/延迟趋势、错误指纹聚类、24 时段分组健康、多生态开源号池统一纳管 |
| **动态调度** | `/scheduler` | 三档健康调度（Observe / Priority / Full）、分组去重可用额度、一键回滚与 AI 顾问 |
| **安全防护** | `/security` | 每 2 分钟 8 维只读巡检（DDoS / 爆破 / 批量注册 / 资金与支付异动）、一键 Nginx 封禁 |
| **渠道管理** | `/channels` | 统一侧栏分组入口（渠道列表 / 上游倍率核验 / 倍率守护 / 自动调价），账密/Key 免登采集与单渠道 `1 刀 = ¥X` 汇率 |
| **上游倍率核验** | `/channels/pricing` | **小卡片抽样核验**：按各上游分组最新倍率近 50 次请求抽样核验实扣偏差、折合官价与净毛利 |
| **倍率守护** | `/rates` | 上下游倍率对比、自动暂停倒挂来源、5 类未知归因与应急兜底开关 |
| **自动调价保供** | `/rates/auto-pricing` | **缺号不断流**：可用低于阈值时按最小代价锚点跟随上游加价，主力恢复后自动回落原价 |
| **经营与核账** | `/analysis`、`/ledger` | 消耗利润 vs 三口径净现金流、历史日结确认、套餐账与充值对账队列 |

---

## 界面预览（脱敏实机截图）

### 1. 上游倍率核验小卡片（`/channels/pricing`）
挂在左侧「渠道管理」二级菜单下，剔除上游改价前旧数据，按每个上游分组最新倍率抽取近 50 次请求配对核验，置顶异常/波动上游并展示各分组倍率胶囊与逐笔实测趋势：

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
| ![经营分析](docs/images/analysis.png) | ![系统设置](docs/images/settings.png) | 支持 Windows 无边框原生桌面窗口、单实例置顶与多平台打包 |

---

## 快速开始

### 方式一：桌面版（免 Docker，双击即用）

前往 [GitHub Releases v1.2.3](https://github.com/margetrp-hub/ohlao-ops/releases/tag/v1.2.3) 下载：
- **Windows 单文件直装**：`ohlao-ops-desktop-v1.2.3-windows-amd64.exe`（双击直接打开原生无边框控制台，自动启用本地 SQLite）；
- **Windows 便携启动**：同时下载 `ohlao-ops-desktop-portable.cmd` 放在 `.exe` 同目录，或直接下载 `.zip` 压缩包解压运行 `.cmd`（数据保存在同级 `data/` 目录）；
- **macOS / Linux**：下载对应 `tar.gz` 解压运行。

### 方式二：Docker 服务端部署（默认端口 `8418`）

| 场景 | 命令 | 适用说明 |
| --- | --- | --- |
| **SQLite 极速试用** | `docker compose -f docker-compose.sqlite.yml up -d` | 纯上游监控，无需外部 PostgreSQL |
| **PostgreSQL 独立部署** | `docker compose up -d` | 自带 PostgreSQL 18，适合长期运行或跨机连 Sub2API |
| **Sub2API 同机共享网络** | `docker compose -f deploy/docker-compose.sub2api-shared.yml up -d` | 内网零公网暴露直连同机 Sub2API（推荐） |

> 部署前请先 `cp .env.example .env` 并修改 `APP_SECRET`、`ADMIN_PASSWORD` 与 `OPS_DATABASE_PASSWORD`。
> 预构建多架构镜像：`docker pull ghcr.io/margetrp-hub/ohlao-ops:v1.2.3`
> 子路径挂载（`/ops/`）仅需在 `.env` 设置 `OPS_BASE_PATH=/ops` 并参照 [反向代理模板](docs/reverse-proxy.md) 配置即可。

---

## 本地开发与校验

```bash
# 全量门禁：脱敏静态审计 + Go 静态检查/测试 + 前端 Vitest/Typecheck/Build
python scripts/release.py verify

# 构建桌面端产物（含独立 .exe、便携 .cmd 及全平台压缩包）
python scripts/build-desktop.py --all --version v1.2.3
```

---

## 文档与版本记录

- 详细文档：[快速开始](docs/quickstart.md) · [Sub2API 联动教程](docs/sub2api-integration.md) · [反向代理与子路径](docs/reverse-proxy.md) · [系统架构](docs/architecture.md) · [部署说明](deploy/README.md) · [模块约定](DESIGN.md) · [安全报告](SECURITY.md)

<details>
<summary>历史版本更新记录（v1.1.0 ~ v1.2.3）</summary>

- **v1.2.3**：上游倍率核验升级为「仅按各分组最新倍率抽样近 50 次请求」独立核验与精简 6 列弹窗表，避免跨天改价污染；清理正文顶部重复分段栏，只保留左侧「渠道管理」二级导航。
- **v1.2.2**：将渠道相关功能收口至「渠道管理」子菜单；移除倍率小卡片公告；隔离 `force=1` 同步预算并禁止缓存降级超时快照。
- **v1.2.1**：`/channels/pricing`（原 `/rates/pricing`）重构为非实时闭合日账「上游倍率核验」小卡片视图；全站文案与仓库文档/图片收敛；桌面端直接发布 `.exe` 与 `.cmd`。
- **v1.2.0**：新增 `/rates/auto-pricing` 自动调价保供引擎，缺号时按最低成本锚点跟随上游加价并与倍率守护同轮闭环。
- **v1.1.9**：精简安全告警详情卡展示；Windows 桌面端单实例聚焦与 Per-Monitor DPI V2；并发取消防护、全链路汇率联动与内网号池拦截。
- **v1.1.8**：Win32 无边框原生桌面壳、专属 `.ico` 图标、顶栏右上角动作收敛、全项目细胶囊滑条、`1 刀 = ¥1` 真实价格换算与开箱一键登录同步。
- **v1.1.1 ~ v1.1.4**：安全威胁中心 8 维巡检与性能优化、登录防爆破与可信代理限制、内部屏蔽账号、液态玻璃/曜石黑金六套设计语言。

</details>

- 交流与反馈 QQ 群：**260789529** · [GitHub Issues](https://github.com/margetrp-hub/ohlao-ops/issues) · 作者：**ohlao** · 协议：[MIT](LICENSE)
