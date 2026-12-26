package security

// BuildGlossary 返回专为 Sub2API 站长编写的白话故障排查与安全术语百科（覆盖 HTTP 4xx/5xx、CDN 网关、AI 接口计费、调度及反代防御）。
func BuildGlossary() []GlossaryEntry {
	return []GlossaryEntry{
		// ===== 分类 1：HTTP 4xx 客户端与权限（11 条） =====
		{
			Term:        "400 Bad Request",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "请求参数、JSON 格式或协议不兼容",
			Explanation: "请求格式不符合接口要求，最常见原因：客户端传了损坏的 JSON、混用了 OpenAI（/v1/chat/completions）和 Claude（/v1/messages）或 Gemini 的请求路径、参数类型不对，或上传图片 base64 编码不完整。",
			ActionTip:   "核对客户端选择的「接口协议/格式」是否与模型分组一致；让用户把客户端升级到最新版后重试。",
		},
		{
			Term:        "401 Unauthorized",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "身份未认证、API Key 无效或令牌过期",
			Explanation: "服务端没有认出调用者身份：客户端漏带 Authorization: Bearer 请求头、sk- Key 拼写错或前后多复制了空格、Key 已被停用/过期，或管理后台登录令牌失效。",
			ActionTip:   "排查客户端填入的 API Key 是否完整有效；若发现单个 IP 每秒高频刷 401，大概率是脚本爆破。",
		},
		{
			Term:        "402 Payment Required",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "账户余额不足或订阅套餐额度已耗尽",
			Explanation: "明确要求付款或充值：可能是提问客户自身在本站的额度用完了，也可能是上游渠道/官方账号本身欠费、赠金过期触发了上游 402。",
			ActionTip:   "先查触发 402 的是「用户余额不足」还是上游渠道返回：上游 402 需立即给渠道充值或下线切换备用。",
		},
		{
			Term:        "403 Forbidden",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "身份已识别但权限不足、被 WAF 或地区封锁拦截",
			Explanation: "跟 401 不同，403 代表「服务器认识你是谁，但明确拒绝放行」：常见原因包括 ① Key 绑定的分组或白名单不允许访问该模型；② 出口/上游 IP 落在非支持地区（如香港直连 OpenAI/Claude）被官方直接 403；③ 触发了 Cloudflare 人机盾/WAF 规则或上游账号被风控封禁。",
			ActionTip:   "区分站内拦截与上游拒连：站内检查 Key 分组与 IP 白名单；上游 403 优先换合规地区代理出口或测试渠道可用性。",
		},
		{
			Term:        "404 Not Found",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "接口路径拼写错误或目标模型不存在",
			Explanation: "最常见原因是客户端 Base URL 末尾重复填了 /v1（最终拼成 /v1/v1/chat/completions），或填错模型名称（如把站点实际支持的模型ID写多写少字符），也可能是分组已被删除。",
			ActionTip:   "检查客户端 Base URL 是否按要求只填到域名或 /v1；并在模型广场对照准确模型 ID 名称。",
		},
		{
			Term:        "405 Method Not Allowed",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "HTTP 请求方法不被当前接口允许",
			Explanation: "路径存在但用错了请求动作（如接口只接收 POST 却发了 GET）。高频诱因：① 直接在浏览器地址栏打开 API 接口默认发送 GET 必报 405；② 客户端只填了站首页地址漏配路径；③ 反代或 CDN 将 http 301/302 重定向到 https 时把原本的 POST 请求意外降级成了 GET。",
			ActionTip:   "客户端务必填完整 https:// 地址避免 http 重定向丢掉 POST 方法；不要直接拿浏览器打开推理接口测试。",
		},
		{
			Term:        "408 Request Timeout",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "客户端发送完整请求包超时中断",
			Explanation: "请求到达网关后，客户端迟迟未能把完整请求体传完导致超时关闭。常见于弱网上传大图片/长上下文，或本地代理软件卡死断开。",
			ActionTip:   "提示用户检查本地网络代理，图片或长文本适当压缩后再发送；同步确认服务端反代 client_body_timeout 设置合理。",
		},
		{
			Term:        "413 Payload Too Large",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "单次请求体积过大超出网关上限",
			Explanation: "单次带了过多高清原图、超大 PDF 或几十万字上下文，请求体体积突破 Nginx 的 client_max_body_size 或后端单包 10MB 限制被网关直接拒绝。",
			ActionTip:   "精简历史对话或压缩上传图片；若业务需要传超大文件，可在 Nginx 适度调大 client_max_body_size。",
		},
		{
			Term:        "422 Unprocessable Entity",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "JSON 语法合法但字段校验未通过",
			Explanation: "FastAPI / Pydantic 或上游严格校验器返回：比如 temperature 超过范围、max_tokens 为负数、assistant/user 对话角色未交替，或工具调用 tool_call_id 缺少对应的 tool 响应消息。",
			ActionTip:   "多为第三方客户端插件或 Agent 截断历史记录导致，清理异常上下文开启新会话通常即可恢复。",
		},
		{
			Term:        "429 Too Many Requests",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "请求频率、并发或 TPM/RPM 触发限流",
			Explanation: "单位时间内发得太快或并发过高：可能是客户触发了你设置的 RPM/并发上限，也可能是上游渠道或官方账号本身吃满了速率上限（TPM/RPM）被暂时退避。",
			ActionTip:   "分清限流来源：上游 429 可在「动态调度」启用平滑降权并补充更多同组渠道分流；用户级 429 适当放宽限流阈值。",
		},
		{
			Term:        "499 Client Closed Request",
			Category:    "HTTP 4xx 客户端与权限",
			PlainTitle:  "客户端等不及响应主动断开连接",
			Explanation: "Nginx 特有日志状态码：说明上游或后端还在努力生成推理结果，但用户点击了「停止生成」、关掉了网页，或调用方设置了较短的请求超时先自己断了，并非你服务器宕机。",
			ActionTip:   "少量 499 属正常用户取消行为；若伴随耗时暴增大量出现，说明上游首字太慢导致客户等不及超时退出。",
		},

		// ===== 分类 2：HTTP 5xx 服务端与网关（8 条） =====
		{
			Term:        "500 Internal Server Error",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "服务端或上游内部发生未预期异常",
			Explanation: "既可能是上游算力节点内部报错、吐出残缺非标准 JSON、空响应体导致网关解析崩溃，也可能是极端边界下内部服务异常。",
			ActionTip:   "看报错里的 error_source 与 upstream_error_message：标注上游返回则重点排查该上游渠道或模型稳定性。",
		},
		{
			Term:        "502 Bad Gateway",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "反代无法连通后端服务或上游返回无效包",
			Explanation: "代理层拿不到后端或上游的正常响应：本地常见于 Sub2API 刚重启未就绪、端口不对或防火墙阻断；上游常见于对方站点宕机、TLS 握手断开或连接重置（connection reset）。",
			ActionTip:   "先看监控台「DB/进程」与容器状态确认主站存活；主站正常时的 502 基本都是上游网络或对端服务波动。",
		},
		{
			Term:        "503 Service Unavailable",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "暂无可用后端账号或服务暂不可用",
			Explanation: "中转站最常见的运维报警之一：目标分组下当前没有任何处于可调度状态的健康账号——全部账号要么被停用、欠费、处于 429/529 冷却期，要么被倍率守护临停或并发占满。",
			ActionTip:   "立刻查看「状态监控」或「异常与热态」，检查该分组下账号是否在冷却、欠费，并可在「自动调价」配后备渠道保供。",
		},
		{
			Term:        "504 Gateway Timeout",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "反代等待上游响应超过超时限制",
			Explanation: "Nginx 等反代已经把请求成功交给后端或上游，但对方一直没在 proxy_read_timeout 时间内回传首字节或下一个数据包，网关被迫掐断并返回 504。",
			ActionTip:   "推理类长思考模型首字耗时较长，建议 Nginx 反代将 proxy_read_timeout 设为 300s~600s；并排查是否被 CC 打满等锁。",
		},
		{
			Term:        "520 / 521 / 522 / 524 (Cloudflare)",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "Cloudflare CDN 回源异常或 100 秒超时",
			Explanation: "使用 Cloudflare（小黄云代理）时的专属报错：520 源站返回畸形包；521 源站拒绝连接（端口未放行或进程挂了）；522 源站 TCP 握手超时；524 最常见——源站超过 CF 免费版 100 秒硬上限仍未返回首字。",
			ActionTip:   "API 域名建议关闭 CF 小黄云走直连（DNS Only）或专线优化；开启 CF 时确保推理接口全部走 SSE 流式响应。",
		},
		{
			Term:        "529 Overloaded",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "上游官方服务器算力过载拥堵",
			Explanation: "Anthropic Claude 等官方系统高峰期专属状态码，表示官方机房当下算力爆满暂时拒接新推理。这不是你服务器被黑，也不是密码或 Key 配错。",
			ActionTip:   "开启备用渠道并配合动态调度避让故障节点；短暂退避几秒重试通常即可自动恢复。",
		},
		{
			Term:        "SSE Stream Interrupted / EOF",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "流式打字机输出中途意外断流",
			Explanation: "字吐到一半突然停止或报 unexpected EOF：原因包括 Nginx 未关 proxy_buffering off 导致流式攒包超时、上游生成长代码超过单请求生存时长被强制掐断，或用户端代理断开。",
			ActionTip:   "确认反代配置包含 proxy_buffering off 和 chunked_transfer_encoding on，并将长链路读取超时调至 300s 以上。",
		},
		{
			Term:        "TLS / SSL Handshake & CORS",
			Category:    "HTTP 5xx 服务端与网关",
			PlainTitle:  "HTTPS 证书握手失败或浏览器跨域拦截",
			Explanation: "桌面客户端常因代理中间人证书不信任、本机时间不准或网关 SSL 证书链不全报 TLS handshake error；网页聊天端直连 API 若未放行 OPTIONS 预检响应头，会报 CORS 跨域阻止。",
			ActionTip:   "证书需配置 fullchain 完整链；支持浏览器直连的接口需在网关正确配置 Access-Control-Allow-* 响应头并放行 OPTIONS。",
		},

		// ===== 分类 3：AI 接口与计费错误（6 条） =====
		{
			Term:        "context_length_exceeded",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "输入 Token 数超出模型最大上下文窗口",
			Explanation: "把过长的历史聊天、整库代码、超大附件或过多图片一次性塞给模型，总 Token 数（输入+预留输出）超过了模型上限，上游直接拦截拒绝。",
			ActionTip:   "提示用户开启新会话、精简附件，或切换到 200K/1M 大上下文模型及开启对话自动摘要压缩。",
		},
		{
			Term:        "insufficient_quota / balance_not_enough",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "客户余额不足或上游号池/官 Key 欠费",
			Explanation: "需看错误归属：如果是本站用户额度用光（business_limited），需要用户充值；如果是上游渠道返回的 insufficient_quota，代表你的上家或官方账号余额耗尽或信用卡扣费失败。",
			ActionTip:   "在「渠道管理」核查对应渠道余额和「今日成本」，及时充值或暂时禁用已耗尽账号以免连累分组成功率。",
		},
		{
			Term:        "content_policy_violation / safety_filter",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "提示词或生成图触发上游安全审查",
			Explanation: "请求的文本、图片或模型输出命中了上游官方的安全内容红线，导致拒答、400 或 finish_reason=content_filter 截断。",
			ActionTip:   "属上游官方策略拦截，通常不代表网关异常；提醒用户调整表述或改用策略更宽松的合规模型。",
		},
		{
			Term:        "model_not_found / no_available_channel",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "模型未挂载映射或分组无可用渠道",
			Explanation: "调用了本分组下未配置模型的名称、上游临时下架了该模型，或对应低价渠道被手动停用/被「倍率守护」因倒挂暂停。",
			ActionTip:   "检查账号凭据的 model_mapping 映射表是否完整，以及「倍率守护」和「自动调价」页面的分组状态。",
		},
		{
			Term:        "oauth_token_expired / invalid_grant",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "OAuth 账号授权凭证过期或被官方踢出",
			Explanation: "用于反代的 Claude/Codex/Gemini 等 OAuth 号池账号 Refresh Token 过期、密钥轮换失效或官方风控掉线，导致刷新 Token 失败。",
			ActionTip:   "在「号池管理」或对应号池面板排查 invalid_grant 账号，重新授权刷新凭证或切换新号补充。",
		},
		{
			Term:        "per_unit / long_context / fast_tier",
			Category:    "AI 接口与计费错误",
			PlainTitle:  "按次生图、272K 长上下文与 Fast 极速计费",
			Explanation: "并非所有模型都按固定单价扣费：生图/视频类按张/按分辨率固定计次（per_unit）；部分旗舰模型单次输入超 272K/200K 上下文或开启 Fast/Priority 通道时，官方计费本身会触发阶梯翻倍。",
			ActionTip:   "在「渠道管理 → 上游倍率核验」里系统已自动剥离按次生图并兼容长上下文/Fast 容差，出现按次扣费请直接看分组明细。",
		},

		// ===== 分类 4：Sub2API 业务与调度（4 条） =====
		{
			Term:        "concurrency_queue_depth / db_conn_waiting",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "并发坑位排队与数据库等锁积压",
			Explanation: "说明 Sub2API 当前并发槽位全部占满或 PostgreSQL 连接数吃紧，新请求卡在队列里等待释放，持续升高会引发大面积 504 网关超时。",
			ActionTip:   "先查是否遭高频洪水攻击打满，再在「运行总览」查看是否因上游集体慢响应/429 拖垮了并发周转率。",
		},
		{
			Term:        "account_cooldown / rate_guard_paused",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "账号健康冷却避让与倍率倒挂保护停用",
			Explanation: "账号连续触发限流或异常时，调度系统会将其短暂放入冷却期避让；当「倍率守护」检测到上游悄悄涨价导致你售价低于采购成本（倒挂）时，也会主动暂停倒挂账号止损。",
			ActionTip:   "可在「状态监控」查看冷却倒计时，或在「渠道管理 → 自动调价」开启缺号保供以自动平滑跟价与恢复。",
		},
		{
			Term:        "group_deleted / model_not_allowed",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "访问已删除分组或未授权模型",
			Explanation: "有客户端仍在使用你已下线的旧分组配置，或外部脚本在批量探测、尝试越权调用未向当前 Key 开放的高价模型。",
			ActionTip:   "如果是老客户没改配置请通知替换；若检测到陌生 IP 短时间枚举大量未开模型名称，直接封禁。",
		},
		{
			Term:        "payment_orders: FAILED / ORDER_RECOVERED",
			Category:    "Sub2API 业务与调度",
			PlainTitle:  "支付订单失败、掉单与轮询补单恢复",
			Explanation: "FAILED 代表支付下单或收款回调彻底失败；ORDER_RECOVERED 表示异步回调未正常到达、靠后端主动查单追回入账。短时大量异常通常意味着支付网关网络故障、密钥误配或刷假单探路。",
			ActionTip:   "核对支付插件回调域名与签名密钥，并在「安全防护 → 资金与支付异动」查看高频撤单与大额订单记录。",
		},

		// ===== 分类 5：安全防护与反代（4 条） =====
		{
			Term:        "invalid_api_key / api_key_disabled",
			Category:    "安全防护与反代",
			PlainTitle:  "无效密钥或已停用密钥的持续访问",
			Explanation: "网关拦截了带着不存在 sk- Key 或已吊销 Key 的请求。零星几条属于用户配置错误或过期测试代码；短时间集中暴增则是自动脚本死循环或字典猜 Key。",
			ActionTip:   "在「可疑攻击 IP 榜」确认来源 IP：若单 IP 短时爆发数百上千次，直接复制一键封禁命令到 Nginx。",
		},
		{
			Term:        "auth.token.refresh / auth.login 401",
			Category:    "安全防护与反代",
			PlainTitle:  "后台与用户登录令牌高频爆破失败",
			Explanation: "审计日志捕捉到的登录或刷新令牌 401 失败尝试。正常人输错密码最多两三次，而自动化撞库字典会每秒几十次持续尝试密码。",
			ActionTip:   "确认 Nginx 已为认证路由开启 limit_req 限流，并对持续试错的攻击 IP 拉黑。",
		},
		{
			Term:        "admin_balance (redeem_codes)",
			Category:    "安全防护与反代",
			PlainTitle:  "后台人工直调余额审计记录",
			Explanation: "管理员在后台直接加扣用户额度的资金流水记录，不经过在线支付通道收银。若管理员凭据或签名密钥泄露，攻击者常利用此操作偷加巨额余额。",
			ActionTip:   "定期抽检「资金与支付异动」中的 admin_balance 流水；发现非本人操作立即重置密码并更换 APP_SECRET。",
		},
		{
			Term:        "Nginx 444 & limit_req",
			Category:    "安全防护与反代",
			PlainTitle:  "静默掐断恶意扫洞探针与接口限流",
			Explanation: "444 是 Nginx 独有防御状态码——面对扫描 .env、.git、wp-login 等敏感路径的爬虫时，直接断掉 TCP 连接、一字节都不返回，最大限度节省带宽并降低暴露面。",
			ActionTip:   "按仓库 docs/reverse-proxy.md 接入防护规则与认证限流配置，即可在网关最前线拦下绝大多数自动扫描器。",
		},
	}
}
