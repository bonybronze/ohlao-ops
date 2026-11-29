import { channelTypeLabel, money } from "@/lib/format"
import type {
  Channel,
  ChannelType,
  MonitorLog,
  OHLaoBusinessAnalysisItem,
  OHLaoRateMonitorBilling,
  OHLaoRateMonitorEntry,
  OwnedSite,
  UpstreamAnnouncement,
} from "@/lib/api-types"

export type LoginBucketKey = "normal" | "abnormal" | "paused"
export type CollapsedBuckets = Record<LoginBucketKey, boolean>
export type ManagedSiteKind = "main" | "owned"
export type ManagedSiteType = ChannelType | "mixed"
export type BillingRangeKey = "today" | "yesterday" | "month" | "last_month" | "total" | "7d" | "30d" | "custom"
export type HealthTone = "normal" | "degraded" | "down" | "idle"
export type RateGridColumnCount = "2" | "3" | "4"
export type BusinessAttributionKind = "api_key_url" | "oauth_pool" | "owned_pool" | "channel" | "ignore"

export interface ManagedSiteView {
  id: string
  name: string
  kind: ManagedSiteKind
  type: ManagedSiteType
  site?: OwnedSite
  channels: Channel[]
  healthSites: OwnedSite[]
}

export type GroupRateMonitorEntry = OHLaoRateMonitorEntry

export interface GroupRateMonitorCard {
  group_name: string
  local_ratios: number[]
  upstream_ratios: number[]
  entries: OHLaoRateMonitorEntry[]
  channel_count: number
  inverted_count: number
  inactive_inverted_count: number
  exempt_inverted_count: number
  unmatched_count: number
  min_margin?: number
}

export const ANNOUNCEMENT_READ_KEY = "ohlao_ops_read_announcements_v1"
export const ANNOUNCEMENT_DISMISSED_KEY = "ohlao_ops_dismissed_announcements_v1"
export const RATE_GRID_COLUMNS_KEY = "ohlao_ops_rate_grid_columns_v1"
export const BUSINESS_EXTERNAL_COST_KEY_PREFIX = "ohlao_ops_business_external_cost_v1"
export const RATE_GRID_COLUMN_OPTIONS: { value: RateGridColumnCount; label: string }[] = [
  { value: "2", label: "2列" },
  { value: "3", label: "3列" },
  { value: "4", label: "4列" },
]
export const RATE_GRID_CLASS: Record<RateGridColumnCount, string> = {
  "2": "grid-cols-1 xl:grid-cols-2",
  "3": "grid-cols-1 xl:grid-cols-2 2xl:grid-cols-3",
  "4": "grid-cols-1 lg:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4",
}
export const PANEL_REFRESH_INTERVALS = [
  { key: "0", label: "手动", ms: 0 },
  { key: "30", label: "30秒", ms: 30_000 },
  { key: "60", label: "1分钟", ms: 60_000 },
  { key: "300", label: "5分钟", ms: 300_000 },
] as const

export type PanelRefreshIntervalKey = (typeof PANEL_REFRESH_INTERVALS)[number]["key"]

export function isRateGridColumnCount(value: string | null): value is RateGridColumnCount {
  return value === "2" || value === "3" || value === "4"
}

export interface LoginBucket {
  key: LoginBucketKey
  title: string
  description: string
  badgeClass: string
  dotClass: string
  channels: Channel[]
}

export const loginBucketMeta: Record<LoginBucketKey, Omit<LoginBucket, "key" | "channels">> = {
  normal: {
    title: "正常",
    description: "正在采集，余额、成本和倍率可正常读取",
    badgeClass: "border-success/30 text-success",
    dotClass: "bg-success",
  },
  abnormal: {
    title: "异常",
    description: "需要重试、跳码、重新登录或检查账号密码",
    badgeClass: "border-danger/30 text-danger",
    dotClass: "bg-danger",
  },
  paused: {
    title: "已暂停监控",
    description: "不再自动采集，默认排列在最后",
    badgeClass: "border-warning/30 text-warning",
    dotClass: "bg-warning",
  },
}

