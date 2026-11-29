# Sub2API 主站联动指南

默认情况下，OHLao Ops 以 **「纯上游监控模式」** 运行。如果你自身运营 **Sub2API** 网关并希望使用 **倍率倒挂自动守护、动态优先级调度、今日经营分析、历史日结核账**，可按以下两种方式接入。

## 一、配置连接

### 1. 同机共享 Docker 网络（推荐）

如果你的 Sub2API 与 PostgreSQL 已经在同一台服务器上通过 Docker Compose 运行，直接使用仓库内置模板：

```sh
cp .env.example .env
# 配置 SUB2API_DATABASE_DSN 与主站 PG 网络名称
docker compose -f deploy/docker-compose.sub2api-shared.yml up -d --build
```

### 2. 跨机接入或通过 Admin HTTP API 写回

为确保主站缓存（Redis）、审计日志与账号状态同步一致性，**生产环境推荐同时配置 `api` 写模式**：

```env
SUB2API_DATABASE_DSN=postgresql://sub2api_reader:password@your-pg-host:5432/sub2api?sslmode=disable
SUB2API_WRITE_MODE=api
SUB2API_ADMIN_URL=https://your-sub2api-domain.example
SUB2API_ADMIN_API_KEY=your-admin-api-key
```

> 若只希望做只读观测、暂不允许 OPS 自动暂停/调整主站账号，请设置：`SUB2API_SCHEDULER_WRITE_DISABLED=true`。

## 二、解锁的四大核心能力

| 模块 | 能力说明 |
| --- | --- |
| **倍率守护** (`/rates`) | 每分钟比对主站分组倍率与上游真实 Key 倍率，发现倒挂立即自动暂停或告警，并按 5 类归因定位未覆盖原因 |
| **动态调度** (`/scheduler`) | 基于动态短窗延迟、错误率、渠道低余额与队列深度自动升降优先级或临停，支持演练观测 (`observe`) / 自动调权 (`priority`) / 全自动 (`full`) 三档、分组灰度、`half_open` 主动探活与一键回滚人工基线 |
| **经营分析** (`/analysis`) | 实时汇总客户扣费收入、渠道采购成本、外部摊销与毛利率 |
| **财务核账** (`/ledger`) | 自动逐页采集、核对日账、防重补采队列，并支持确认历史日账、套餐账与充值记录对账 |

## 三、能力自检与存储边界

- 登录后可访问 `GET /api/system/capabilities` 查看当前运行的数据库驱动、`sub2api_connected` 状态、`sub2api_writer_mode`（`api` 或 `db`）以及全部后台任务心跳。
- 倍率守护的暂停/豁免状态表（`ohlao_rate_guard_group_pauses`、`ohlao_rate_guard_emergency_groups`、`ohlao_rate_guard_account_exemptions`）为保证与主站 `accounts`、`account_groups`、`scheduler_outbox` 的单事务 `FOR UPDATE` 行锁一致性而驻留在 Sub2API 数据库中。
