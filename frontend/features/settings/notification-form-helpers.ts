import { useEffect, useMemo, useState } from "react"
import { apiFetch } from "@/lib/api"
import type {
  Channel,
  ChannelAPIKeyPage,
  NotificationChannel,
  NotificationChannelType,
  NotificationEvent,
} from "@/lib/api-types"

export interface ConfigState {
  // telegram
  bot_token: string
  chat_id: string
  // webhook
  url: string
  method: string
  headers: string // 原始 JSON 字符串，留空 = 不传
  payload_format: "default" | "ops_bot" | "custom_json"
  source: string
  bot_mode: "direct" | "persona"
  bot_channel: string
  bot_target: string
  body_template: string
  // email
  host: string
  port: string
  username: string
  password: string
  from: string
  to: string // 逗号分隔
  use_tls: boolean
  // wecom / dingtalk / feishu
  webhook_url: string
  secret: string
  // pushplus / serverchan
  pushplus_token: string
  serverchan_sendkey: string
}

export interface SubRow {
  channel_ids: number[]
  active_only: boolean
  event_mode: "all" | "custom"
  events: NotificationEvent[]
  mode: "all" | "groups"
  groups: string[]
}

export interface FormState {
  name: string
  type: NotificationChannelType
  enabled: boolean
  proxy_enabled: boolean
  cfg: ConfigState
  subs: SubRow[]
}

export function emptyConfig(): ConfigState {
  return {
    bot_token: "",
    chat_id: "",
    url: "",
    method: "POST",
    headers: "",
    payload_format: "default",
    source: "",
    bot_mode: "direct",
    bot_channel: "",
    bot_target: "",
    body_template: "",
    host: "",
    port: "",
    username: "",
    password: "",
    from: "",
    to: "",
    use_tls: false,
    webhook_url: "",
    secret: "",
    pushplus_token: "",
    serverchan_sendkey: "",
  }
}

export const notificationEventOptions: Array<{ id: string; label: string; events: NotificationEvent[] }> = [
  {
    id: "balance_low",
    label: "使用中渠道余额不足",
    events: ["balance_low"],
  },
  {
    id: "balance_burn_rate",
    label: "使用中渠道余额下降过快",
    events: ["balance_burn_rate_high"],
  },
  {
    id: "active_group_balance",
    label: "使用中分组额度不足/耗尽",
    events: ["active_group_balance_risk"],
  },
  {
    id: "scheduler_health",
    label: "调度健康",
    events: ["scheduler_key_error_rate_high"],
  },
  {
    id: "rate_changed",
    label: "倍率变化/倒挂",
    events: ["rate_changed", "rate_margin_inverted", "rate_guard_paused", "rate_guard_recovered", "rate_auto_adjusted"],
  },
  {
    id: "rate_group_changed",
    label: "分组变动",
    events: ["rate_structure_changed", "rate_added", "rate_removed"],
  },
  { id: "announcement", label: "上游公告", events: ["announcement"] },
  { id: "login_failed", label: "登录失败", events: ["login_failed"] },
  { id: "captcha_failed", label: "验证码失败", events: ["captcha_failed"] },
  { id: "monitor_failed", label: "采集失败", events: ["monitor_failed"] },
  {
    id: "subscription_notice",
    label: "订阅通知",
    events: [
      "subscription_daily_remaining_low",
      "subscription_weekly_remaining_low",
      "subscription_monthly_remaining_low",
      "subscription_expiring",
    ],
  },
  {
    id: "security_guard",
    label: "安全防护告警（DDoS/爆破/资金/支付/注册）",
    events: [
      "security_alert",
      "security_fund_anomaly",
      "security_traffic_attack",
    ],
  },
  {
    id: "autopilot_stop_loss",
    label: "智能调控止损（暗涨熔断/删号失效/单上游/补位/套利）",
    events: [
      "real_cost_surge_paused",
      "upstream_key_invalidated",
      "group_redundancy_degraded",
      "autopilot_standby_promoted",
      "model_catalog_drift",
      "arbitrage_opportunity",
      "autopilot_blast_breaker",
    ],
  },
  {
    id: "autopilot_digest",
    label: "定时值班简报（早间值班/晚间经营快报）",
    events: ["daily_autopilot_digest"],
  },
]

export const allNotificationEvents = Array.from(
  new Set(notificationEventOptions.flatMap((option) => option.events)),
)

const rateEventSet = new Set<NotificationEvent>([
  "rate_changed",
  "rate_margin_inverted",
  "rate_guard_paused",
  "rate_guard_recovered",
  "rate_auto_adjusted",
  "rate_structure_changed",
  "rate_added",
  "rate_removed",
])

export function hasRateEvents(row: SubRow) {
  return row.event_mode === "all" || row.events.some((event) => rateEventSet.has(event))
}

export function initialState(c?: NotificationChannel | null): FormState {
  let subs: SubRow[] = []
  if (c?.subscriptions) {
    try {
      // 宽松解析：兼容历史 channel_id 单值格式（旧数据由后端原样返回）
      const parsed = JSON.parse(c.subscriptions) as Array<Record<string, unknown>>
      subs = parsed.map((s) => {
        const ids = (s.channel_ids as number[] | undefined) ?? []
        const legacyId = s.channel_id as number | undefined
        const channel_ids =
          ids.length > 0 ? ids : legacyId != null ? [legacyId] : []
        const events = (s.events as NotificationEvent[] | undefined) ?? []
        return {
          channel_ids,
          active_only: typeof s.active_only === "boolean" ? s.active_only : true,
          event_mode: events.length > 0 ? "custom" : "all",
          events,
          mode: s.mode === "groups" ? "groups" : "all",
          groups: (s.groups as string[] | undefined) ?? [],
        }
      })
    } catch {
      subs = []
    }
  }
  return {
    name: c?.name ?? "",
    type: c?.type ?? "telegram",
    enabled: c?.enabled ?? true,
    proxy_enabled: c?.proxy_enabled ?? false,
    cfg: emptyConfig(),
    subs,
  }
}