export function loginBucketOf(channel: Channel): LoginBucketKey {
  if (!channel.monitor_enabled) return "paused"
  if (channel.last_error) return "abnormal"
  return "normal"
}

export function channelIssueLabel(channel: Channel) {
  const error = (channel.last_error || "").toLowerCase()
  if (error.includes("turnstile") || error.includes("captcha") || error.includes("challenge") || error.includes("verification")) {
    return "需要跳码"
  }
  if (error.includes("invalid email") || error.includes("invalid password") || error.includes("401") || error.includes("unauthorized")) {
    return "账号密码"
  }
  if (!channel.monitor_enabled) return "已暂停"
  if (channel.last_error) return "异常"
  return "未采集"
}

export function channelStatusClass(channel: Channel) {
  if (channel.last_error) return "border-danger/30 text-danger"
  if (channel.monitor_enabled) return "border-success/30 text-success"
  return "border-warning/30 text-warning"
}

export function isLowBalanceChannel(channel: Channel) {
  if (!channel.monitor_enabled || channel.last_balance == null) return false
  if (channel.balance_threshold > 0) return channel.last_balance < channel.balance_threshold
  return channel.last_balance < 0
}

export function announcementReadID(item: UpstreamAnnouncement) {
  return `${item.channel_id}:${item.id}`
}

export function isPriceAnnouncement(item: UpstreamAnnouncement) {
  const text = `${item.title || ""}\n${item.content || ""}`.toLowerCase()
  return ["价格", "倍率", "分组", "限时", "上新", "price", "rate", "ratio"].some((keyword) => text.includes(keyword))
}

export function buildLoginBuckets(channels: Channel[]): LoginBucket[] {
  const grouped: Record<LoginBucketKey, Channel[]> = {
    normal: [],
    abnormal: [],
    paused: [],
  }
  for (const channel of channels) grouped[loginBucketOf(channel)].push(channel)
  return (["normal", "abnormal", "paused"] as LoginBucketKey[])
    .map((key) => ({
      key,
      ...loginBucketMeta[key],
      channels: grouped[key],
    }))
    .filter((bucket) => bucket.channels.length > 0)
}

export function buildManagedSites(sites: OwnedSite[], channels: Channel[]): ManagedSiteView[] {
  const ownedSiteChannels = new Set<number>()
  const platformSites = sites.filter(isPlatformSite)
  const healthSites = sites.filter((site) => !isPlatformSite(site))
  const ownedViews = platformSites.map((site) => {
    const matched = channels.filter((channel) => channelBelongsToSite(channel, site))
    for (const channel of matched) ownedSiteChannels.add(channel.id)
    return {
      id: `site:${site.id}`,
      name: site.name,
      kind: "owned" as const,
      type: inferSiteType(site, matched),
      site,
      channels: matched,
      healthSites: [site],
    }
  })

  return [
    {
      id: "main",
      name: "Sub2API 主站",
      kind: "main",
      type: "sub2api",
      channels: channels.filter((channel) => !ownedSiteChannels.has(channel.id)),
      healthSites,
    },
    ...ownedViews,
  ]
}

export function todayDateString() {
  return formatLocalDate(new Date())
}

export function yesterdayDateString() {
  const date = new Date()
  date.setDate(date.getDate() - 1)
  return formatLocalDate(date)
}

export function defaultCustomStart() {
  const date = new Date()
  date.setDate(date.getDate() - 6)
  return formatLocalDate(date)
}

export function formatLocalDate(date: Date) {
  const localTime = date.getTime() - date.getTimezoneOffset() * 60_000
  return new Date(localTime).toISOString().slice(0, 10)
}

