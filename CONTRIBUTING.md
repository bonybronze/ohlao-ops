# 贡献指南（Contributing）

欢迎向 **OHLao Ops** 提交 Issue 和 Pull Request！本工具致力于服务 AI API 中转站长群体，让上游监控、倍率守护与财务核账更加清晰稳定。

## 开发环境准备

- **Go**：1.23+（模块定义见 `go.mod`）
- **Node.js & pnpm**：Node 20+、`pnpm@10.4.0`
- **Python 3.10+**：用于运行单入口验证脚本 `scripts/release.py`

## 本地开发流程

```sh
# 1. 启动前端开发服务器（默认端口 3010，代理 /api 至 8418）
cd frontend
pnpm install --frozen-lockfile
pnpm dev

# 2. 启动后端（可使用 SQLite 轻量模式免去本机起 PG）
DATABASE_DRIVER=sqlite DATABASE_PATH=./data/dev-ops.db \
APP_SECRET=dev-secret-only-change-me \
ADMIN_USERNAME=admin ADMIN_PASSWORD=admin \
go run ./cmd/server
```

## 提交前必须通过的本地校验

```sh
python scripts/release.py verify --allow-dirty
```

该命令会自动执行：
1. `audit`：脱敏与合规扫描（禁止私钥、真实域名/内网 IP、本机绝对路径入库）；
2. `go vet ./...` 与全量 `go test ./backend/... ./cmd/...`；
3. 前端 `pnpm test`（Vitest）、`pnpm typecheck` 与 `pnpm build`。

## 代码与设计规范

- 新增或修改架构、公共机制、业务例外时，请同步更新 [DESIGN.md](DESIGN.md)。
- UI 组件与设计令牌消费遵循 `@ai-design-system/react@0.7.0` 与 `globals.css` 统一圆角/色彩变量，禁止硬编码与主题割裂的局部圆角或私密示例 URL。
- 涉及上游扣费、充值、分组与日结核账的写入逻辑，保持幂等性、事务边界与不自动重试原则。
