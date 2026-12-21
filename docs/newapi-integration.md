# NewAPI 搭配与接入指南

OPS 原生兼容 **NewAPI v0.x**、**NewAPI v1.0+**（以及 One-API / One-Hub / Done-Hub / Veloera 兼容系），支持 **三种互补角色**，可独立使用，也可与 Sub2API 组成双主站。

---

## 同账号分站与登录限流

两个主站可在各自的渠道中使用同一上游账号。使用管理凭据时，先在原渠道填入本站管理的数字 Key ID，再切换主站，给另一个渠道分配不同的 ID。只用网关密钥时分别填写独立 Key。分配范围影响密钥列表、同步和管理操作。账号钱包、账号限额和账号级账单由上游共享，核算各站营收请看各自的经营分析。

销售主站用管理员账密接入时，同一 OPS 进程会按实例、地址和凭据合并并发登录与续期。收到 HTTP 429 后按 `Retry-After` 暂停认证请求，缺少等待时间时默认暂停 60 秒。独立测试脚本也应复用会话。首页总扣费含管理员自用，经营分析分开显示客户营收和管理员自用。

## 一、三种接入角色速览

| 角色 | 适用场景 | 接入入口 | 支持能力 |
| --- | --- | --- | --- |
| **1. 上游渠道** | 你向别人的 NewAPI 站点采购额度，或把另一个自建站当上游供货 | `/channels` → 新增渠道（或顶栏「一键接入」） | 余额与今日/历史消费、充值账本（`/ledger/recharges`）、分组倍率同步、模型广场比价（`/channels/models`）、全网密钥池与 USD 额度管理、卡密兑换与在线充值 |
| **2. 销售主站（独立实例）** | 运维你自己部署的 NewAPI 站点（支持无 Sub2API 单站开箱，或多台隔离互不串库） | 顶栏「添加站点」→ 类型选 `NewAPI` | 自动识别默认主站视角、独立首页、`/runtime` 实时监控、`/runtime/alerts` 异常与停用渠道恢复、`/status` 24 时段状态 + 官方双轨对照、`/analysis` & `/analysis/channels` & `/ledger` 经营毛利与自然日日结（支持关联 OPS 上游折扣率与 CSV 导出）、销售组模型覆盖、货源扫描、备用渠道接入与放量审批，渠道**启用/停用、测速、刷新余额** |
| **3. 纳管号池** | 把 NewAPI / One-API / Veloera 当作上游号池挂到主站网关后面 | `/pools` → 新增号池 → 类型选 `NewAPI` | 自动拉取全部渠道的健康/可用/自动禁用状态、总余额与平均响应延迟，并支持按 `billing_urls` 与主站客户扣费核账 |

---

## 二、NewAPI v0.x 与 v1.0+ 鉴权差异说明

NewAPI `v1.0` 对认证与权限体系做了重大升级，OPS 已做双版本自动兼容：

| 认证方式 | NewAPI v0.x | NewAPI v1.0+ | OPS 推荐用法 |
| --- | --- | --- | --- |
| **访问令牌（推荐）** | 个人设置生成的 32 位 `access_token` + 数字 `User ID` | 个人访问令牌（PAT，带细粒度 Scope）+ 数字 `User ID` | 免登录、不受 Turnstile 验证码影响、长期稳定 |
| **账号密码登录** | `/api/user/login` 返回 `session` Cookie + `data.id` | `/api/user/login` 返回短效 JWT `access_token` + `new_api_refresh` 续期 Cookie | OPS 已自动适配 v1.0 JWT 登录与 `/api/user/auth/refresh` 无感续期 |
| **仅 API Key（Key-Only）** | `sk-...` 网关密钥 | `sk-...` 网关密钥 | 仅用于**上游渠道**轻量监控（余额、用量、公开模型广场与分组倍率），无需登录且无法管理密钥/充值 |

> **NewAPI v1.0 访问令牌推荐权限（Scope）**：
> - 作为**上游渠道**：`profile:read`、`usage:read`、`wallet:read`、`api_key:read`（如需建删改与揭秘密钥，再勾选 `api_key:write`、`api_key:reveal`）。
> - 作为**独立实例 / 号池**：除上述权限外，勾选 `channel:read`、`user:read`、`log:read`；如需在 OPS 内执行渠道启停、测速与刷新余额，再勾选 `channel:operate` / `channel:write`。