export function compactDateTimeLabel(value?: string) {
  if (!value) return "-"
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value.slice(0, 16)
  const day = formatLocalDate(date)
  const hour = String(date.getHours()).padStart(2, "0")
  const minute = String(date.getMinutes()).padStart(2, "0")
  return `${day} ${hour}:${minute}`
}

export function billingRangeLabel(value: BillingRangeKey) {
  if (value === "yesterday") return "昨日"
  if (value === "month") return "本月"
  if (value === "last_month") return "上月"
  if (value === "total") return "累计"
  if (value === "7d") return "近7天"
  if (value === "30d") return "近30天"
  if (value === "custom") return "自定义"
  return "今日"
}

export function isBillingForSelectedRange(
  billing: OHLaoRateMonitorBilling | undefined,
  range: BillingRangeKey,
  customStart: string,
  customEnd: string,
) {
  if (!billing) return false
  if ((billing.range_key ?? "today") !== range) return false
  if (range !== "custom") return true
  return billing.range_start === customStart && billing.range_end === customEnd
}

export function inferSiteType(site: OwnedSite, channels: Channel[]): ManagedSiteView["type"] {
  if (channels.length > 0) {
    const types = new Set(channels.map((channel) => channel.type))
    if (types.size === 1) return channels[0].type
    return "mixed"
  }
  const text = `${site.name} ${site.url}`.toLowerCase()
  if (text.includes("newapi")) return "newapi"
  if (text.includes("sub2")) return "sub2api"
  return "mixed"
}

export function isPlatformSite(site: OwnedSite) {
  const text = `${site.name} ${site.url}`.toLowerCase()
  return (
    text.includes("newapi") ||
    text.includes("sub2api")
  )
}

export function isOwnedAccountPoolSite(site: OwnedSite) {
  return ["cpa", "codex2api"].includes(String(site.site_kind || "").toLowerCase())
}

export function ownedPoolKindLabel(site: OwnedSite) {
  const kind = String(site.site_kind || "").toLowerCase()
  if (kind === "cpa") return "CPA"
  if (kind === "codex2api") return "Codex2API"
  return kind ? kind.toUpperCase() : "自建号池"
}

export function managedSiteTypeLabel(type: ManagedSiteType) {
  if (type === "mixed") return "多类型"
  return channelTypeLabel(type)
}

export function channelBelongsToSite(channel: Channel, site: OwnedSite) {
  const channelURL = safeURL(channel.site_url)
  const siteURL = safeURL(site.url)
  if (!channelURL || !siteURL) return false
  if (channelURL.host !== siteURL.host) return false
  const channelPath = normalizedSitePath(channelURL.pathname)
  const sitePath = normalizedSitePath(siteURL.pathname)
  if (!sitePath) return false
  return channelPath === sitePath || channelPath.startsWith(`${sitePath}/`) || sitePath.startsWith(`${channelPath}/`)
}

export function safeURL(raw: string) {
  try {
    return new URL(raw)
  } catch {
    return null
  }
}

export function normalizedSitePath(pathname: string) {
  let path = pathname.replace(/\/+$/, "")
  for (const suffix of ["/api/status", "/api/health", "/healthz", "/health"]) {
    if (path.endsWith(suffix)) path = path.slice(0, -suffix.length)
  }
  if (path === "/codex2api-health") return "/codex2api"
  return path
}


export function isBusinessCostUnverified(item: OHLaoBusinessAnalysisItem) {
  return item.profit_comparable === false || Boolean(item.cost_disputed) || Boolean(item.cost_coverage_incomplete)
}

export function p50(values: number[]) {
  const sorted = values.filter((v) => Number.isFinite(v) && v > 0).sort((a, b) => a - b)
  if (sorted.length === 0) return null
  return sorted[Math.floor((sorted.length - 1) / 2)]
}

