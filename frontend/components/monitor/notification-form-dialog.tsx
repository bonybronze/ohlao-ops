"use client"

import { useEffect, useId, useMemo, useState, type FormEvent } from "react"
import { ExternalLink, KeyRound, Loader2, Plus, Send, Trash2 } from "lucide-react"
import { toast } from "sonner"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Checkbox } from "@/components/ui/checkbox"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { ScrollArea } from "@/components/ui/scroll-area"
import { apiFetch } from "@/lib/api"
import { cn } from "@/lib/utils"
import { useTriggerRefresh } from "@/lib/refresh-context"
import { useChannels, useMultiChannelRates } from "@/lib/queries"
import type {
  Channel,
  ChannelAPIKeyPage,
  NotificationChannel,
  NotificationChannelType,
  NotificationEvent,
} from "@/lib/api-types"

interface NotificationFormDialogProps {
  open: boolean
  onOpenChange: (v: boolean) => void
  channel?: NotificationChannel | null
  mode?: "delivery" | "subscriptions"
}

interface ConfigState {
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

interface SubRow {
  channel_ids: number[]
  active_only: boolean
  event_mode: "all" | "custom"
  events: NotificationEvent[]
  mode: "all" | "groups"
  groups: string[]
}

interface FormState {
  name: string
  type: NotificationChannelType
  enabled: boolean
  proxy_enabled: boolean
  cfg: ConfigState
  subs: SubRow[]
}

function emptyConfig(): ConfigState {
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

const notificationEventOptions: Array<{ id: string; label: string; events: NotificationEvent[] }> = [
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

const allNotificationEvents = Array.from(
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

function hasRateEvents(row: SubRow) {
  return row.event_mode === "all" || row.events.some((event) => rateEventSet.has(event))
}

function initialState(c?: NotificationChannel | null): FormState {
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
function buildConfigByType(type: NotificationChannelType, cfg: ConfigState, isEdit = false): string {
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

interface ActiveKeySelector {
  loading: boolean
  knownIDs: number[] | null
  errorCount: number
  load: () => Promise<number[]>
}

function useActiveKeySelector(channels: Channel[]): ActiveKeySelector {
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

async function channelHasActiveKey(channelID: number) {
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

export function NotificationFormDialog({
  open,
  onOpenChange,
  channel,
  mode = "delivery",
}: NotificationFormDialogProps) {
  const [form, setForm] = useState<FormState>(() => initialState(channel))
  const [submitting, setSubmitting] = useState(false)
  const [testing, setTesting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const refresh = useTriggerRefresh()
  const channels = useChannels()
  const channelOptions = channels.data ?? []
  const activeKeySelector = useActiveKeySelector(channelOptions)

  useEffect(() => {
    if (open) {
      setForm(initialState(channel))
      setError(null)
    }
  }, [open, channel])

  const isEdit = !!channel
  const showDelivery = mode === "delivery"
  const showSubscriptions = mode === "subscriptions"

  function updateCfg(patch: Partial<ConfigState>) {
    setForm((f) => ({ ...f, cfg: { ...f.cfg, ...patch } }))
  }

  function addSub() {
    setForm((f) => ({
      ...f,
      subs: [...f.subs, { channel_ids: [], active_only: true, event_mode: "all", events: [], mode: "all", groups: [] }],
    }))
  }

  function updateSub(idx: number, patch: Partial<SubRow>) {
    setForm((f) => {
      const next = f.subs.slice()
      next[idx] = { ...next[idx], ...patch }
      return { ...f, subs: next }
    })
  }

  function removeSub(idx: number) {
    setForm((f) => ({ ...f, subs: f.subs.filter((_, i) => i !== idx) }))
  }

  function buildDeliveryConfigJSON(): string {
    const requireConfig = showDelivery && !isEdit
    const hasConfigInput = (() => {
      if (!showDelivery) return false
      switch (form.type) {
        case "telegram":
          return !!(form.cfg.bot_token.trim() || form.cfg.chat_id.trim())
        case "webhook":
          return !!(
            form.cfg.url.trim() ||
            (form.cfg.method && form.cfg.method !== "POST") ||
            form.cfg.headers.trim() ||
            form.cfg.payload_format !== "default" ||
            form.cfg.source.trim() ||
            form.cfg.bot_mode !== "direct" ||
            form.cfg.bot_channel.trim() ||
            form.cfg.bot_target.trim() ||
            form.cfg.body_template.trim()
          )
        case "email":
          return !!(
            form.cfg.host.trim() ||
            form.cfg.port.trim() ||
            form.cfg.username.trim() ||
            form.cfg.password ||
            form.cfg.from.trim() ||
            form.cfg.to.trim() ||
            form.cfg.use_tls
          )
        case "dingtalk":
        case "feishu":
          return !!(form.cfg.webhook_url.trim() || form.cfg.secret)
        case "pushplus":
          return !!form.cfg.pushplus_token.trim()
        case "serverchan":
          return !!form.cfg.serverchan_sendkey.trim()
        default:
          return !!form.cfg.webhook_url.trim()
      }
    })()

    if (requireConfig || hasConfigInput) {
      return buildConfigByType(form.type, form.cfg, isEdit)
    }
    return ""
  }

  async function handleTestDraft() {
    setError(null)
    setTesting(true)
    try {
      const configJSON = buildDeliveryConfigJSON()
      const res = await apiFetch<{ ok: boolean; error?: string }>("/notifications/channels/test-draft", {
        method: "POST",
        body: JSON.stringify({
          id: channel?.id ?? 0,
          name: form.name.trim() || "测试通道",
          type: form.type,
          proxy_enabled: form.proxy_enabled,
          config: configJSON,
        }),
      })
      if (res.ok) {
        toast.success("测试消息已发送，请查收确认")
      } else {
        const msg = res.error || "测试发送失败"
        setError(msg)
        toast.error(msg)
      }
    } catch (e) {
      const msg = e instanceof Error ? e.message : "测试发送失败"
      setError(msg)
      toast.error(msg)
    } finally {
      setTesting(false)
    }
  }

  async function handleSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setError(null)
    setSubmitting(true)
    try {
      if (showSubscriptions) {
        for (const s of form.subs) {
          if (s.channel_ids.length === 0) {
            throw new Error("订阅列表里有未选择上游的规则，请补全或删除")
          }
          if (s.event_mode === "custom" && s.events.length === 0) {
            throw new Error("指定事件模式下至少选择一个事件")
          }
        }
      }

      const configJSON = buildDeliveryConfigJSON()

      const subscriptions = JSON.stringify(
        form.subs.map((s) => {
          const rateEventsEnabled = hasRateEvents(s)
          const mode = rateEventsEnabled ? s.mode : "all"
          return {
            channel_ids: s.channel_ids,
            active_only: s.active_only,
            mode,
            groups: mode === "groups" ? s.groups : [],
            events: s.event_mode === "custom" ? s.events : [],
          }
        }),
      )

      const body: Record<string, unknown> = {
        name: form.name,
        type: form.type,
        enabled: form.enabled,
        proxy_enabled: form.proxy_enabled,
        subscriptions,
      }
      if (configJSON) body.config = configJSON

      if (isEdit) {
        await apiFetch(`/notifications/channels/${channel!.id}`, {
          method: "PUT",
          body: JSON.stringify(body),
        })
      } else {
        await apiFetch(`/notifications/channels`, {
          method: "POST",
          body: JSON.stringify(body),
        })
      }
      onOpenChange(false)
      refresh()
    } catch (e) {
      const err = e as Error
      setError(err.message || "保存失败")
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[88vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>
            {showSubscriptions
              ? `${channel?.name ?? "通知渠道"} · 消息订阅`
              : isEdit
                ? "编辑推送方式"
                : "新增推送方式"}
          </DialogTitle>
          <DialogDescription>
            {showSubscriptions
              ? "只选择哪些上游、事件和分组会推送到这个方式；Bot、Webhook 和代理在推送方式里配置。"
              : "配置 Telegram、飞书、Webhook 等发送出口；可先点击「测试发送」验通，保存后默认立即启用。"}
          </DialogDescription>
        </DialogHeader>

        <form onSubmit={handleSubmit} className="space-y-3">
          {showDelivery ? (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="notify-name">名称</Label>
                  <Input
                    id="notify-name"
                    placeholder="例如：TG-运维群"
                    value={form.name}
                    onChange={(e) => setForm({ ...form, name: e.target.value })}
                    required
                    disabled={submitting}
                  />
                </div>

                <div className="space-y-1.5">
                  <Label htmlFor="notify-type">推送方式</Label>
                  <Select
                    value={form.type}
                    onValueChange={(v) =>
                      setForm({ ...form, type: v as NotificationChannelType, cfg: emptyConfig() })
                    }
                    disabled={isEdit || submitting}
                  >
                    <SelectTrigger id="notify-type" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="telegram">Telegram</SelectItem>
                      <SelectItem value="webhook">Webhook</SelectItem>
                      <SelectItem value="email">Email</SelectItem>
                      <SelectItem value="wecom">企业微信</SelectItem>
                      <SelectItem value="dingtalk">钉钉</SelectItem>
                      <SelectItem value="feishu">飞书</SelectItem>
                      <SelectItem value="pushplus">PushPlus（微信）</SelectItem>
                      <SelectItem value="serverchan">Server酱（微信）</SelectItem>
                    </SelectContent>
                  </Select>
                  {isEdit ? (
                    <p className="text-[0.75rem] text-muted-foreground">推送方式创建后不可修改</p>
                  ) : null}
                </div>
              </div>

              <ConfigFields
                type={form.type}
                cfg={form.cfg}
                updateCfg={updateCfg}
                disabled={submitting}
                isEdit={isEdit}
              />

              <div className="grid gap-2 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <Label htmlFor="notification-enabled" className="text-sm font-medium">启用推送</Label>
                    <p className="text-xs text-muted-foreground">关闭后不会自动发送</p>
                  </div>
                  <Switch
                    id="notification-enabled"
                    checked={form.enabled}
                    onCheckedChange={(v) => setForm({ ...form, enabled: v })}
                    disabled={submitting}
                  />
                </div>

                <div className="flex items-center justify-between rounded-lg border border-border px-3 py-2">
                  <div>
                    <Label htmlFor="notification-proxy-enabled" className="text-sm font-medium">走系统代理</Label>
                    <p className="text-xs text-muted-foreground">适合 TG 等需要代理的出口</p>
                  </div>
                  <Switch
                    id="notification-proxy-enabled"
                    checked={form.proxy_enabled}
                    onCheckedChange={(v) => setForm({ ...form, proxy_enabled: v })}
                    disabled={submitting}
                  />
                </div>
              </div>
            </>
          ) : (
            <div className="rounded-lg border border-border bg-muted/20 px-3 py-2">
              <p className="text-sm font-medium text-foreground">{form.name}</p>
              <p className="text-xs text-muted-foreground">
                当前只编辑消息订阅，不会改动推送密钥、Webhook 或代理配置。
              </p>
            </div>
          )}

          {showSubscriptions ? (
            <div className="space-y-2 rounded-lg border border-border p-3">
            <div className="flex items-center justify-between">
              <div>
                <p className="text-sm font-medium">订阅规则</p>
                <p className="text-[0.75rem] text-muted-foreground">
                  留空 = 收到所有上游的所有事件；添加规则后只收命中的
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="h-7 gap-1 text-xs"
                onClick={addSub}
                disabled={submitting}
              >
                <Plus className="size-3" />
                添加
              </Button>
            </div>

            {form.subs.length === 0 ? (
              <p className="rounded border border-dashed border-border px-3 py-2 text-xs text-muted-foreground">
                暂无订阅，所有事件都会收到
              </p>
            ) : (
              <div className="space-y-2">
                {form.subs.map((row, idx) => (
                  <SubRowEditor
                    key={idx}
                    rowIndex={idx}
                    row={row}
                    channels={channelOptions}
                    activeKeySelector={activeKeySelector}
                    onChange={(patch) => updateSub(idx, patch)}
                    onRemove={() => removeSub(idx)}
                    disabled={submitting}
                  />
                ))}
              </div>
            )}
            </div>
          ) : null}

          {error ? (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          ) : null}

          <DialogFooter className="gap-2 sm:justify-between">
            {showDelivery ? (
              <Button
                type="button"
                variant="outline"
                className="gap-1.5"
                onClick={() => void handleTestDraft()}
                disabled={submitting || testing}
              >
                {testing ? <Loader2 className="size-3.5 animate-spin" /> : <Send className="size-3.5" />}
                {testing ? "发送中…" : "测试发送"}
              </Button>
            ) : <span />}
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
                disabled={submitting || testing}
              >
                取消
              </Button>
              <Button type="submit" disabled={submitting || testing}>
                {submitting ? "保存中…" : "保存"}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

interface ConfigFieldsProps {
  type: NotificationChannelType
  cfg: ConfigState
  updateCfg: (patch: Partial<ConfigState>) => void
  disabled: boolean
  isEdit: boolean
}

function ConfigFields({ type, cfg, updateCfg, disabled, isEdit }: ConfigFieldsProps) {
  const hint = isEdit ? (
    <p className="text-[0.75rem] text-muted-foreground">编辑模式下留空保留原值</p>
  ) : null

  if (type === "telegram") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Telegram</p>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="tg-token">Bot Token</Label>
            <Input
              id="tg-token"
              type="password"
              placeholder="123456:ABC-..."
              value={cfg.bot_token}
              onChange={(e) => updateCfg({ bot_token: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="tg-chat">Chat ID</Label>
            <Input
              id="tg-chat"
              placeholder="-1001234567890 或 @channelname"
              value={cfg.chat_id}
              onChange={(e) => updateCfg({ chat_id: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        {hint}
      </div>
    )
  }

  if (type === "webhook") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Webhook</p>
        <div className="space-y-1.5">
          <Label htmlFor="wh-url">URL</Label>
          <Input
            id="wh-url"
            placeholder="https://example.com/hook"
            value={cfg.url}
            onChange={(e) => updateCfg({ url: e.target.value })}
            required={!isEdit}
            disabled={disabled}
          />
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <div className="space-y-1.5">
            <Label htmlFor="wh-method">Method</Label>
            <Select
              value={cfg.method || "POST"}
              onValueChange={(v) => updateCfg({ method: v })}
              disabled={disabled}
            >
              <SelectTrigger id="wh-method">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="POST">POST</SelectItem>
                <SelectItem value="PUT">PUT</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="wh-headers">Headers (JSON, 可选)</Label>
            <Input
              id="wh-headers"
              placeholder='{"X-Ops-Notify-Token":"..."} 或 {"Authorization":"Bearer ..."}'
              value={cfg.headers}
              onChange={(e) => updateCfg({ headers: e.target.value })}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="wh-payload-format">推送格式</Label>
          <Select
            value={cfg.payload_format || "default"}
            onValueChange={(v) =>
              updateCfg({ payload_format: v as ConfigState["payload_format"] })
            }
            disabled={disabled}
          >
            <SelectTrigger id="wh-payload-format">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="default">标准事件 JSON（默认）</SelectItem>
              <SelectItem value="ops_bot">通用运维 Bot（兼容 /api/v1/ops/notify）</SelectItem>
              <SelectItem value="custom_json">自定义 JSON 模板</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {cfg.payload_format === "ops_bot" ? (
          <div className="grid grid-cols-1 gap-2 rounded-md border border-border/70 bg-muted/20 p-2.5 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="wh-source" className="text-xs">来源标识（可选）</Label>
              <Input
                id="wh-source"
                placeholder="ops"
                value={cfg.source}
                onChange={(e) => updateCfg({ source: e.target.value })}
                disabled={disabled}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-mode" className="text-xs">播报模式</Label>
              <Select
                value={cfg.bot_mode || "direct"}
                onValueChange={(v) => updateCfg({ bot_mode: v as "direct" | "persona" })}
                disabled={disabled}
              >
                <SelectTrigger id="wh-bot-mode">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="direct">直推原始告警（direct）</SelectItem>
                  <SelectItem value="persona">拟人转写播报（persona）</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-channel" className="text-xs">目标通道（可选）</Label>
              <Input
                id="wh-bot-channel"
                placeholder="留空走机器人默认目标"
                value={cfg.bot_channel}
                onChange={(e) => updateCfg({ bot_channel: e.target.value })}
                disabled={disabled}
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="wh-bot-target" className="text-xs">目标会话 ID（可选）</Label>
              <Input
                id="wh-bot-target"
                placeholder="例如群号或 Chat ID，留空走默认"
                value={cfg.bot_target}
                onChange={(e) => updateCfg({ bot_target: e.target.value })}
                disabled={disabled}
              />
            </div>
          </div>
        ) : null}

        {cfg.payload_format === "custom_json" ? (
          <div className="space-y-1.5">
            <Label htmlFor="wh-body-tpl">JSON 模板</Label>
            <textarea
              id="wh-body-tpl"
              rows={4}
              placeholder='{"title":"{{title}}","content":"{{body}}","level":"{{severity}}"}'
              value={cfg.body_template}
              onChange={(e) => updateCfg({ body_template: e.target.value })}
              disabled={disabled}
              className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs outline-none focus-visible:ring-1 focus-visible:ring-ring"
            />
            <p className="text-[0.75rem] text-muted-foreground">
              支持占位符：<code className="font-mono">{"{{event}}"}</code>、<code className="font-mono">{"{{severity}}"}</code>、<code className="font-mono">{"{{title}}"}</code>、<code className="font-mono">{"{{body}}"}</code>、<code className="font-mono">{"{{source}}"}</code>（已自动 JSON 转义）。
            </p>
          </div>
        ) : null}
        {hint}
      </div>
    )
  }

  if (type === "email") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Email (SMTP)</p>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="em-host">Host</Label>
            <Input
              id="em-host"
              placeholder="smtp.example.com"
              value={cfg.host}
              onChange={(e) => updateCfg({ host: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-port">Port</Label>
            <Input
              id="em-port"
              type="number"
              placeholder="465"
              value={cfg.port}
              onChange={(e) => updateCfg({ port: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="em-user">Username</Label>
            <Input
              id="em-user"
              value={cfg.username}
              onChange={(e) => updateCfg({ username: e.target.value })}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-pass">Password</Label>
            <Input
              id="em-pass"
              type="password"
              value={cfg.password}
              onChange={(e) => updateCfg({ password: e.target.value })}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="em-from">From</Label>
            <Input
              id="em-from"
              placeholder="alert@example.com"
              value={cfg.from}
              onChange={(e) => updateCfg({ from: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="em-to">To (逗号分隔多个)</Label>
            <Input
              id="em-to"
              placeholder="a@x.com, b@x.com"
              value={cfg.to}
              onChange={(e) => updateCfg({ to: e.target.value })}
              required={!isEdit}
              disabled={disabled}
            />
          </div>
        </div>
        <div className="flex items-center justify-between">
          <Label htmlFor="em-tls" className="text-sm font-normal">
            隐式 TLS (一般 465 端口开启)
          </Label>
          <Switch
            id="em-tls"
            checked={cfg.use_tls}
            onCheckedChange={(v) => updateCfg({ use_tls: v })}
            disabled={disabled}
          />
        </div>
        {hint}
      </div>
    )
  }

  if (type === "pushplus") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">PushPlus（微信推送）</p>
        <div className="space-y-1.5">
          <Label htmlFor="pp-token">Token</Label>
          <Input
            id="pp-token"
            type="password"
            placeholder="粘贴 PushPlus 的 Token"
            value={cfg.pushplus_token}
            onChange={(e) => updateCfg({ pushplus_token: e.target.value })}
            required={!isEdit}
            disabled={disabled}
            autoComplete="off"
          />
          <p className="text-[0.75rem] text-muted-foreground">
            只需要填写 Token。还没有？{" "}
            <a
              href="https://www.pushplus.plus/"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-0.5 font-medium text-primary underline underline-offset-2 hover:opacity-80"
            >
              打开 PushPlus 获取 Token
              <ExternalLink className="size-3" />
            </a>
            （微信扫码登录后复制）
          </p>
        </div>
        {hint}
      </div>
    )
  }

  if (type === "serverchan") {
    return (
      <div className="space-y-2 rounded-lg border border-border p-3">
        <p className="text-xs font-medium text-muted-foreground">Server酱（微信推送）</p>
        <div className="space-y-1.5">
          <Label htmlFor="sc-sendkey">SendKey</Label>
          <Input
            id="sc-sendkey"
            type="password"
            placeholder="粘贴 Server酱的 SendKey"
            value={cfg.serverchan_sendkey}
            onChange={(e) => updateCfg({ serverchan_sendkey: e.target.value })}
            required={!isEdit}
            disabled={disabled}
            autoComplete="off"
          />
          <p className="text-[0.75rem] text-muted-foreground">
            只需要填写 SendKey。还没有？{" "}
            <a
              href="https://sct.ftqq.com/"
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-0.5 font-medium text-primary underline underline-offset-2 hover:opacity-80"
            >
              打开 Server酱获取 SendKey
              <ExternalLink className="size-3" />
            </a>
            （微信扫码登录后复制）
          </p>
        </div>
        {hint}
      </div>
    )
  }

  // wecom / dingtalk / feishu
  const supportsSecret = type === "dingtalk" || type === "feishu"
  return (
    <div className="space-y-2 rounded-lg border border-border p-3">
      <p className="text-xs font-medium text-muted-foreground">
        {type === "wecom" ? "企业微信" : type === "dingtalk" ? "钉钉" : "飞书"}
      </p>
      <div className={cn("grid grid-cols-1 gap-2", supportsSecret && "sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)]")}>
        <div className="space-y-1.5">
          <Label htmlFor="wb-url">Webhook URL</Label>
          <Input
            id="wb-url"
            value={cfg.webhook_url}
            onChange={(e) => updateCfg({ webhook_url: e.target.value })}
            required={!isEdit}
            disabled={disabled}
          />
        </div>
        {supportsSecret ? (
          <div className="space-y-1.5">
            <Label htmlFor="wb-secret">Secret (可选, HMAC 签名)</Label>
            <Input
              id="wb-secret"
              type="password"
              value={cfg.secret}
              onChange={(e) => updateCfg({ secret: e.target.value })}
              disabled={disabled}
            />
          </div>
        ) : null}
      </div>
      {hint}
    </div>
  )
}

interface SubRowEditorProps {
  rowIndex: number
  row: SubRow
  channels: Channel[]
  activeKeySelector: ActiveKeySelector
  onChange: (patch: Partial<SubRow>) => void
  onRemove: () => void
  disabled: boolean
}

function SubRowEditor({
  rowIndex,
  row,
  channels,
  activeKeySelector,
  onChange,
  onRemove,
  disabled,
}: SubRowEditorProps) {
  const [channelSearch, setChannelSearch] = useState("")
  // 只有真正展开 "指定分组" 时才拉 rates，避免每行都打一次接口
  const showRateGroupFilter = hasRateEvents(row)
  const rateFetchIDs =
    showRateGroupFilter && row.mode === "groups" ? row.channel_ids : []
  const rates = useMultiChannelRates(rateFetchIDs)

  const channelNameMap = useMemo(() => {
    const map = new Map<number, string>()
    for (const c of channels) map.set(c.id, c.name)
    return map
  }, [channels])

  const groupsByChannel = useMemo(() => {
    const map = new Map<number, Set<string>>()
    for (const r of rates.data ?? []) {
      if (!map.has(r.channel_id)) map.set(r.channel_id, new Set())
      map.get(r.channel_id)!.add(r.model_name)
    }
    return Array.from(map.entries())
      .map(([channelId, groups]) => ({
        channelId,
        channelName: channelNameMap.get(channelId) ?? `渠道 ${channelId}`,
        groups: Array.from(groups).sort((a, b) => a.localeCompare(b)),
      }))
      .sort((a, b) => a.channelName.localeCompare(b.channelName))
  }, [rates.data, channelNameMap])

  const groupNames = useMemo(() => {
    const set = new Set<string>()
    for (const r of rates.data ?? []) set.add(r.model_name)
    return Array.from(set).sort((a, b) => a.localeCompare(b))
  }, [rates.data])
  const selectedGroupCount = groupNames.filter((name) => row.groups.includes(name)).length
  const allGroupsSelected = groupNames.length > 0 && selectedGroupCount === groupNames.length
  const someGroupsSelected = selectedGroupCount > 0 && !allGroupsSelected
  const allGroupsChecked = allGroupsSelected ? true : someGroupsSelected ? "indeterminate" : false
  const selectedEventCount = notificationEventOptions.filter((option) =>
    option.events.some((event) => row.events.includes(event)),
  ).length
  const allEventsSelected =
    allNotificationEvents.length > 0 &&
    allNotificationEvents.every((event) => row.events.includes(event))
  const someEventsSelected = row.events.length > 0 && !allEventsSelected
  const allEventsChecked = allEventsSelected ? true : someEventsSelected ? "indeterminate" : false

  function toggleGroup(name: string, checked: boolean) {
    const next = checked
      ? Array.from(new Set([...row.groups, name]))
      : row.groups.filter((g) => g !== name)
    onChange({ groups: next })
  }

  function eventOptionChecked(events: NotificationEvent[]) {
    const matched = events.filter((event) => row.events.includes(event)).length
    if (matched === events.length) return true
    if (matched > 0) return "indeterminate"
    return false
  }

  function toggleEventOption(events: NotificationEvent[], checked: boolean) {
    const eventSet = new Set(events)
    const next = checked
      ? Array.from(new Set([...row.events, ...events]))
      : row.events.filter((item) => !eventSet.has(item))
    onChange({ events: next })
  }

  const activeOnlySwitchId = useId()
  const selectedChannelCount = row.channel_ids.length
  const activeChannelIDs = useMemo(
    () => channels.filter((channel) => channel.monitor_enabled).map((channel) => channel.id),
    [channels],
  )
  const selectedActiveCount = row.channel_ids.filter((id) => activeChannelIDs.includes(id)).length
  const activeKeyIDSet = useMemo(
    () => new Set(activeKeySelector.knownIDs ?? []),
    [activeKeySelector.knownIDs],
  )
  const filteredChannels = useMemo(() => {
    const q = channelSearch.trim().toLowerCase()
    if (!q) return channels
    return channels.filter((c) => {
      const haystack = `${c.id} ${c.name} ${c.type} ${c.site_url}`.toLowerCase()
      return haystack.includes(q)
    })
  }, [channels, channelSearch])

  function toggleChannel(id: number, checked: boolean) {
    const next = checked
      ? Array.from(new Set([...row.channel_ids, id]))
      : row.channel_ids.filter((c) => c !== id)
    onChange({ channel_ids: next })
  }

  function selectActiveChannels() {
    onChange({ channel_ids: activeChannelIDs, active_only: true })
  }

  async function selectActiveKeyChannels() {
    const ids = await activeKeySelector.load()
    onChange({ channel_ids: ids })
  }

  return (
    <div className="space-y-2 rounded-md border border-border p-2.5">
      <div className="space-y-1.5">
        <div className="flex items-center justify-between gap-2 text-xs">
          <span className="font-medium">选择渠道</span>
          <div className="flex items-center gap-1">
            <span className="text-[0.75rem] text-muted-foreground">
              已选 {selectedChannelCount}/{channels.length}
              {row.active_only ? ` · 使用中 ${selectedActiveCount}` : ""}
            </span>
            <Button
              type="button"
              size="icon"
              variant="ghost"
              className="h-7 w-7 text-destructive hover:bg-destructive/10 hover:text-destructive"
              aria-label="删除订阅规则"
              onClick={onRemove}
              disabled={disabled}
            >
              <Trash2 className="size-3.5" />
            </Button>
            </div>
        </div>
        <div className="flex items-center justify-between gap-3 rounded-md border border-border bg-muted/10 px-2.5 py-2">
          <div className="min-w-0">
            <Label htmlFor={activeOnlySwitchId} className="text-xs font-medium text-foreground">仅通知使用中渠道</Label>
            <p className="mt-0.5 text-[0.75rem] text-muted-foreground">
              使用中以渠道的“监控”开关为准；关闭后不再推送
            </p>
          </div>
          <Switch
            id={activeOnlySwitchId}
            checked={row.active_only}
            onCheckedChange={(v) => onChange({ active_only: v })}
            disabled={disabled}
          />
        </div>
        {channels.length === 0 ? (
          <p className="text-[0.75rem] text-muted-foreground">暂无可选上游渠道</p>
        ) : (
          <div className="min-h-0 overflow-hidden rounded-md border border-border bg-muted/20">
            <div className="grid gap-2 border-b border-border p-2 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-center">
              <Input
                value={channelSearch}
                onChange={(e) => setChannelSearch(e.target.value)}
                placeholder="搜索渠道"
                className="h-8 min-w-0 text-xs"
                disabled={disabled}
              />
              <div className="flex min-w-0 flex-wrap gap-1 lg:justify-end">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 px-2 text-xs"
                  onClick={() => onChange({ channel_ids: channels.map((c) => c.id) })}
                  disabled={disabled || channels.length === 0}
                >
                  全选
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 px-2 text-xs"
                  onClick={selectActiveChannels}
                  disabled={disabled || activeChannelIDs.length === 0}
                >
                  使用中
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  className="h-8 gap-1 px-2 text-xs"
                  onClick={selectActiveKeyChannels}
                  disabled={disabled || activeKeySelector.loading || channels.length === 0}
                >
                  {activeKeySelector.loading ? (
                    <Loader2 className="size-3 animate-spin" />
                  ) : (
                    <KeyRound className="size-3" />
                  )}
                  启用 Key
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="h-8 px-2 text-xs"
                  onClick={() => onChange({ channel_ids: [] })}
                  disabled={disabled || row.channel_ids.length === 0}
                >
                  清空
                </Button>
              </div>
            </div>
            <div className="flex items-center justify-between gap-2 px-2 py-1.5 text-[0.75rem] text-muted-foreground">
              <span>显示 {filteredChannels.length}/{channels.length}</span>
              <span>
                监控开 {activeChannelIDs.length}
                {activeKeySelector.knownIDs || activeKeySelector.loading || activeKeySelector.errorCount > 0 ? " · " : ""}
                {activeKeySelector.knownIDs
                  ? `启用 Key ${activeKeySelector.knownIDs.length}`
                  : activeKeySelector.loading
                    ? "检查 Key 中"
                    : ""}
                {activeKeySelector.errorCount > 0
                  ? ` · ${activeKeySelector.errorCount} 个检查失败`
                  : ""}
              </span>
            </div>
            <ScrollArea className="h-56 max-h-[40vh] overflow-hidden">
              <div className="grid grid-cols-1 gap-1 p-2 sm:grid-cols-2">
                {filteredChannels.length === 0 ? (
                  <p className="col-span-full px-1 py-3 text-xs text-muted-foreground">未找到匹配渠道</p>
                ) : null}
                {filteredChannels.map((c) => {
                  const id = `ch-${rowIndex}-${c.id}`
                  const checked = row.channel_ids.includes(c.id)
                  const keyKnown = activeKeySelector.knownIDs !== null
                  const hasActiveKey = activeKeyIDSet.has(c.id)
                  const isActive = c.monitor_enabled
                  return (
                    <label
                      key={c.id}
                      htmlFor={id}
                      className="flex min-w-0 cursor-pointer items-start gap-2 rounded px-2 py-1.5 text-xs hover:bg-accent"
                    >
                      <Checkbox
                        id={id}
                        checked={checked}
                        onCheckedChange={(v) => toggleChannel(c.id, !!v)}
                        disabled={disabled}
                        className="mt-0.5"
                      />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate font-medium text-foreground">{c.name}</span>
                        <span className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[0.75rem] text-muted-foreground">
                          <span className="shrink-0">#{c.id}</span>
                          <span className="shrink-0">{c.type}</span>
                          <span className={isActive ? "shrink-0 text-success" : "shrink-0 text-warning"}>
                            {isActive ? "监控开" : "监控关"}
                          </span>
                          {keyKnown ? (
                            <span
                              className={
                                hasActiveKey ? "shrink-0 text-success" : "shrink-0 text-muted-foreground"
                              }
                            >
                              {hasActiveKey ? "Key 开" : "无启用 Key"}
                            </span>
                          ) : null}
                        </span>
                      </span>
                    </label>
                  )
                })}
              </div>
            </ScrollArea>
          </div>
        )}
      </div>

      <RadioGroup
        value={row.event_mode}
        onValueChange={(v) => {
          const eventMode = v as "all" | "custom"
          onChange({ event_mode: eventMode, events: eventMode === "all" ? [] : row.events })
        }}
        className="flex flex-wrap gap-4"
        disabled={disabled}
      >
        <div className="flex items-center gap-1.5">
          <RadioGroupItem value="all" id={`event-all-${rowIndex}`} />
          <Label
            htmlFor={`event-all-${rowIndex}`}
            className="text-xs font-normal"
          >
            全部事件
          </Label>
        </div>
        <div className="flex items-center gap-1.5">
          <RadioGroupItem value="custom" id={`event-custom-${rowIndex}`} />
          <Label
            htmlFor={`event-custom-${rowIndex}`}
            className="text-xs font-normal"
          >
            指定事件
          </Label>
        </div>
      </RadioGroup>

      {row.event_mode === "custom" ? (
        <div className="space-y-1.5">
          <div className="flex items-center justify-between gap-2 text-xs">
            <label className="flex cursor-pointer items-center gap-1.5">
              <Checkbox
                checked={allEventsChecked}
                onCheckedChange={(v) =>
                  onChange({
                    events: v === true ? allNotificationEvents : [],
                  })
                }
                disabled={disabled}
              />
              <span>全选事件</span>
            </label>
            <span className="text-[0.75rem] text-muted-foreground">
              已选 {selectedEventCount}/{notificationEventOptions.length}
            </span>
          </div>
          <ScrollArea className="h-56 max-h-[40vh] overflow-hidden rounded border border-border bg-muted/30">
            <div className="grid grid-cols-1 gap-1.5 p-2 sm:grid-cols-2">
              {notificationEventOptions.map((option) => {
                const id = `event-${rowIndex}-${option.id}`
                const checked = eventOptionChecked(option.events)
                return (
                  <label
                    key={option.id}
                    htmlFor={id}
                    className="flex cursor-pointer items-center gap-1.5 text-xs"
                  >
                    <Checkbox
                      id={id}
                      checked={checked}
                      onCheckedChange={(v) => toggleEventOption(option.events, v === true)}
                      disabled={disabled}
                    />
                    <span className="truncate">{option.label}</span>
                  </label>
                )
              })}
            </div>
          </ScrollArea>
        </div>
      ) : null}

      {showRateGroupFilter ? (
        <div className="space-y-1.5">
          <p className="text-xs font-medium text-muted-foreground">倍率分组</p>
          <RadioGroup
            value={row.mode}
            onValueChange={(v) => onChange({ mode: v as "all" | "groups", groups: [] })}
            className="flex flex-wrap gap-4"
            disabled={disabled}
          >
            <div className="flex items-center gap-1.5">
              <RadioGroupItem value="all" id={`mode-all-${rowIndex}`} />
              <Label htmlFor={`mode-all-${rowIndex}`} className="text-xs font-normal">
                所有分组
              </Label>
            </div>
            <div className="flex items-center gap-1.5">
              <RadioGroupItem value="groups" id={`mode-grp-${rowIndex}`} />
              <Label htmlFor={`mode-grp-${rowIndex}`} className="text-xs font-normal">
                指定分组
              </Label>
            </div>
          </RadioGroup>
        </div>
      ) : null}

      {showRateGroupFilter && row.mode === "groups" ? (
        <div className="space-y-1.5">
          {row.channel_ids.length === 0 ? (
            <p className="text-[0.75rem] text-muted-foreground">请先选择上游</p>
          ) : rates.loading ? (
            <p className="text-[0.75rem] text-muted-foreground">加载分组…</p>
          ) : groupNames.length === 0 ? (
            <p className="text-[0.75rem] text-muted-foreground">
              所选上游暂未采集到分组数据，先去渠道页"手动刷新倍率"
            </p>
          ) : (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2 text-xs">
                <label className="flex cursor-pointer items-center gap-1.5">
                  <Checkbox
                    checked={allGroupsChecked}
                    onCheckedChange={(v) => onChange({ groups: v === true ? groupNames : [] })}
                    disabled={disabled}
                  />
                  <span>全选</span>
                </label>
                <span className="text-[0.75rem] text-muted-foreground">
                  已选 {selectedGroupCount}/{groupNames.length}
                </span>
              </div>
              <ScrollArea className="h-64 max-h-[42vh] overflow-hidden rounded border border-border bg-muted/30">
                <div className="space-y-2 p-2">
                  {groupsByChannel.map(({ channelId, channelName, groups }) => (
                    <div key={channelId} className="space-y-1">
                      <p className="text-[0.75rem] font-medium text-muted-foreground px-1">
                        {channelName}
                      </p>
                      <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
                        {groups.map((name) => {
                          const id = `grp-${rowIndex}-${channelId}-${name}`
                          const checked = row.groups.includes(name)
                          return (
                            <label
                              key={name}
                              htmlFor={id}
                              className="flex cursor-pointer items-center gap-1.5 rounded px-1 py-0.5 text-xs hover:bg-accent/50"
                            >
                              <Checkbox
                                id={id}
                                checked={checked}
                                onCheckedChange={(v) => toggleGroup(name, !!v)}
                                disabled={disabled}
                              />
                              <span className="truncate">{name}</span>
                            </label>
                          )
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              </ScrollArea>
            </div>
          )}
          {row.mode === "groups" && row.groups.length === 0 && row.channel_ids.length > 0 ? (
            <p className="text-[0.75rem] text-warning">未勾选任何分组，倍率类事件不会命中</p>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