---

## 三、分场景配置步骤

### 场景 A：把 NewAPI 接入为「上游渠道」（`/channels`）

1. 打开 **渠道管理 → 渠道列表（`/channels`）**，点击 **「新增渠道」**，类型选择 **NewAPI**。
2. 填写站点地址（如 `https://upstream.example.com`）与认证凭据（三选一）：
   - **Token 模式（推荐）**：填写 `User ID`（数字，如 `1`）与 `Access Token`。
   - **密码模式**：填写用户名与密码；若站点启用了 Cloudflare Turnstile，可在 `/settings` 配置打码服务自动过验。
   - **Key-Only 模式**：仅填写 `sk-...` 密钥，适合无法提供登录凭据的渠道。
3. 设置 **1 刀人民币汇率 / 充值折扣率**（用于模型广场折后实价与经营分析真实成本折算）。
4. 保存后即可同步：
   - **余额与今日/昨日消费**：自动走 `/api/log/self/stat`（防清零与防上游日志截断保护）。
   - **充值账本**：自动同步 `/api/log/self?type=1` 充值记录并纳入 `/ledger/recharges`。
   - **模型广场比价**：自动抓取 `/api/pricing`（完整兼容 v1.0 负数内置 `vendor_id`、`cache_ratio` 与 `auto` 分组说明）。
   - **密钥管理与全网密钥池**：OPS 自动按站点 `quota_per_unit` 将 NewAPI 原始额度统一换算为 **USD** 展示与编辑，自动处理 v1.0 掩码密钥（`JZK4**********vNFu`）与无 `sk-` 裸密钥，精准关联 Sub2API 账号；停启用走 `?status_only=true` 安全接口，局部编辑先读后写不丢字段。

### 场景 B：把自建 NewAPI 接入为「独立实例」（单站或双主站）

每个 NewAPI 实例均支持**单站独立加密凭据**，且 **Admin API 与 PostgreSQL 只读双通道可同时保存、互不覆盖**，可同时纳管多台 NewAPI 站点而互不串库：

#### 接入模式能力对照表

| 能力 | 仅 Admin API | 仅 PostgreSQL 只读 | Admin API + PG 只读（推荐） |
| --- | :---: | :---: | :---: |
| 首页 / 运行监控 / 24 时段状态 | ✓ | ✓（无采样） | ✓（PG 无采样优先） |
| 经营分析 / 自然日日结 / 组默认倍率（`GroupRatio`） | ✓ | ✓（完整日志） | ✓（PG 优先） |
| 准入规则保存（本地 OPS 配置）& 货源扫描 | ✓ | ✓（含 PG 24h 遥测） | ✓ |
| 存量 Key 全自动精确匹配（NewAPI v1.0 无 2FA 拦截） | 需手动认领 | ✓ | ✓ |
| 渠道启停 / 测速 / 刷余额 / 推送新建渠道 / 授权入池与放量 | ✓ | 关闭并提示补充 API | ✓ |

#### 配置步骤

1. 点击页面顶栏 **「添加实例」**（或编辑已有 NewAPI 站点，也可在首次上手向导 / 系统设置中直达）：
   - **纳管用途**：选择 **独立主站 / 实例**。单 NewAPI 部署时该实例直接承担销售主站。
   - **站点类型**：选择 **NewAPI**（One-API / Veloera 同理）。
   - **检测地址**：填写站点 URL，点击 **「按类型补全」** 自动补全 `/api/status`。
