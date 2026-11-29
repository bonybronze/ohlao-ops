# 快速开始（3 分钟跑起来）

OHLao Ops 支持两种开箱方式，**都不要求你提前配置主站 Sub2API 数据库**：

## 方式一：Docker Compose + PostgreSQL（推荐 · 生产就绪）

```sh
git clone https://github.com/margetrp-hub/ohlao-ops.git
cd ohlao-ops
cp .env.example .env
# 编辑 .env，至少修改 APP_SECRET、ADMIN_PASSWORD、OPS_DATABASE_PASSWORD
docker compose up -d --build
```

启动完成后访问 `http://你的服务器IP:8418`，使用 `.env` 中设置的管理员账号密码登录。

## 方式二：SQLite 轻量单容器（适合 1C1G 小鸡 30 秒试用）

只想监控上游站点余额、倍率变化与接收 Telegram/飞书/企微告警，可以先用单容器版：

```sh
cp .env.example .env
# 修改 APP_SECRET 与 ADMIN_PASSWORD 即可，无需数据库密码
docker compose -f docker-compose.sqlite.yml up -d --build
```

> 说明：SQLite 轻量版仅支持单机单进程基础监控，不适合高频并发写入；日后升级到 PostgreSQL 推荐使用生产编排并按离线迁移步骤转换数据。

## 首次登录后 3 步配置

1. **添加首个上游渠道**：在首页向导点击「立即添加」，支持 **NewAPI / OneAPI** 与 **Sub2API** 上游站点，支持账号密码自动登录或直接填写 Cookie/Token。
2. **配置告警通知**：前往「系统设置 → 通知渠道」，配置 Telegram Bot、飞书、企业微信、钉钉或 Webhook，支持余额过低预警、耗尽速度预警与渠道倍率波动推送。
3. **（可选）接入主站联动**：如果你是 Sub2API 站长，前往 [Sub2API 主站联动指南](sub2api-integration.md) 配置连接，即刻解锁倍率守护、动态调度与财务核账。