export function formatMsNumber(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${Math.round(value)}ms`
}

export function formatTokensPerSecond(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "-"
  const digits = value >= 100 ? 0 : 1
  return `${value.toFixed(digits)}/s`
}

export function formatPercentNumber(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "-"
  return `${value.toFixed(2)}%`
}

export function formatCompactNumber(value: number | null | undefined) {
  if (value == null || !Number.isFinite(value)) return "0"
  return new Intl.NumberFormat("zh-CN", { notation: "compact", maximumFractionDigits: 1 }).format(value)
}

export function formatSignedMoney(value: number | null | undefined) {
  const amount = value ?? 0
  if (!Number.isFinite(amount) || Math.abs(amount) < 0.000001) return "$0.00"
  return `${amount > 0 ? "+" : "-"}${money(Math.abs(amount), { precise: true })}`
}

export function formatSignedNumber(value: number | null | undefined) {
  const amount = value ?? 0
  if (!Number.isFinite(amount) || amount === 0) return "0"
  return `${amount > 0 ? "+" : "-"}${formatCompactNumber(Math.abs(amount))}`
}

export function formatCount(value: number | null | undefined) {
  return Math.round(value ?? 0).toLocaleString("zh-CN")
}

export function businessChannelTypeLabel(type: string) {
  if (type === "newapi" || type === "sub2api") return channelTypeLabel(type)
  if (type === "api_key") return "API Key"
  if (type === "oauth") return "OAuth"
  if (type === "endpoint") return "端点"
  return type ? type.toUpperCase() : "-"
}

export function businessProfitTextClass(value: number) {
  if (value < -0.000001) return "text-danger"
  if (value > 0.000001) return "text-success"
  return "text-muted-foreground"
}

export function businessProfitPillClass(value: number) {
  if (value < -0.000001) return "bg-danger/10 text-danger"
  if (value > 0.000001) return "bg-success/10 text-success"
  return "bg-muted text-muted-foreground"
}

export function modelHintForChannel(channel: Channel, logs: MonitorLog[]) {
  const jobs = Array.from(new Set(logs.map((log) => log.job).filter(Boolean))).slice(0, 2)
  if (jobs.length > 0) return jobs.map(jobLabel).join(" / ")
  return channel.type === "sub2api" ? "API / 分组采集" : "站点 / 余额采集"
}

export function jobLabel(job: string) {
  switch (job) {
    case "login":
      return "登录"
    case "balance":
      return "余额"
    case "rates":
      return "倍率"
    default:
      return job
  }
}

export function formatRatio(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return Number(value).toFixed(4).replace(/\.?0+$/, "")
}

export function formatRatioRange(values: number[]) {
  if (values.length === 0) return "-"
  if (values.length === 1) return formatRatio(values[0])
  return `${formatRatio(values[0])}~${formatRatio(values[values.length - 1])}`
}

export function formatPercent(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "-"
  return `${(value * 100).toFixed(1)}%`
}

export function formatMargin(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "未匹配"
  if (Math.abs(value) < 0.0001) return "持平"
  return `${value > 0 ? "+" : ""}${formatRatio(value)}`
}

export function marginToneClass(value: number | null | undefined) {
  if (value == null || Number.isNaN(value)) return "bg-muted text-muted-foreground"
  if (value < -0.0001) return "bg-danger/10 text-danger"
  if (Math.abs(value) < 0.0001) return "bg-brand/10 text-brand"
  return "bg-success/10 text-success"
}

export function isRateMonitorEntryActive(entry: OHLaoRateMonitorEntry) {
  return entry.schedulable && entry.channel_monitor_enabled !== false && entry.rate_guard_exempt !== true
}

export function isRateMonitorEntryInverted(entry: OHLaoRateMonitorEntry) {
  return entry.margin != null && entry.margin < -0.0001
}

export function rateEntryMarginToneClass(entry: OHLaoRateMonitorEntry) {
  if (isRateMonitorEntryInverted(entry) && !isRateMonitorEntryActive(entry)) {
    return "bg-muted text-muted-foreground"
  }
  return marginToneClass(entry.margin)
}