2. 在 **「NewAPI 双通道数据源接入」** 区域按需配置（弹窗底部实时点亮当前解锁能力）：
   - **通道 1 · Admin API（读写与运维控制）**：支持 **Admin API 令牌（推荐）**（数字 `User ID` + 访问令牌）或 **管理员账密**（v1.0 自动 JWT 登录并静默刷新，v0.x 自动维护 Session Cookie）；若管理端与探测地址不同，可单独填写管理端地址。
   - **通道 2 · PostgreSQL 只读 DSN（可选增强）**：填写该实例专属只读 DSN（`postgres://ops_readonly:pass@host:5432/newapi?sslmode=disable`）；补填或清除 DSN 不会覆盖已有 Admin API 凭据。弹窗内支持一键复制最小只读授权 SQL：
     ```sql
     CREATE ROLE ops_readonly WITH LOGIN PASSWORD 'CHANGE_ME_STRONG_PASSWORD';
     GRANT USAGE ON SCHEMA public TO ops_readonly;
     GRANT SELECT ON TABLE channels, options, logs, users, tokens TO ops_readonly;
     ALTER ROLE ops_readonly SET default_transaction_read_only = on;
     ```
   - *(向后兼容)* 若未在界面配置单站凭据但进程环境变量配置了 `NEWAPI_DATABASE_DSN`，将自动沿用该环境变量。
3. 点击 **「测试连接」**（新建保存前即可测），OPS 会并行校验 Admin API 连通性与 PostgreSQL 5 张核心表只读权限，逐项展示诊断结果后保存。
4. 保存后即可直接进入单 NewAPI 全功能工作台（无 Sub2API 时顶栏会自动识别并切入你的主 NewAPI 实例，系统设置会自动收起 Sub2API 专属配置项）：
   - **首页（`/`）**：查看客户数、渠道启用数、有效令牌、今日请求/扣费/错误、慢渠道摘要，以及快捷渠道启停与测速。
   - **运行总览（`/runtime`）与异常告警（`/runtime/alerts`）**：查看今日成功率环形图、近期调用抽样、渠道卡片（支持单渠道 **测速 / 刷新余额 / 启用停用**）及异常日志（`type=5`）与停用渠道一键恢复。
   - **状态监控（`/status`）**：展示每个 NewAPI 渠道的 **24 时段健康柱 / 响应延迟 / 吐字速率（TPS）**，并联动 **OpenAI / Anthropic / Google 官方状态页** 双轨对照。
   - **经营分析与历史日结（`/analysis`、`/analysis/channels`、`/ledger`）**：自动剥离管理员角色自用消耗，统计客户营收、站内充值现金流与手动外购成本；按同名/同域名自动关联 OPS 上游渠道折扣率折算真实上游成本与渠道毛利，并支持自然日日结明细与一键导出 CSV。
   - **密钥池、充值台账与号池（`/channels/key-hub`、`/channels/keys`、`/ledger/recharges`、`/pools`）**：无需 Sub2API 即可直接盘点全网/单渠道上游密钥、核对渠道充值台账与采集 NewAPI/CPA/Codex2API 号池。

> **只读安全闸门**：在 OPS 环境变量设置 `SUB2API_SCHEDULER_WRITE_DISABLED=true` 时，NewAPI 独立实例的渠道启停、测速与刷新余额写操作也会同步进入只读保护模式（返回 `403`）。

### 场景 C：使用「一键接入」（快速导入 NewAPI 全部上游）

在首页或渠道页点击 **「一键接入」**：
- 若输入 **NewAPI 管理员账密** 或 **数字 User ID + 管理员 Access Token**：
  1. 自动分页拉取该 NewAPI 站内全部渠道，创建对应上游监控记录；
  2. 自动登记该站点为 NewAPI 独立实例并加密保存 Admin API 凭据（切换实例立即可用）；
  3. 若上游为 NewAPI v1.0 默认脱敏渠道列表，会自动尝试逐条揭秘，无法揭秘的渠道将清晰提示跳过原因而非静默丢失。

### 场景 D：把 NewAPI 纳入「号池管理」（`/pools`）

1. 进入 **监控与调度 → 号池管理（`/pools`）**，点击 **「新增号池」**。
2. 站点类型选择 **NewAPI / One-API / Veloera**，填写 Admin API 凭据并打开 **「启用号池渠道采集」**。
3. 在「主站核账关联」中选择主站。Sub2API 填销售账号 ID，NewAPI 填销售渠道 ID。若两站共用号池，添加两行关联。即便编号相同，也按主站分别核账。
4. 可选填 OPS 渠道 ID 和上游 Key ID。留空全部关联时按「核账匹配 URL」的主机、端口唯一匹配。添加关联后，该池只使用指定的主站与编号。一个主站的同一个对象只能归属一个号池。

---

## 四、单主站和双主站