// buildConfigByType 把 cfg state 序列化成各 notifier 期望的 JSON。
// 编辑模式下仅发送非空/已修改字段，交由后端保留未触碰的原密钥与配置项。
export function buildConfigByType(type: NotificationChannelType, cfg: ConfigState, isEdit = false): string {
  switch (type) {
    case "telegram": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.bot_token.trim()) body.bot_token = cfg.bot_token
      if (!isEdit || cfg.chat_id.trim()) body.chat_id = cfg.chat_id
      return JSON.stringify(body)
    }
    case "webhook": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.url.trim()) body.url = cfg.url
      if (cfg.method && cfg.method !== "POST") body.method = cfg.method
      if (cfg.headers.trim()) {
        // 验证是合法 JSON object；不是就抛错让用户改
        const parsed = JSON.parse(cfg.headers)
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
          body.headers = parsed
        } else {
          throw new Error("headers 必须是 JSON 对象，例如 {\"X-Ops-Notify-Token\":\"...\"}")
        }
      }
      if (cfg.payload_format !== "default") {
        body.payload_format = cfg.payload_format
      }
      if (cfg.source.trim()) {
        body.source = cfg.source.trim()
      }
      if (cfg.payload_format === "ops_bot") {
        if (cfg.bot_mode && cfg.bot_mode !== "direct") body.mode = cfg.bot_mode
        if (cfg.bot_channel.trim()) body.channel = cfg.bot_channel.trim()
        if (cfg.bot_target.trim()) body.target = cfg.bot_target.trim()
      }
      if (cfg.payload_format === "custom_json") {
        const tpl = cfg.body_template.trim()
        if (!tpl) throw new Error("自定义 JSON 模板模式下，模板内容不能为空")
        body.body_template = tpl
      }
      return JSON.stringify(body)
    }
    case "email": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.host.trim()) body.host = cfg.host
      if (cfg.port.trim() || !isEdit) {
        const port = Number(cfg.port)
        if (!Number.isFinite(port) || port <= 0) throw new Error("端口必须是正整数")
        body.port = port
      }
      if (!isEdit || cfg.username.trim()) body.username = cfg.username
      if (!isEdit || cfg.password) body.password = cfg.password
      if (!isEdit || cfg.from.trim()) body.from = cfg.from
      if (cfg.to.trim() || !isEdit) {
        const to = cfg.to.split(",").map((s) => s.trim()).filter(Boolean)
        if (to.length === 0) throw new Error("收件人至少一个")
        body.to = to
      }
      if (!isEdit || cfg.use_tls) body.use_tls = cfg.use_tls
      return JSON.stringify(body)
    }
    case "wecom":
      return JSON.stringify(cfg.webhook_url.trim() || !isEdit ? { webhook_url: cfg.webhook_url } : {})
    case "dingtalk":
    case "feishu": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.webhook_url.trim()) body.webhook_url = cfg.webhook_url
      if (cfg.secret) body.secret = cfg.secret
      return JSON.stringify(body)
    }
    case "pushplus": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.pushplus_token.trim()) body.token = cfg.pushplus_token.trim()
      return JSON.stringify(body)
    }
    case "serverchan": {
      const body: Record<string, unknown> = {}
      if (!isEdit || cfg.serverchan_sendkey.trim()) body.sendkey = cfg.serverchan_sendkey.trim()
      return JSON.stringify(body)
    }
    default:
      throw new Error("该通知类型已下线，请改用 Webhook 或其他通知方式")
  }
}

export interface ActiveKeySelector {
  loading: boolean
  knownIDs: number[] | null
  errorCount: number
  load: () => Promise<number[]>
}

export function useActiveKeySelector(channels: Channel[]): ActiveKeySelector {
  const [loading, setLoading] = useState(false)
  const [knownIDs, setKnownIDs] = useState<number[] | null>(null)
  const [errorCount, setErrorCount] = useState(0)
  const key = useMemo(() => channels.map((c) => c.id).sort((a, b) => a - b).join(","), [channels])

  useEffect(() => {
    setKnownIDs(null)
    setErrorCount(0)
  }, [key])

  async function load() {
    if (knownIDs) return knownIDs
    setLoading(true)
    try {
      const results = await Promise.allSettled(
        channels.map(async (channel) => ({
          id: channel.id,
          active: await channelHasActiveKey(channel.id),
        })),
      )
      const nextIDs: number[] = []
      let nextErrorCount = 0
      for (const result of results) {
        if (result.status === "fulfilled") {
          if (result.value.active) nextIDs.push(result.value.id)
        } else {
          nextErrorCount += 1
        }
      }
      nextIDs.sort((a, b) => a - b)
      setKnownIDs(nextIDs)
      setErrorCount(nextErrorCount)
      return nextIDs
    } finally {
      setLoading(false)
    }
  }

  return { loading, knownIDs, errorCount, load }
}

export async function channelHasActiveKey(channelID: number) {
  const pageSize = 100
  let page = 1
  let pages = 1
  while (page <= pages) {
    const res = await apiFetch<ChannelAPIKeyPage>(
      `/channels/${channelID}/api-keys?page=${page}&page_size=${pageSize}`,
    )
    if ((res.items ?? []).some((key) => key.status === "active")) return true
    pages = Math.max(1, res.pages ?? 1)
    page += 1
  }
  return false
}