| 销售主站 | 可接入的上游号池 | 号池客户扣费依据 |
| --- | --- | --- |
| 单 NewAPI | NewAPI、Sub2API、其他 | NewAPI 渠道的区间客户消费，剔除管理员自用 |
| 单 Sub2API | NewAPI、Sub2API、其他 | Sub2API 账号用量，剔除内部用户、订阅与忽略账号 |
| NewAPI + Sub2API | 以上任一类，可共享 | 按当前主站独立核账，断线时保留选择 |

- 在「号池管理」维护共享上游。实例和号池即使同域也分别保存。协议决定能采集的字段，自定义号池可使用主站扣费记录，账号明细取决于采集接口。新建或编辑时请区分主站凭据与号池凭据。
- 双站在顶栏直接选择目标主站。工作台、上游渠道、密钥和货源随选择切换，切站不改变渠道归属。默认关闭跨站页面。双站可在「系统设置 → 基础 → 应用信息」开启「显示综合总览」，从侧栏进入只读汇总。关闭后旧链接回到当前站工作台。
- NewAPI 日志抽样、用户角色不完整或主站不可用时，总览不合计该站收入。区间扣费不用于计算累计回本。在「智能调控」选择当前主站的销售组。Sub2API 使用账号和分组，NewAPI 使用渠道和分组。
- 接口集成时 `GET /api/owned-sites/{pool_id}/account-ledger` 在双实例中需传 `instance_id`，取值为 `main`（Sub2API）或 `site:<id>`（NewAPI）。单主站允许省略。写操作用 `X-OPS-Instance` 标识当前目标。双实例只读汇总为 `GET /api/instances/overview`。

- **优先内网/私网直连**：自建 NewAPI 实例的 Admin API 或 PostgreSQL 端口建议仅监听回环或内网（如 Docker 内网 / Tailscale），切勿对公网裸露数据库端口。
- **凭据最小化与加密落盘**：所有渠道与独立实例凭据均使用 `APP_SECRET` 派生的 AES-GCM 密文存储于 OPS 数据库，接口响应绝不回显明文。
- **优先 Admin API 模式**：相比暴露数据库直连，Admin API 模式同时兼容 SQLite / MySQL / PostgreSQL 后端的 NewAPI，并直接提供渠道启停、测速与余额刷新闭环。

## 五、NewAPI 主站货源接入

1. 在「智能调控」打开销售组的「准入与货源」。OPS 会自动读取 NewAPI `options.GroupRatio` 作为组默认倍率参考并预填到保底倍率输入框（如存在客户私密折扣，请核对调低后再点击保存）。按已启用渠道统计模型和独立来源，空组可手填目标模型。保存准入规则仅写 OPS 本地数据库，PG 只读模式下亦可正常保存与扫描货源。
2. 同步上游密钥池后执行全量扫描，后续可做增量更新。扫描不发付费探测（PG 模式下直接从 `logs` 聚合近 24h 遥测）。选择供应商并输入成本上限。创建 NewAPI 上游 Key 时另填美元额度。无法核实的 Key、来源或计费方式保留人工处理。
3. 远端网关写入（授权入池、审批放量、推送新建渠道）需要 Admin API 凭据；若当前仅为 PG 只读模式，界面会给出明确提示与「补充 Admin API」直达入口。OPS 对 OpenAI 兼容接口创建停用的单组渠道，或核对已有停用渠道的地址、模型和 Key 后复用。创建结果不明时查回，禁止盲目重建。复用及放量要求能核验渠道 Key，主站要求二次验证时，请核对弹窗中的主站地址和渠道编号，输入该站验证器的 6 位动态码。动态码只用于本次核验。管理地址需使用 HTTPS 或本机回环地址。
4. 复核受 NewAPI 主站授权约束。主站必须允许当前管理员为 `channel.key.read` 完成动态码验证，或允许直接核验。仅提供 Passkey、缺少权限或验证失败时，OPS 保持渠道停用。动态码用于操作确认，不代替管理员登录。
5. 入池不会放量。点击「审批放量」并确认渠道编号后才会复核实时成本、Key、模型和分组，随后启用。撤回备用标记不删除共享 Key 和渠道。已放量的渠道可以在运行总览停用。
